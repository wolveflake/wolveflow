// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"context"
	"net"
	"sync"
	"testing"
	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/configs"
	"github.com/wolveflake/wolveflow/go/model_memory"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

const skuUpgradeWorkflowJSON = `{
  "workflows": [
    {
      "id": "1000",
      "name": "sku_upgrade",
      "description": "An example workflow to upgrade SKU.",
      "steps": [
        {
          "id": 1,
          "name": "validate_input",
          "inputs": [0],
          "processor": {
            "http": {
              "lambdas": [
                {
                  "url": "http://localhost:8080/lambda1"
                }
              ]
            }
          }
        },
        {
          "id": 2,
          "name": "charge_bill",
          "inputs": [0, 1],
          "processor": {
            "http": {
              "lambdas": [
                {
                  "url": "http://localhost:8080/lambda2"
                }
              ]
            }
          }
        }
      ]
    }
  ]
}`

// testBackend holds a gRPC server with in-memory stores and a client connection to it.
type testBackend struct {
	grpcServer *grpc.Server
	conn       *grpc.ClientConn
	// Direct server references for test setup (e.g., pre-storing configs)
	workflowStateStore services_pb.WorkflowStateServiceServer
	eventStore         services_pb.EventServiceServer
	configurationStore services_pb.ConfigurationServiceServer
	idGeneratorStore   services_pb.IdGeneratorServiceServer
}

func newTestBackend(t *testing.T) *testBackend {
	t.Helper()

	// Create in-memory stores
	idGen := model_memory.NewIdGeneratorStore()
	wfState := model_memory.NewWorkflowStateStore()
	eventStore := model_memory.NewEventStore()
	cfgStore := model_memory.NewConfigurationStore()

	// Create gRPC server and register stores
	grpcServer := grpc.NewServer()
	services_pb.RegisterIdGeneratorServiceServer(grpcServer, idGen)
	services_pb.RegisterWorkflowStateServiceServer(grpcServer, wfState)
	services_pb.RegisterEventServiceServer(grpcServer, eventStore)
	services_pb.RegisterEventProcessorServer(grpcServer, eventStore)
	services_pb.RegisterConfigurationServiceServer(grpcServer, cfgStore)

	// Listen on random port
	lis, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)

	go grpcServer.Serve(lis)

	// Create client connection
	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(auth.ForwardTenantInterceptor()))
	require.NoError(t, err)

	t.Cleanup(func() {
		conn.Close()
		grpcServer.Stop()
	})

	return &testBackend{
		grpcServer:         grpcServer,
		conn:               conn,
		workflowStateStore: wfState,
		eventStore:         eventStore,
		configurationStore: cfgStore,
		idGeneratorStore:   idGen,
	}
}

// newTestBackendWithMockProcessor creates a test backend with a custom mock event processor
// registered on gRPC instead of the default event store.
func newTestBackendWithMockProcessor(t *testing.T, mockProcessor services_pb.EventProcessorServer) *testBackend {
	t.Helper()

	// Create in-memory stores
	idGen := model_memory.NewIdGeneratorStore()
	wfState := model_memory.NewWorkflowStateStore()
	eventStore := model_memory.NewEventStore()
	cfgStore := model_memory.NewConfigurationStore()

	// Create gRPC server and register stores
	grpcServer := grpc.NewServer()
	services_pb.RegisterIdGeneratorServiceServer(grpcServer, idGen)
	services_pb.RegisterWorkflowStateServiceServer(grpcServer, wfState)
	services_pb.RegisterEventServiceServer(grpcServer, eventStore)
	services_pb.RegisterEventProcessorServer(grpcServer, mockProcessor)
	services_pb.RegisterConfigurationServiceServer(grpcServer, cfgStore)

	// Listen on random port
	lis, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)

	go grpcServer.Serve(lis)

	// Create client connection
	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(auth.ForwardTenantInterceptor()))
	require.NoError(t, err)

	t.Cleanup(func() {
		conn.Close()
		grpcServer.Stop()
	})

	return &testBackend{
		grpcServer:         grpcServer,
		conn:               conn,
		workflowStateStore: wfState,
		eventStore:         eventStore,
		configurationStore: cfgStore,
		idGeneratorStore:   idGen,
	}
}

// clientParams returns WorkflowStateParams with gRPC clients from the test backend.
func (b *testBackend) clientParams() WorkflowStateParams {
	return WorkflowStateParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(b.conn),
		EventStore:         services_pb.NewEventServiceClient(b.conn),
		EventProcessor:     services_pb.NewEventProcessorClient(b.conn),
		IdGeneratorStore:   services_pb.NewIdGeneratorServiceClient(b.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(b.conn),
		TenantMD:           metadata.Pairs(auth.HeaderOrgID, "test-org", auth.HeaderUserID, "test-user", auth.HeaderOrgRole, auth.RoleAdmin),
	}
}

func TestBasicState(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)
	t.Logf("state: %+v", state)
	assert.NotNil(t, state)

	assert.Equal(t, "1000", state.proto.GetWorkflowCfgId())
	assert.NotEmpty(t, state.proto.GetWorkflowId())
	// Entry step (0) should be initialized and completed
	assert.Len(t, state.proto.Steps, 1)
	assert.NotNil(t, state.proto.Steps[0])
	assert.Equal(t, model_pb.StepState_COMPLETED, state.proto.Steps[0].Status)
	assert.Greater(t, state.proto.Ctime, int64(0))
	assert.Equal(t, state.proto.Ctime, state.proto.Mtime)
	// Workflow should start in PENDING state
	assert.Equal(t, model_pb.WorkflowState_PENDING, state.proto.Status)
}

func TestHandleEventStateUpdate(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)
	workflowID := state.proto.GetWorkflowId()
	baseTime := int64(1000)

	// Create event state for step 1
	eventState := &model_pb.EventState{
		EventId:    "evt-1",
		WorkflowId: workflowID,
		StepId:     1,
		Mtime:      baseTime,
	}

	// First create the step in IN_PROGRESS state
	stepState := &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
		Mtime:  baseTime,
	}
	state.proto.Steps[1] = stepState

	err := state.HandleEventStateUpdate(eventState)
	assert.NoError(t, err)

	// Verify step 1 was marked as completed
	assert.Equal(t, model_pb.StepState_COMPLETED, state.proto.Steps[1].Status)
	assert.Equal(t, "evt-1", state.proto.Steps[1].EventId)
	// Workflow should transition to IN_PROGRESS when processing events
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, state.proto.Status)
}

func TestLoadWorkflowState_Success(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	workflowProto := loadTestWorkflowProto(t)

	backend := newTestBackend(t)

	// Create a saved workflow state
	savedState := &model_pb.WorkflowState{
		WorkflowId:    "workflow-123",
		WorkflowCfgId: "1000",
		Steps: map[uint32]*model_pb.StepState{
			1: {
				StepId:  1,
				Status:  model_pb.StepState_EVENT_IN_PROGRESS,
				EventId: "evt-1",
				Mtime:   1000,
			},
		},
		Ctime: 1000,
		Mtime: 2000,
	}

	// Store the workflow state and configuration using direct server references
	backend.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{WorkflowState: savedState})
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: workflowProto})

	params := backend.clientParams()

	// Load the state engine
	state, err := LoadWorkflowState("workflow-123", params)
	assert.NoError(t, err)
	assert.NotNil(t, state)

	// Verify the loaded state
	assert.Equal(t, "workflow-123", state.proto.GetWorkflowId())
	assert.Equal(t, "1000", state.proto.GetWorkflowCfgId())
	assert.Equal(t, int64(1000), state.proto.Ctime)
	assert.Equal(t, int64(2000), state.proto.Mtime)
	assert.Len(t, state.proto.Steps, 1)

	// Verify step states
	step1 := state.proto.Steps[1]
	assert.Equal(t, model_pb.StepState_EVENT_IN_PROGRESS, step1.Status)
	assert.Equal(t, "evt-1", step1.EventId)
}

func TestLoadWorkflowState_NilWorkflowStore(t *testing.T) {
	params := WorkflowStateParams{
		WorkflowStateStore: nil,
		ConfigurationStore: services_pb.NewConfigurationServiceClient(nil),
		TenantMD:           metadata.Pairs(auth.HeaderOrgID, "test-org", auth.HeaderUserID, "test-user", auth.HeaderOrgRole, auth.RoleAdmin),
	}

	state, err := LoadWorkflowState("workflow-123", params)
	assert.Error(t, err)
	assert.Nil(t, state)
	assert.Contains(t, err.Error(), "workflow state store is required")
}

func TestLoadWorkflowState_NilConfigurationStore(t *testing.T) {
	backend := newTestBackend(t)

	params := WorkflowStateParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: nil,
		TenantMD:           metadata.Pairs(auth.HeaderOrgID, "test-org", auth.HeaderUserID, "test-user", auth.HeaderOrgRole, auth.RoleAdmin),
	}

	state, err := LoadWorkflowState("workflow-123", params)
	assert.Error(t, err)
	assert.Nil(t, state)
	assert.Contains(t, err.Error(), "configuration store is required")
}

func TestLoadWorkflowState_EmptyWorkflowId(t *testing.T) {
	backend := newTestBackend(t)
	params := backend.clientParams()

	state, err := LoadWorkflowState("", params)
	assert.Error(t, err)
	assert.Nil(t, state)
	assert.Contains(t, err.Error(), "workflow id is required")
}

func TestLoadWorkflowState_StateNotFound(t *testing.T) {
	backend := newTestBackend(t)
	params := backend.clientParams()

	state, err := LoadWorkflowState("non-existent-workflow", params)
	assert.Error(t, err)
	assert.Nil(t, state)
	assert.Contains(t, err.Error(), "failed to load workflow state")
}

func TestLoadWorkflowState_ConfigNotFound(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	backend := newTestBackend(t)

	// Create a state referencing a non-existent config
	savedState := &model_pb.WorkflowState{
		WorkflowId:    "workflow-123",
		WorkflowCfgId: "9999", // Non-existent config
		Steps:         map[uint32]*model_pb.StepState{},
		Ctime:         1000,
		Mtime:         1000,
	}
	backend.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{WorkflowState: savedState})

	params := backend.clientParams()

	state, err := LoadWorkflowState("workflow-123", params)
	assert.Error(t, err)
	assert.Nil(t, state)
	assert.Contains(t, err.Error(), "workflow configuration not found")
}

func loadTestWorkflow(t *testing.T) *configs.Workflow {
	t.Helper()

	cfgProto, err := configs.ParseConfigsJson([]byte(skuUpgradeWorkflowJSON))
	require.NoError(t, err)

	cfg, err := configs.NewConfigs(auth.TestContext("test-org", "test-user"), cfgProto)
	require.NoError(t, err)

	wf, err := cfg.WorkflowByName("sku_upgrade")
	require.NoError(t, err)
	return wf
}

func loadTestWorkflowProto(t *testing.T) *model_pb.Workflow {
	t.Helper()

	cfgProto, err := configs.ParseConfigsJson([]byte(skuUpgradeWorkflowJSON))
	require.NoError(t, err)

	require.Len(t, cfgProto.Workflows, 1)
	return cfgProto.Workflows[0]
}

// Tests for WorkflowStatus transitions

func TestWorkflowStatus_FullLifecycle(t *testing.T) {
	// Test complete workflow status lifecycle: PENDING -> IN_PROGRESS -> COMPLETED
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()

	// Create new workflow - should be PENDING
	state := NewWorkflowState(wf, params)
	assert.Equal(t, model_pb.WorkflowState_PENDING, state.proto.Status)

	workflowID := state.proto.GetWorkflowId()
	baseTime := int64(1000)

	// Process step 1 - should transition to IN_PROGRESS
	step1State := &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
		Mtime:  baseTime,
	}
	state.proto.Steps[1] = step1State

	eventState1 := &model_pb.EventState{
		EventId:    "evt-1",
		WorkflowId: workflowID,
		StepId:     1,
		Mtime:      baseTime,
	}

	err := state.HandleEventStateUpdate(eventState1)
	assert.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, state.proto.Status)
	assert.Equal(t, model_pb.StepState_COMPLETED, state.proto.Steps[1].Status)

	// Process step 2 (which was triggered by step 1) - should transition to COMPLETED
	// First mark step 2 as IN_PROGRESS
	step2State := state.proto.Steps[2]
	require.NotNil(t, step2State)
	step2EventId := step2State.EventId
	require.NotEmpty(t, step2EventId, "step 2 should have been assigned an event ID")

	step2State.Status = model_pb.StepState_EVENT_IN_PROGRESS

	eventState2 := &model_pb.EventState{
		EventId:    step2EventId,
		WorkflowId: workflowID,
		StepId:     2,
		Mtime:      baseTime + 100,
	}

	err = state.HandleEventStateUpdate(eventState2)
	assert.NoError(t, err)

	// Both result steps (1 and 2) are now completed, workflow should be COMPLETED
	assert.Equal(t, model_pb.StepState_COMPLETED, state.proto.Steps[2].Status)
	assert.Equal(t, model_pb.WorkflowState_COMPLETED, state.proto.Status)
}

func TestWorkflowStatus_StaysPendingUntilEventProcessed(t *testing.T) {
	// Verify workflow stays PENDING until first event is processed
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()

	state := NewWorkflowState(wf, params)
	assert.Equal(t, model_pb.WorkflowState_PENDING, state.proto.Status)

	// Even after creating steps, workflow should remain PENDING
	// until HandleEventStateUpdate is called
	_, err := state.getOrCreateStepState(1)
	assert.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_PENDING, state.proto.Status)
}

func TestWorkflowStatus_CompletedOnlyWhenAllResultStepsDone(t *testing.T) {
	// Test that workflow only transitions to COMPLETED when ALL result steps are done
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()

	state := NewWorkflowState(wf, params)
	state.proto.Status = model_pb.WorkflowState_IN_PROGRESS

	workflowID := state.proto.GetWorkflowId()
	baseTime := int64(1000)

	// Complete step 1 (one of the result steps)
	step1State := &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
		Mtime:  baseTime,
	}
	state.proto.Steps[1] = step1State

	eventState1 := &model_pb.EventState{
		EventId:    "evt-1",
		WorkflowId: workflowID,
		StepId:     1,
		Mtime:      baseTime,
	}

	err := state.HandleEventStateUpdate(eventState1)
	assert.NoError(t, err)
	assert.Equal(t, model_pb.StepState_COMPLETED, state.proto.Steps[1].Status)

	// Workflow should still be IN_PROGRESS because step 2 is not completed
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, state.proto.Status)

	// Now complete step 2
	step2State := state.proto.Steps[2]
	require.NotNil(t, step2State)
	step2EventId := step2State.EventId
	require.NotEmpty(t, step2EventId, "step 2 should have been assigned an event ID")

	step2State.Status = model_pb.StepState_EVENT_IN_PROGRESS

	eventState2 := &model_pb.EventState{
		EventId:    step2EventId,
		WorkflowId: workflowID,
		StepId:     2,
		Mtime:      baseTime + 100,
	}

	err = state.HandleEventStateUpdate(eventState2)
	assert.NoError(t, err)

	// Now that both result steps are completed, workflow should be COMPLETED
	assert.Equal(t, model_pb.WorkflowState_COMPLETED, state.proto.Status)
}

// Pause/Resume Tests

func TestPause_Success(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)

	// First transition to IN_PROGRESS by handling an event
	state.proto.Steps[1] = &model_pb.StepState{
		StepId: 1,
		Status: model_pb.StepState_EVENT_IN_PROGRESS,
		Mtime:  1000,
	}
	state.proto.Status = model_pb.WorkflowState_IN_PROGRESS

	// Pause should succeed
	err := state.Pause("testing pause")
	assert.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_PAUSED, state.proto.Status)
}

func TestPause_NotInProgress(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)

	// Workflow is in PENDING state, pause should fail
	err := state.Pause("")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cannot be paused")
	assert.Equal(t, model_pb.WorkflowState_PENDING, state.proto.Status)
}

func TestResume_Success(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)

	// Set up as paused
	state.proto.Status = model_pb.WorkflowState_PAUSED

	// Resume should succeed
	err := state.Resume()
	assert.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, state.proto.Status)
}

func TestResume_NotPaused(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)

	// Workflow is in PENDING state, resume should fail
	err := state.Resume()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cannot be resumed")
	assert.Equal(t, model_pb.WorkflowState_PENDING, state.proto.Status)
}

func TestPauseBlocksStepActivation(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)
	workflowID := state.proto.GetWorkflowId()

	// Set up step 1 as in progress
	state.proto.Steps[1] = &model_pb.StepState{
		StepId:  1,
		Status:  model_pb.StepState_EVENT_IN_PROGRESS,
		EventId: "evt-1",
		Mtime:   1000,
	}
	state.proto.Status = model_pb.WorkflowState_IN_PROGRESS

	// Pause the workflow
	err := state.Pause("block step activation test")
	require.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_PAUSED, state.proto.Status)

	// Complete step 1 - this should NOT activate step 2 because workflow is paused
	eventState := &model_pb.EventState{
		EventId:    "evt-1",
		WorkflowId: workflowID,
		StepId:     1,
		Mtime:      2000,
	}

	err = state.HandleEventStateUpdate(eventState)
	assert.NoError(t, err)

	// Step 1 should be completed
	assert.Equal(t, model_pb.StepState_COMPLETED, state.proto.Steps[1].Status)

	// Step 2 should NOT exist or should be PENDING_INPUTS (not activated)
	step2 := state.proto.Steps[2]
	if step2 != nil {
		assert.Equal(t, model_pb.StepState_PENDING_INPUTS, step2.Status,
			"step 2 should not be activated while workflow is paused")
	}
}

func TestResumeActivatesPendingSteps(t *testing.T) {
	wf := loadTestWorkflow(t)

	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)

	// Set up: step 0 (entry) and step 1 completed, workflow is paused
	// Step 2 depends on step 0 and step 1, so it should be activated on resume
	state.proto.Steps[0] = &model_pb.StepState{
		StepId:  0,
		Status:  model_pb.StepState_COMPLETED,
		EventId: "evt-entry",
		Mtime:   1000,
	}
	state.proto.Steps[1] = &model_pb.StepState{
		StepId:  1,
		Status:  model_pb.StepState_COMPLETED,
		EventId: "evt-1",
		Mtime:   2000,
	}
	state.proto.Status = model_pb.WorkflowState_PAUSED

	// Resume the workflow
	err := state.Resume()
	assert.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, state.proto.Status)

	// Step 2 should now be activated (EVENT_IN_PROGRESS)
	step2 := state.proto.Steps[2]
	require.NotNil(t, step2, "step 2 should have been created during resume")
	assert.Equal(t, model_pb.StepState_EVENT_IN_PROGRESS, step2.Status,
		"step 2 should be activated after resume")
}

// Test fan-in pattern with multiple inputs
func TestAreAllInputsCompleted_AllInputsComplete(t *testing.T) {
	wf := loadTestWorkflow(t)
	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)

	// Step 2 depends on steps 0 and 1
	// Set up both inputs as completed
	state.proto.Steps[0] = &model_pb.StepState{
		StepId:  0,
		Status:  model_pb.StepState_COMPLETED,
		EventId: "evt-entry",
		Mtime:   1000,
	}
	state.proto.Steps[1] = &model_pb.StepState{
		StepId:  1,
		Status:  model_pb.StepState_COMPLETED,
		EventId: "evt-1",
		Mtime:   2000,
	}

	allCompleted, err := state.areAllInputsCompleted(2)
	assert.NoError(t, err)
	assert.True(t, allCompleted, "all inputs should be completed")
}

func TestAreAllInputsCompleted_SomeInputsNotComplete(t *testing.T) {
	wf := loadTestWorkflow(t)
	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)

	// Step 2 depends on steps 0 and 1
	// Only step 0 is completed, step 1 is in progress
	state.proto.Steps[0] = &model_pb.StepState{
		StepId:  0,
		Status:  model_pb.StepState_COMPLETED,
		EventId: "evt-entry",
		Mtime:   1000,
	}
	state.proto.Steps[1] = &model_pb.StepState{
		StepId:  1,
		Status:  model_pb.StepState_EVENT_IN_PROGRESS,
		EventId: "evt-1",
		Mtime:   2000,
	}

	allCompleted, err := state.areAllInputsCompleted(2)
	assert.NoError(t, err)
	assert.False(t, allCompleted, "not all inputs should be completed")
}

func TestAreAllInputsCompleted_InputStepNotExists(t *testing.T) {
	wf := loadTestWorkflow(t)
	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)

	// Step 2 depends on steps 0 and 1
	// Only step 0 exists, step 1 doesn't exist yet
	state.proto.Steps[0] = &model_pb.StepState{
		StepId:  0,
		Status:  model_pb.StepState_COMPLETED,
		EventId: "evt-entry",
		Mtime:   1000,
	}
	// Note: step 1 is not set

	allCompleted, err := state.areAllInputsCompleted(2)
	assert.NoError(t, err)
	assert.False(t, allCompleted, "should return false when input step state doesn't exist")
}

func TestAreAllInputsCompleted_SingleInput(t *testing.T) {
	wf := loadTestWorkflow(t)
	backend := newTestBackend(t)
	params := backend.clientParams()
	state := NewWorkflowState(wf, params)

	// Step 1 depends only on step 0
	state.proto.Steps[0] = &model_pb.StepState{
		StepId:  0,
		Status:  model_pb.StepState_COMPLETED,
		EventId: "evt-entry",
		Mtime:   1000,
	}

	allCompleted, err := state.areAllInputsCompleted(1)
	assert.NoError(t, err)
	assert.True(t, allCompleted, "single input completed should return true")
}

// mockEventProcessor is a mock that tracks CancelProcessing calls
type mockEventProcessor struct {
	services_pb.UnimplementedEventProcessorServer
	cancelledEvents []string
	mu              sync.Mutex
}

func newMockEventProcessor() *mockEventProcessor {
	return &mockEventProcessor{
		cancelledEvents: make([]string, 0),
	}
}

func (m *mockEventProcessor) ProcessEvent(ctx context.Context, req *services_pb.ProcessEventRequest) (*services_pb.ProcessEventResponse, error) {
	return &services_pb.ProcessEventResponse{}, nil
}

func (m *mockEventProcessor) CancelProcessing(ctx context.Context, req *services_pb.CancelProcessingRequest) (*services_pb.CancelProcessingResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancelledEvents = append(m.cancelledEvents, req.GetEventId())
	return &services_pb.CancelProcessingResponse{}, nil
}

func (m *mockEventProcessor) getCancelledEvents() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]string, len(m.cancelledEvents))
	copy(result, m.cancelledEvents)
	return result
}

// Tests for PauseWorkflow with cancel_processing flag

func TestPauseWorkflow_WithCancelProcessing_CancelsActiveEvents(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	wf := loadTestWorkflow(t)
	workflowProto := loadTestWorkflowProto(t)

	mockProcessor := newMockEventProcessor()
	backend := newTestBackendWithMockProcessor(t, mockProcessor)

	// Store the workflow configuration
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: workflowProto})

	serviceParams := StateEngineServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		EventProcessor:     services_pb.NewEventProcessorClient(backend.conn),
		IdGeneratorStore:   services_pb.NewIdGeneratorServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	}

	service, err := NewStateEngineService(ctx, serviceParams)
	require.NoError(t, err)

	// Create a workflow state with an active step (EVENT_IN_PROGRESS)
	workflowParams := backend.clientParams()
	workflowState := NewWorkflowState(wf, workflowParams)
	workflowId := workflowState.proto.GetWorkflowId()

	// Set up the workflow as IN_PROGRESS with step 1 actively processing
	workflowState.proto.Status = model_pb.WorkflowState_IN_PROGRESS
	workflowState.proto.Steps[1] = &model_pb.StepState{
		StepId:  1,
		Status:  model_pb.StepState_EVENT_IN_PROGRESS,
		EventId: "active-event-1",
		Mtime:   1000,
	}

	// Persist the workflow state
	err = workflowState.PersistState(false)
	require.NoError(t, err)

	// Pause the workflow with cancel_processing = true
	resp, err := service.GetStateEngineServer().PauseWorkflow(ctx, &services_pb.PauseWorkflowRequest{
		WorkflowId:       workflowId,
		Reason:           "test cancel processing",
		CancelProcessing: true,
	})
	require.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_PAUSED, resp.WorkflowState.Status)

	// Verify that CancelProcessing was called for the active event
	cancelledEvents := mockProcessor.getCancelledEvents()
	assert.Len(t, cancelledEvents, 1)
	assert.Contains(t, cancelledEvents, "active-event-1")
}

func TestPauseWorkflow_WithoutCancelProcessing_DoesNotCancelEvents(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	wf := loadTestWorkflow(t)
	workflowProto := loadTestWorkflowProto(t)

	mockProcessor := newMockEventProcessor()
	backend := newTestBackendWithMockProcessor(t, mockProcessor)

	// Store the workflow configuration
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: workflowProto})

	serviceParams := StateEngineServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		EventProcessor:     services_pb.NewEventProcessorClient(backend.conn),
		IdGeneratorStore:   services_pb.NewIdGeneratorServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	}

	service, err := NewStateEngineService(ctx, serviceParams)
	require.NoError(t, err)

	// Create a workflow state with an active step (EVENT_IN_PROGRESS)
	workflowParams := backend.clientParams()
	workflowState := NewWorkflowState(wf, workflowParams)
	workflowId := workflowState.proto.GetWorkflowId()

	// Set up the workflow as IN_PROGRESS with step 1 actively processing
	workflowState.proto.Status = model_pb.WorkflowState_IN_PROGRESS
	workflowState.proto.Steps[1] = &model_pb.StepState{
		StepId:  1,
		Status:  model_pb.StepState_EVENT_IN_PROGRESS,
		EventId: "active-event-1",
		Mtime:   1000,
	}

	// Persist the workflow state
	err = workflowState.PersistState(false)
	require.NoError(t, err)

	// Pause the workflow with cancel_processing = false (default)
	resp, err := service.GetStateEngineServer().PauseWorkflow(ctx, &services_pb.PauseWorkflowRequest{
		WorkflowId:       workflowId,
		Reason:           "test without cancel processing",
		CancelProcessing: false,
	})
	require.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_PAUSED, resp.WorkflowState.Status)

	// Verify that CancelProcessing was NOT called
	cancelledEvents := mockProcessor.getCancelledEvents()
	assert.Len(t, cancelledEvents, 0)
}

func TestPauseWorkflow_WithCancelProcessing_MultipleActiveEvents(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	wf := loadTestWorkflow(t)
	workflowProto := loadTestWorkflowProto(t)

	mockProcessor := newMockEventProcessor()
	backend := newTestBackendWithMockProcessor(t, mockProcessor)

	// Store the workflow configuration
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: workflowProto})

	serviceParams := StateEngineServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		EventProcessor:     services_pb.NewEventProcessorClient(backend.conn),
		IdGeneratorStore:   services_pb.NewIdGeneratorServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	}

	service, err := NewStateEngineService(ctx, serviceParams)
	require.NoError(t, err)

	// Create a workflow state with multiple active steps
	workflowParams := backend.clientParams()
	workflowState := NewWorkflowState(wf, workflowParams)
	workflowId := workflowState.proto.GetWorkflowId()

	// Set up the workflow as IN_PROGRESS with multiple active steps
	workflowState.proto.Status = model_pb.WorkflowState_IN_PROGRESS
	workflowState.proto.Steps[1] = &model_pb.StepState{
		StepId:  1,
		Status:  model_pb.StepState_EVENT_IN_PROGRESS,
		EventId: "active-event-1",
		Mtime:   1000,
	}
	workflowState.proto.Steps[2] = &model_pb.StepState{
		StepId:  2,
		Status:  model_pb.StepState_EVENT_IN_PROGRESS,
		EventId: "active-event-2",
		Mtime:   1000,
	}

	// Persist the workflow state
	err = workflowState.PersistState(false)
	require.NoError(t, err)

	// Pause the workflow with cancel_processing = true
	resp, err := service.GetStateEngineServer().PauseWorkflow(ctx, &services_pb.PauseWorkflowRequest{
		WorkflowId:       workflowId,
		Reason:           "test multiple active events",
		CancelProcessing: true,
	})
	require.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_PAUSED, resp.WorkflowState.Status)

	// Verify that CancelProcessing was called for both active events
	cancelledEvents := mockProcessor.getCancelledEvents()
	assert.Len(t, cancelledEvents, 2)
	assert.Contains(t, cancelledEvents, "active-event-1")
	assert.Contains(t, cancelledEvents, "active-event-2")
}

func TestPauseWorkflow_WithCancelProcessing_OnlyActiveEventsAreCancelled(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	wf := loadTestWorkflow(t)
	workflowProto := loadTestWorkflowProto(t)

	mockProcessor := newMockEventProcessor()
	backend := newTestBackendWithMockProcessor(t, mockProcessor)

	// Store the workflow configuration
	backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{WorkflowCfg: workflowProto})

	serviceParams := StateEngineServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		EventProcessor:     services_pb.NewEventProcessorClient(backend.conn),
		IdGeneratorStore:   services_pb.NewIdGeneratorServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	}

	service, err := NewStateEngineService(ctx, serviceParams)
	require.NoError(t, err)

	// Create a workflow state with mixed step statuses
	workflowParams := backend.clientParams()
	workflowState := NewWorkflowState(wf, workflowParams)
	workflowId := workflowState.proto.GetWorkflowId()

	// Set up the workflow with mixed step statuses
	workflowState.proto.Status = model_pb.WorkflowState_IN_PROGRESS
	workflowState.proto.Steps[0] = &model_pb.StepState{
		StepId:  0,
		Status:  model_pb.StepState_COMPLETED, // Already completed - should NOT be cancelled
		EventId: "completed-event",
		Mtime:   1000,
	}
	workflowState.proto.Steps[1] = &model_pb.StepState{
		StepId:  1,
		Status:  model_pb.StepState_EVENT_IN_PROGRESS, // Active - should be cancelled
		EventId: "active-event-1",
		Mtime:   1000,
	}
	workflowState.proto.Steps[2] = &model_pb.StepState{
		StepId:  2,
		Status:  model_pb.StepState_PENDING_INPUTS, // Pending - should NOT be cancelled
		EventId: "",
		Mtime:   1000,
	}

	// Persist the workflow state
	err = workflowState.PersistState(false)
	require.NoError(t, err)

	// Pause the workflow with cancel_processing = true
	resp, err := service.GetStateEngineServer().PauseWorkflow(ctx, &services_pb.PauseWorkflowRequest{
		WorkflowId:       workflowId,
		Reason:           "test only active events",
		CancelProcessing: true,
	})
	require.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_PAUSED, resp.WorkflowState.Status)

	// Verify that only the active event was cancelled
	cancelledEvents := mockProcessor.getCancelledEvents()
	assert.Len(t, cancelledEvents, 1)
	assert.Contains(t, cancelledEvents, "active-event-1")
	assert.NotContains(t, cancelledEvents, "completed-event")
}
