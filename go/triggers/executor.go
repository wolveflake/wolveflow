// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"google.golang.org/protobuf/types/known/structpb"

	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// TriggerExecutor handles the execution of triggers to start workflows.
type TriggerExecutor struct {
	frontendClient   services_pb.FrontendServiceClient
	idGeneratorStore services_pb.IdGeneratorServiceClient
	triggerStore     TriggerStore
	log              *zap.SugaredLogger
}

// NewTriggerExecutor creates a new trigger executor.
func NewTriggerExecutor(
	frontendClient services_pb.FrontendServiceClient,
	idGeneratorStore services_pb.IdGeneratorServiceClient,
	triggerStore TriggerStore,
	log *zap.SugaredLogger,
) *TriggerExecutor {
	return &TriggerExecutor{
		frontendClient:   frontendClient,
		idGeneratorStore: idGeneratorStore,
		triggerStore:     triggerStore,
		log:              log,
	}
}

// Execute runs a trigger and starts a workflow.
func (e *TriggerExecutor) Execute(ctx context.Context, trigger *triggers_pb.Trigger, payload map[string]interface{}) (*triggers_pb.TriggerExecution, error) {
	ctx, span := otel.Tracer("wolveflow.triggers").Start(ctx, "trigger.execute",
		trace.WithAttributes(
			attribute.String("trigger.id", trigger.GetTriggerId()),
			attribute.String("trigger.name", trigger.GetName()),
		),
	)
	defer span.End()

	startTime := time.Now()

	// Generate execution ID
	execID, err := e.generateExecutionID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to generate execution ID: %w", err)
	}

	execution := &triggers_pb.TriggerExecution{
		ExecutionId:   execID,
		TriggerId:     trigger.GetTriggerId(),
		ExecutionTime: startTime.UnixMilli(),
	}

	// Build entrypoint from template and payload
	entrypoint, err := BuildEntrypoint(trigger.GetEntrypointTemplate(), payload)
	if err != nil {
		execution.Status = triggers_pb.TriggerExecution_EXECUTION_STATUS_FAILED
		execution.ErrorMessage = fmt.Sprintf("failed to build entrypoint: %v", err)
		execution.DurationMs = time.Since(startTime).Milliseconds()
		e.recordExecution(ctx, execution)
		return execution, err
	}

	execution.Entrypoint = entrypoint
	if payload != nil {
		payloadStruct, _ := structpb.NewStruct(payload)
		execution.TriggerPayload = payloadStruct
	}

	// Build TriggerWorkflowRequest
	triggerReq := &services_pb.TriggerWorkflowRequest{
		Entrypoint: entrypoint,
	}

	// Set workflow reference
	switch w := trigger.GetWorkflow().(type) {
	case *triggers_pb.Trigger_WorkflowCfgId:
		triggerReq.Workflow = &services_pb.TriggerWorkflowRequest_WorkflowCfgId{
			WorkflowCfgId: w.WorkflowCfgId,
		}
	case *triggers_pb.Trigger_WorkflowCfg:
		triggerReq.Workflow = &services_pb.TriggerWorkflowRequest_WorkflowCfg{
			WorkflowCfg: w.WorkflowCfg,
		}
	default:
		execution.Status = triggers_pb.TriggerExecution_EXECUTION_STATUS_FAILED
		execution.ErrorMessage = "no workflow specified in trigger"
		execution.DurationMs = time.Since(startTime).Milliseconds()
		e.recordExecution(ctx, execution)
		return execution, fmt.Errorf("no workflow specified in trigger")
	}

	// Call FrontendService.Trigger
	var triggerResp *services_pb.TriggerWorkflowResponse
	if e.frontendClient != nil {
		triggerResp, err = e.frontendClient.Trigger(ctx, triggerReq)
	} else {
		err = fmt.Errorf("no frontend service configured")
	}

	if err != nil {
		execution.Status = triggers_pb.TriggerExecution_EXECUTION_STATUS_FAILED
		execution.ErrorMessage = fmt.Sprintf("workflow trigger failed: %v", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		e.log.Errorw("Trigger execution failed",
			"trigger_id", trigger.GetTriggerId(),
			"execution_id", execID,
			"error", err)
	} else {
		execution.Status = triggers_pb.TriggerExecution_EXECUTION_STATUS_SUCCESS
		execution.WorkflowId = triggerResp.GetWorkflowId()
		span.SetAttributes(attribute.String("workflow.id", triggerResp.GetWorkflowId()))
		e.log.Infow("Trigger executed successfully",
			"trigger_id", trigger.GetTriggerId(),
			"execution_id", execID,
			"workflow_id", triggerResp.GetWorkflowId())
	}

	execution.DurationMs = time.Since(startTime).Milliseconds()
	e.recordExecution(ctx, execution)

	return execution, err
}

func (e *TriggerExecutor) generateExecutionID(ctx context.Context) (string, error) {
	if e.idGeneratorStore != nil {
		resp, err := e.idGeneratorStore.Next(ctx, &services_pb.NextIdRequest{})
		if err != nil {
			return "", err
		}
		return resp.GetId(), nil
	}
	return fmt.Sprintf("exec-%d", time.Now().UnixNano()), nil
}

func (e *TriggerExecutor) recordExecution(ctx context.Context, execution *triggers_pb.TriggerExecution) {
	if e.triggerStore != nil {
		if err := e.triggerStore.RecordExecution(ctx, execution); err != nil {
			e.log.Warnw("Failed to record trigger execution",
				"execution_id", execution.GetExecutionId(),
				"error", err)
		}
	}
}
