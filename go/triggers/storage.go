// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"

	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// TriggerStore defines the interface for trigger persistence.
type TriggerStore interface {
	// CreateTrigger stores a new trigger configuration.
	CreateTrigger(ctx context.Context, trigger *triggers_pb.Trigger) (*triggers_pb.Trigger, error)

	// GetTrigger retrieves a trigger by ID (scoped to caller's tenant).
	GetTrigger(ctx context.Context, triggerID string) (*triggers_pb.Trigger, error)

	// UpdateTrigger updates an existing trigger configuration.
	UpdateTrigger(ctx context.Context, trigger *triggers_pb.Trigger) (*triggers_pb.Trigger, error)

	// DeleteTrigger removes a trigger by ID.
	DeleteTrigger(ctx context.Context, triggerID string) error

	// ListTriggers returns triggers matching the filter criteria.
	ListTriggers(ctx context.Context, filter *TriggerFilter) ([]*triggers_pb.Trigger, error)

	// ListAllTriggers returns triggers matching the filter across every
	// tenant. Startup-only (cron re-arming); requires no tenant context.
	ListAllTriggers(ctx context.Context, filter *TriggerFilter) ([]*triggers_pb.Trigger, error)

	// RecordExecution stores a trigger execution record.
	RecordExecution(ctx context.Context, execution *triggers_pb.TriggerExecution) error

	// ListExecutions returns execution history for a trigger.
	ListExecutions(ctx context.Context, triggerID string, filter *ExecutionFilter) ([]*triggers_pb.TriggerExecution, error)

	// CountTriggers returns the number of triggers for the caller's tenant.
	CountTriggers(ctx context.Context) (int, error)
}

// TriggerPathResolver is an optional interface for stores that support
// resolving a trigger by its custom webhook URL path without tenant context.
// Used for incoming webhooks where the caller can't provide authentication.
type TriggerPathResolver interface {
	// ResolveTriggerByPath returns the trigger ID for a custom URL path
	// like /v1/hooks/{org_id}/{custom_path}, or "" if not found.
	ResolveTriggerByPath(requestPath string) string
}

// TriggerFilter defines criteria for filtering triggers.
type TriggerFilter struct {
	OrgID         string
	Type          triggers_pb.TriggerType
	Status        triggers_pb.TriggerStatus
	WorkflowCfgID string
	Tags          []string
	PageSize      int
	PageToken     string
}

// ExecutionFilter defines criteria for filtering executions.
type ExecutionFilter struct {
	StartTime int64
	EndTime   int64
	Status    triggers_pb.TriggerExecution_ExecutionStatus
	PageSize  int
	PageToken string
}
