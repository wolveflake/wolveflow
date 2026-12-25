// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_delayed

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// configuredMs is the step's configured delay, in milliseconds.
func configuredMs(ms uint64) uint64 { return ms }

func payload(t *testing.T, fields map[string]any) *structpb.Struct {
	t.Helper()
	if fields == nil {
		return nil
	}
	s, err := structpb.NewStruct(fields)
	require.NoError(t, err)
	return s
}

func TestResolveDelayUsesConfigurationByDefault(t *testing.T) {
	now := time.Now()

	for _, tc := range []struct {
		name string
		p    *structpb.Struct
	}{
		{name: "nil payload", p: nil},
		{name: "empty payload", p: payload(t, map[string]any{})},
		{name: "unrelated fields", p: payload(t, map[string]any{"post_id": "po-1"})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, src, err := resolveDelay(configuredMs(5000), tc.p, now)
			require.NoError(t, err)
			assert.Equal(t, 5*time.Second, d)
			assert.Equal(t, delayFromConfig, src)
		})
	}
}

// The point of the whole change: one saved workflow, a different wait per run.
func TestResolveDelayUntilInstant(t *testing.T) {
	now := time.Unix(1757000000, 0)
	until := now.Add(90 * time.Minute)

	// A nanosecond instant is past float64's exact-integer range, so the string
	// form is the one that survives intact.
	d, src, err := resolveDelay(
		configuredMs(5000),
		payload(t, map[string]any{delayUntilKey: strconv.FormatInt(until.UnixNano(), 10)}),
		now,
	)
	require.NoError(t, err)
	assert.Equal(t, 90*time.Minute, d, "payload must override the configured duration")
	assert.Equal(t, delayFromUntilNano, src)
}

// A scheduled time that has already passed means overdue, not broken. Failing
// the step would strand exactly the posts that most need to go out.
func TestResolveDelayOverdueRunsImmediately(t *testing.T) {
	now := time.Unix(1757000000, 0)

	for _, tc := range []struct {
		name string
		when time.Time
	}{
		{name: "an hour ago", when: now.Add(-time.Hour)},
		{name: "exactly now", when: now},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, src, err := resolveDelay(
				configuredMs(5000),
				payload(t, map[string]any{delayUntilKey: strconv.FormatInt(tc.when.UnixNano(), 10)}),
				now,
			)
			require.NoError(t, err)
			assert.Zero(t, d)
			assert.Equal(t, delayFromUntilNano, src)
		})
	}
}

func TestResolveDelayRelativeMs(t *testing.T) {
	now := time.Now()

	d, src, err := resolveDelay(configuredMs(5000), payload(t, map[string]any{delayMsKey: 250.0}), now)
	require.NoError(t, err)
	assert.Equal(t, 250*time.Millisecond, d)
	assert.Equal(t, delayFromMs, src)

	// Negative is treated as overdue, for the same reason as a past instant.
	d, _, err = resolveDelay(configuredMs(5000), payload(t, map[string]any{delayMsKey: -1000.0}), now)
	require.NoError(t, err)
	assert.Zero(t, d)
}

// delay_until_nano is the more specific instruction, so it wins.
func TestResolveDelayUntilBeatsMs(t *testing.T) {
	now := time.Unix(1757000000, 0)
	d, src, err := resolveDelay(
		configuredMs(5000),
		payload(t, map[string]any{
			delayUntilKey: strconv.FormatInt(now.Add(time.Hour).UnixNano(), 10),
			delayMsKey:    1000.0,
		}),
		now,
	)
	require.NoError(t, err)
	assert.Equal(t, time.Hour, d)
	assert.Equal(t, delayFromUntilNano, src)
}

// Without a ceiling, one bad value parks an event beyond any useful horizon and
// holds it in memory the whole time.
func TestResolveDelayIsClamped(t *testing.T) {
	now := time.Unix(1757000000, 0)

	d, _, err := resolveDelay(
		configuredMs(0),
		payload(t, map[string]any{delayUntilKey: strconv.FormatInt(now.Add(100*365*24*time.Hour).UnixNano(), 10)}),
		now,
	)
	require.NoError(t, err)
	assert.Equal(t, maxDelay, d)

	d, _, err = resolveDelay(configuredMs(0), payload(t, map[string]any{delayMsKey: 1e15}), now)
	require.NoError(t, err)
	assert.Equal(t, maxDelay, d)

	// A configuration that exceeds the ceiling is clamped too.
	d, src, err := resolveDelay(configuredMs(uint64((2*maxDelay)/time.Millisecond)), nil, now)
	require.NoError(t, err)
	assert.Equal(t, maxDelay, d)
	assert.Equal(t, delayFromConfig, src)
}

// An unparseable value is a caller mistake and must not be silently treated as
// "no delay" — that would publish something at the wrong time.
func TestResolveDelayRejectsUnparseableValues(t *testing.T) {
	now := time.Now()

	for _, tc := range []struct {
		name   string
		fields map[string]any
	}{
		{name: "non-numeric string", fields: map[string]any{delayUntilKey: "tomorrow"}},
		{name: "boolean", fields: map[string]any{delayUntilKey: true}},
		{name: "object", fields: map[string]any{delayUntilKey: map[string]any{"at": "later"}}},
		{name: "bad delay_ms", fields: map[string]any{delayMsKey: "soon"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := resolveDelay(configuredMs(5000), payload(t, tc.fields), now)
			assert.Error(t, err)
		})
	}
}

func TestNumericValueAcceptsBothForms(t *testing.T) {
	const exact = int64(1757000000000000123)

	n, err := numericValue(structpb.NewStringValue(strconv.FormatInt(exact, 10)))
	require.NoError(t, err)
	assert.Equal(t, exact, n, "the string form is exact")

	n, err = numericValue(structpb.NewNumberValue(float64(exact)))
	require.NoError(t, err)
	assert.NotEqual(t, exact, n, "a float64 nanosecond literal is already rounded on arrival")
	assert.InDelta(t, exact, n, 1024, "but still lands within a microsecond")
}

// --- carriedPayload ---------------------------------------------------------

// stepEvent is the plumbing payload the state engine gives a non-entry step:
// it names the step and points at its inputs' output events by id.
func stepEvent(t *testing.T, inputs map[string]any) *model_pb.Event {
	t.Helper()
	return &model_pb.Event{
		EventId: "ev-step",
		Event: payload(t, map[string]any{
			"workflowId": "wf-1",
			"stepId":     1,
			"inputs":     inputs,
		}),
	}
}

func delayStep(t *testing.T, mappings map[string]string) *configs.Step {
	t.Helper()
	step, err := configs.NewStep(&model_pb.Step{
		Id:            1,
		Name:          "wait",
		Inputs:        []uint32{0},
		InputMappings: mappings,
		ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{
			// A configured duration is required even when a run overrides it.
			Type: &model_pb.Processor_Delayed{Delayed: &model_pb.DelayedProcessor{DurationMs: 1000}},
		}},
	})
	require.NoError(t, err)
	return step
}

// events serves a fixed set of events, and records what was asked for.
func events(t *testing.T, byId map[string]map[string]any) eventFetcher {
	t.Helper()
	return func(_ context.Context, id string) (*model_pb.Event, error) {
		fields, ok := byId[id]
		if !ok {
			return nil, fmt.Errorf("no such event %q", id)
		}
		return &model_pb.Event{EventId: id, Event: payload(t, fields)}, nil
	}
}

func TestCarriedPayloadResolvesInputMappings(t *testing.T) {
	// The delay is on step 1, whose only input is the entrypoint. Its own
	// event carries no data — the post id lives in the entry event.
	event := stepEvent(t, map[string]any{"entry": "ev-entry"})
	fetch := events(t, map[string]map[string]any{
		"ev-entry": {"post_id": "po-1", "posted_state": "POSTED", "delay_until_nano": "1700000000000000000"},
	})

	got, err := carriedPayload(context.Background(), event, delayStep(t, map[string]string{
		"post_id":          "entry.post_id",
		"posted_state":     "entry.posted_state",
		"delay_until_nano": "entry.delay_until_nano",
	}), fetch)
	require.NoError(t, err)

	assert.Equal(t, "po-1", got.GetFields()["post_id"].GetStringValue())
	assert.Equal(t, "POSTED", got.GetFields()["posted_state"].GetStringValue())

	// And the delay is now reachable, which is the whole point: read off the
	// step's inputs it resolves, read off the raw step event it never would.
	_, src, err := resolveDelay(configuredMs(5000), got, time.Unix(0, 1_600_000_000_000_000_000))
	require.NoError(t, err)
	assert.Equal(t, delayFromUntilNano, src)

	_, src, err = resolveDelay(configuredMs(5000), event.GetEvent(), time.Now())
	require.NoError(t, err)
	assert.Equal(t, delayFromConfig, src, "the raw step event holds only plumbing")
}

func TestCarriedPayloadReadsLambdaOutputUnderResult(t *testing.T) {
	// A lambda's output event is its whole response, so a field it returned
	// is one level down under "result".
	event := stepEvent(t, map[string]any{"route": "ev-route"})
	fetch := events(t, map[string]map[string]any{
		"ev-route": {"result": map[string]any{"post_id": "po-2"}},
	})

	got, err := carriedPayload(context.Background(), event, delayStep(t, map[string]string{
		"post_id": "route.result.post_id",
	}), fetch)
	require.NoError(t, err)
	assert.Equal(t, "po-2", got.GetFields()["post_id"].GetStringValue())
}

func TestCarriedPayloadSkipsUnresolvableMappings(t *testing.T) {
	// A field the input did not produce is skipped, not fatal: the delay
	// still fires, it just carries less.
	event := stepEvent(t, map[string]any{"entry": "ev-entry"})
	fetch := events(t, map[string]map[string]any{"ev-entry": {"post_id": "po-3"}})

	got, err := carriedPayload(context.Background(), event, delayStep(t, map[string]string{
		"post_id": "entry.post_id",
		"missing": "entry.nope",
		"nostep":  "absent.field",
		"nopath":  "entry",
	}), fetch)
	require.NoError(t, err)

	assert.Equal(t, "po-3", got.GetFields()["post_id"].GetStringValue())
	assert.Len(t, got.GetFields(), 1)
}

func TestCarriedPayloadFailsWhenAnInputEventIsUnreadable(t *testing.T) {
	// Silently dropping the payload here would delay the step and then hand
	// the downstream an empty entry, which is worse than not delaying at all.
	event := stepEvent(t, map[string]any{"entry": "ev-gone"})
	_, err := carriedPayload(context.Background(), event, delayStep(t, map[string]string{
		"post_id": "entry.post_id",
	}), events(t, nil))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ev-gone")
}

func TestCarriedPayloadPassesThroughADirectTrigger(t *testing.T) {
	// The entry step is triggered with the entrypoint itself, so there is
	// nothing to resolve — but the plumbing keys still do not belong.
	event := &model_pb.Event{EventId: "wf-1-entry", Event: payload(t, map[string]any{
		"post_id":    "po-4",
		"workflowId": "wf-1",
		"stepId":     0,
	})}

	got, err := carriedPayload(context.Background(), event, delayStep(t, nil), events(t, nil))
	require.NoError(t, err)
	assert.Equal(t, "po-4", got.GetFields()["post_id"].GetStringValue())
	assert.Len(t, got.GetFields(), 1)
}

func TestCarriedPayloadIsEmptyWithoutMappings(t *testing.T) {
	// Nothing crosses a delay by accident: a step says what it carries.
	event := stepEvent(t, map[string]any{"entry": "ev-entry"})
	got, err := carriedPayload(context.Background(), event, delayStep(t, nil),
		events(t, map[string]map[string]any{"ev-entry": {"post_id": "po-5"}}))
	require.NoError(t, err)
	assert.Empty(t, got.GetFields())
}
