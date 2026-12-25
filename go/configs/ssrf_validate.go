// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"context"
	"fmt"

	"github.com/wolveflake/wolveflow/go/common/safehttp"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// ValidateProcessorLambdaURLs rejects any HTTP processor whose lambda
// URLs would be blocked by safehttp at dial time (loopback, private,
// link-local, metadata, etc.), so bad URLs never reach storage and
// the user sees immediate feedback at save time.
//
// Non-HTTP processors are ignored. Nil input is a no-op.
func ValidateProcessorLambdaURLs(ctx context.Context, p *model_pb.Processor) error {
	if p == nil {
		return nil
	}
	http := p.GetHttp()
	if http == nil {
		return nil
	}
	for _, lambda := range http.GetLambdas() {
		raw := lambda.GetUrl()
		if raw == "" {
			continue // newLambda will catch the missing URL at parse time
		}
		if err := safehttp.CheckURL(ctx, raw); err != nil {
			return fmt.Errorf("processor %q lambda URL %q: %w", p.GetId(), raw, err)
		}
	}
	return nil
}

// ValidateWorkflowLambdaURLs walks every inline processor in a workflow
// proto and validates lambda URLs. Referenced (by-id) processors are
// validated separately when they are created/updated.
func ValidateWorkflowLambdaURLs(ctx context.Context, wf *model_pb.Workflow) error {
	if wf == nil {
		return nil
	}
	for _, step := range wf.GetSteps() {
		if proc := step.GetProcessor(); proc != nil {
			if err := ValidateProcessorLambdaURLs(ctx, proc); err != nil {
				return fmt.Errorf("step %d: %w", step.GetId(), err)
			}
		}
		// Inline sub-workflow configs get the same treatment — a lambda
		// URL hiding inside a nested workflow is just as dangerous.
		if subWf := step.GetWorkflowCfg(); subWf != nil {
			if err := ValidateWorkflowLambdaURLs(ctx, subWf); err != nil {
				return fmt.Errorf("step %d sub-workflow: %w", step.GetId(), err)
			}
		}
	}
	return nil
}
