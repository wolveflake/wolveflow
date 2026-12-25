// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_delayed

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// Per-run delays.
//
// DelayedProcessor.duration_ms is fixed in the workflow configuration, so every
// run of a step waits the same amount. That is right for "hold this for five
// minutes" and useless for "hold this until the time this particular post is
// scheduled for", which is the shape most scheduling has.
//
// A run may therefore carry its own delay in the event payload, overriding the
// configured duration:
//
//	delay_until_nano — an absolute instant, nanoseconds since the Unix epoch
//	delay_ms         — a duration in milliseconds, relative to now
//
// A step's own event payload is plumbing — {workflowId, stepId, inputs} — and
// carries no data of its own, so the delay is read from the step's resolved
// input_mappings, the same place a lambda reads its arguments from. Only the
// entry step is triggered with a payload directly, so both shapes are accepted:
// see carriedPayload.

const (
	// delayUntilKey holds an absolute instant in nanoseconds since the epoch.
	delayUntilKey = "delay_until_nano"

	// delayMsKey holds a relative duration in milliseconds.
	delayMsKey = "delay_ms"

	// maxDelay bounds how far ahead an event may be parked. Without a ceiling,
	// one bad value takes a workflow out of circulation for longer than anyone
	// will remember it exists, and the event sits in memory until it fires.
	maxDelay = 365 * 24 * time.Hour
)

// delaySource describes where a resolved delay came from, for logging.
type delaySource string

const (
	delayFromConfig    delaySource = "configuration"
	delayFromUntilNano delaySource = "payload delay_until_nano"
	delayFromMs        delaySource = "payload delay_ms"
)

// resolveDelay returns how long this event should be held, and where that came
// from. configuredMs is the step's DelayedProcessor duration, which a payload
// value overrides.
//
// An instant already in the past resolves to zero rather than an error: a
// scheduled time that has passed means "overdue", and the useful behaviour is
// to run it now. Only an unparseable value is an error, because that is a
// caller mistake rather than a late event.
func resolveDelay(configuredMs uint64, payload *structpb.Struct, now time.Time) (time.Duration, delaySource, error) {
	configured := time.Duration(configuredMs) * time.Millisecond

	fields := payload.GetFields()
	if fields == nil {
		return clampDelay(configured), delayFromConfig, nil
	}

	if v, ok := fields[delayUntilKey]; ok {
		nanos, err := numericValue(v)
		if err != nil {
			return 0, "", fmt.Errorf("%s: %w", delayUntilKey, err)
		}
		until := time.Unix(0, nanos)
		if !until.After(now) {
			// Overdue. Run immediately rather than failing the step.
			return 0, delayFromUntilNano, nil
		}
		return clampDelay(until.Sub(now)), delayFromUntilNano, nil
	}

	if v, ok := fields[delayMsKey]; ok {
		ms, err := numericValue(v)
		if err != nil {
			return 0, "", fmt.Errorf("%s: %w", delayMsKey, err)
		}
		if ms < 0 {
			return 0, delayFromMs, nil
		}
		return clampDelay(time.Duration(ms) * time.Millisecond), delayFromMs, nil
	}

	return clampDelay(configured), delayFromConfig, nil
}

// clampDelay bounds a delay to [0, maxDelay].
func clampDelay(d time.Duration) time.Duration {
	if d < 0 {
		return 0
	}
	if d > maxDelay {
		return maxDelay
	}
	return d
}

// numericValue reads an integer from a payload field.
//
// Strings are accepted, and are the form a caller should prefer for an instant:
// google.protobuf.Struct carries JSON numbers as float64, and a nanosecond
// timestamp is past float64's 2^53 exact-integer ceiling, so a numeric literal
// arrives already rounded. The rounding is a few hundred nanoseconds and
// harmless for a delay, but the string form is exact and costs nothing.
func numericValue(v *structpb.Value) (int64, error) {
	switch kind := v.GetKind().(type) {
	case *structpb.Value_StringValue:
		n, err := strconv.ParseInt(kind.StringValue, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not an integer", kind.StringValue)
		}
		return n, nil
	case *structpb.Value_NumberValue:
		return int64(kind.NumberValue), nil
	default:
		return 0, fmt.Errorf("must be an integer or a numeric string, got %T", v.GetKind())
	}
}

// Plumbing keys the state engine puts on every step event. They describe the
// step, not the work, and never cross a delay.
const (
	workflowIdKey = "workflowId"
	stepIdKey     = "stepId"
	inputsKey     = "inputs"
)

// eventFetcher resolves an event id to its event.
type eventFetcher func(ctx context.Context, eventId string) (*model_pb.Event, error)

// carriedPayload builds the data a delay step reasons about and hands on.
//
// Two shapes reach a delayed step. The entry step is triggered with the
// entrypoint payload directly, so its fields are already there. Every other
// step receives {workflowId, stepId, inputs}, where inputs maps an input step's
// name to its output *event id*; the data lives in those events. Resolving them
// and applying the step's input_mappings is what the HTTP event processor does
// before calling a lambda, and a delay needs it for the same reason: without it
// a per-run delay_until_nano is unreachable from anywhere but the entrypoint.
//
// The result is also the delay's output, so whatever a step maps in crosses the
// delay and is visible to downstream steps — and to a sub-workflow hung off the
// step, whose entry event this becomes. A delay that dropped its payload could
// only ever be the last step of a workflow.
func carriedPayload(ctx context.Context, event *model_pb.Event, step *configs.Step, fetch eventFetcher) (*structpb.Struct, error) {
	raw := event.GetEvent().GetFields()
	if raw == nil {
		return &structpb.Struct{Fields: map[string]*structpb.Value{}}, nil
	}

	inputsValue, isStepEvent := raw[inputsKey]
	if !isStepEvent {
		// Triggered directly: the payload is the data.
		carried := make(map[string]*structpb.Value, len(raw))
		for k, v := range raw {
			if k == workflowIdKey || k == stepIdKey {
				continue
			}
			carried[k] = v
		}
		return &structpb.Struct{Fields: carried}, nil
	}

	mappings := step.InputMappings()
	if len(mappings) == 0 {
		return &structpb.Struct{Fields: map[string]*structpb.Value{}}, nil
	}

	outputs := make(map[string]*structpb.Value, len(inputsValue.GetStructValue().GetFields()))
	for name, value := range inputsValue.GetStructValue().GetFields() {
		eventId := value.GetStringValue()
		if eventId == "" {
			outputs[name] = value
			continue
		}
		inputEvent, err := fetch(ctx, eventId)
		if err != nil {
			return nil, fmt.Errorf("input %q (event %s): %w", name, eventId, err)
		}
		payload := inputEvent.GetEvent()
		if payload == nil {
			payload = &structpb.Struct{Fields: map[string]*structpb.Value{}}
		}
		outputs[name] = structpb.NewStructValue(payload)
	}

	carried := make(map[string]*structpb.Value, len(mappings))
	log := logger.S()
	for dst, src := range mappings {
		stepName, path, ok := strings.Cut(src, ".")
		if !ok {
			continue
		}
		output, exists := outputs[stepName]
		if !exists {
			log.Warnf("delay: input step %q not among inputs, skipping mapping %q -> %q", stepName, src, dst)
			continue
		}
		value, err := lookupPath(output, path)
		if err != nil {
			// A step that has not run yet, or a field a branch did not
			// produce, is normal. Skip it rather than failing the delay.
			log.Warnf("delay: %q unresolved (%v), skipping mapping %q -> %q", path, err, src, dst)
			continue
		}
		carried[dst] = value
	}
	return &structpb.Struct{Fields: carried}, nil
}

// lookupPath walks a dot-delimited path into a value.
func lookupPath(value *structpb.Value, path string) (*structpb.Value, error) {
	current := value
	for _, segment := range strings.Split(path, ".") {
		fields := current.GetStructValue().GetFields()
		if fields == nil {
			return nil, fmt.Errorf("cannot descend into %q", segment)
		}
		next, exists := fields[segment]
		if !exists {
			return nil, fmt.Errorf("field %q not found", segment)
		}
		current = next
	}
	return current, nil
}
