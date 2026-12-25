// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wolveflake/wolveflow/go/common/auth"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

func TestMemoryTriggerStore_CreateAndGet(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Name:      "Test Trigger",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
	}

	created, err := store.CreateTrigger(ctx, trigger)
	require.NoError(t, err)
	assert.Equal(t, "trigger-1", created.GetTriggerId())

	retrieved, err := store.GetTrigger(ctx, "trigger-1")
	require.NoError(t, err)
	assert.Equal(t, "Test Trigger", retrieved.GetName())
}

func TestMemoryTriggerStore_CreateDuplicate(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Name:      "Test Trigger",
	}

	_, err := store.CreateTrigger(ctx, trigger)
	require.NoError(t, err)

	_, err = store.CreateTrigger(ctx, trigger)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "already exists")
}

func TestMemoryTriggerStore_CreateMissingID(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	trigger := &triggers_pb.Trigger{
		Name: "Test Trigger",
	}

	_, err := store.CreateTrigger(ctx, trigger)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "trigger_id is required")
}

func TestMemoryTriggerStore_GetNotFound(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := store.GetTrigger(ctx, "nonexistent")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestMemoryTriggerStore_Update(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Name:      "Original Name",
	}

	_, err := store.CreateTrigger(ctx, trigger)
	require.NoError(t, err)

	trigger.Name = "Updated Name"
	updated, err := store.UpdateTrigger(ctx, trigger)
	require.NoError(t, err)
	assert.Equal(t, "Updated Name", updated.GetName())

	retrieved, err := store.GetTrigger(ctx, "trigger-1")
	require.NoError(t, err)
	assert.Equal(t, "Updated Name", retrieved.GetName())
}

func TestMemoryTriggerStore_UpdateNotFound(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	trigger := &triggers_pb.Trigger{
		TriggerId: "nonexistent",
		Name:      "Test",
	}

	_, err := store.UpdateTrigger(ctx, trigger)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestMemoryTriggerStore_Delete(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Name:      "Test Trigger",
	}

	_, err := store.CreateTrigger(ctx, trigger)
	require.NoError(t, err)

	err = store.DeleteTrigger(ctx, "trigger-1")
	require.NoError(t, err)

	_, err = store.GetTrigger(ctx, "trigger-1")
	assert.Error(t, err)
}

func TestMemoryTriggerStore_DeleteNotFound(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	err := store.DeleteTrigger(ctx, "nonexistent")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestMemoryTriggerStore_ListTriggers(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	triggers := []*triggers_pb.Trigger{
		{TriggerId: "t1", Name: "Trigger 1", Type: triggers_pb.TriggerType_TRIGGER_TYPE_CRON, Status: triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED},
		{TriggerId: "t2", Name: "Trigger 2", Type: triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK, Status: triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED},
		{TriggerId: "t3", Name: "Trigger 3", Type: triggers_pb.TriggerType_TRIGGER_TYPE_CRON, Status: triggers_pb.TriggerStatus_TRIGGER_STATUS_DISABLED},
	}

	for _, tr := range triggers {
		_, err := store.CreateTrigger(ctx, tr)
		require.NoError(t, err)
	}

	// List all
	result, err := store.ListTriggers(ctx, nil)
	require.NoError(t, err)
	assert.Len(t, result, 3)

	// Filter by type
	result, err = store.ListTriggers(ctx, &TriggerFilter{
		Type: triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
	})
	require.NoError(t, err)
	assert.Len(t, result, 2)

	// Filter by status
	result, err = store.ListTriggers(ctx, &TriggerFilter{
		Status: triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
	})
	require.NoError(t, err)
	assert.Len(t, result, 2)

	// Combined filter
	result, err = store.ListTriggers(ctx, &TriggerFilter{
		Type:   triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Status: triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
	})
	require.NoError(t, err)
	assert.Len(t, result, 1)
}

func TestMemoryTriggerStore_RecordAndListExecutions(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	// Create trigger first
	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Name:      "Test Trigger",
	}
	_, err := store.CreateTrigger(ctx, trigger)
	require.NoError(t, err)

	// Record executions
	executions := []*triggers_pb.TriggerExecution{
		{ExecutionId: "e1", TriggerId: "trigger-1", ExecutionTime: 1000, Status: triggers_pb.TriggerExecution_EXECUTION_STATUS_SUCCESS},
		{ExecutionId: "e2", TriggerId: "trigger-1", ExecutionTime: 2000, Status: triggers_pb.TriggerExecution_EXECUTION_STATUS_FAILED},
		{ExecutionId: "e3", TriggerId: "trigger-1", ExecutionTime: 3000, Status: triggers_pb.TriggerExecution_EXECUTION_STATUS_SUCCESS},
	}

	for _, exec := range executions {
		err := store.RecordExecution(ctx, exec)
		require.NoError(t, err)
	}

	// List all executions
	result, err := store.ListExecutions(ctx, "trigger-1", nil)
	require.NoError(t, err)
	assert.Len(t, result, 3)

	// Filter by time range
	result, err = store.ListExecutions(ctx, "trigger-1", &ExecutionFilter{
		StartTime: 1500,
		EndTime:   2500,
	})
	require.NoError(t, err)
	assert.Len(t, result, 1)
	assert.Equal(t, "e2", result[0].GetExecutionId())

	// Filter by status
	result, err = store.ListExecutions(ctx, "trigger-1", &ExecutionFilter{
		Status: triggers_pb.TriggerExecution_EXECUTION_STATUS_SUCCESS,
	})
	require.NoError(t, err)
	assert.Len(t, result, 2)
}

func TestMemoryTriggerStore_ListExecutionsEmpty(t *testing.T) {
	store := NewMemoryTriggerStore()
	ctx := auth.TestContext("test-org", "test-user")

	result, err := store.ListExecutions(ctx, "nonexistent", nil)
	require.NoError(t, err)
	assert.Empty(t, result)
}
