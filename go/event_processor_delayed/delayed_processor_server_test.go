// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_delayed

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// testBackend holds a gRPC server with mock stores and a client connection to it.
type testBackend struct {
	conn *grpc.ClientConn
}

// newTestBackend creates a gRPC server, registers the provided services, and returns a client connection.
func newTestBackend(t *testing.T, registerFn func(s *grpc.Server)) *testBackend {
	t.Helper()

	grpcServer := grpc.NewServer()
	registerFn(grpcServer)

	lis, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)

	go grpcServer.Serve(lis)

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)

	t.Cleanup(func() {
		conn.Close()
		grpcServer.Stop()
	})

	return &testBackend{conn: conn}
}

// Mock implementations for testing

type mockWorkflowStateStore struct {
	services_pb.UnimplementedWorkflowStateServiceServer
	workflowStates map[string]*model_pb.WorkflowState
}

func (m *mockWorkflowStateStore) GetWorkflowState(ctx context.Context, req *services_pb.GetWorkflowStateRequest) (*services_pb.GetWorkflowStateResponse, error) {
	state, ok := m.workflowStates[req.GetWorkflowId()]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "workflow state not found")
	}
	return &services_pb.GetWorkflowStateResponse{WorkflowState: state}, nil
}

type mockConfigurationStore struct {
	services_pb.UnimplementedConfigurationServiceServer
	workflowConfigs map[string]*model_pb.Workflow
}

func (m *mockConfigurationStore) GetWorkflowConfiguration(ctx context.Context, req *services_pb.GetWorkflowConfigurationRequest) (*services_pb.GetWorkflowConfigurationResponse, error) {
	cfg, ok := m.workflowConfigs[req.GetWorkflowCfgId()]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "workflow config not found")
	}
	return &services_pb.GetWorkflowConfigurationResponse{WorkflowCfg: cfg}, nil
}

type mockEventStore struct {
	services_pb.UnimplementedEventServiceServer
	mu          sync.Mutex
	events      map[string]*model_pb.Event
	eventStates map[string]*model_pb.EventState
}

func (m *mockEventStore) StoreEvent(ctx context.Context, req *services_pb.StoreEventRequest) (*services_pb.StoreEventResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.events == nil {
		m.events = make(map[string]*model_pb.Event)
	}
	m.events[req.GetEvent().GetEventId()] = req.GetEvent()
	return &services_pb.StoreEventResponse{}, nil
}

func (m *mockEventStore) StoreEventState(ctx context.Context, req *services_pb.StoreEventStateRequest) (*services_pb.StoreEventStateResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.eventStates == nil {
		m.eventStates = make(map[string]*model_pb.EventState)
	}
	m.eventStates[req.GetEventState().GetEventId()] = req.GetEventState()
	return &services_pb.StoreEventStateResponse{}, nil
}

type mockStateEngine struct {
	services_pb.UnimplementedStateEngineServiceServer
	mu           sync.Mutex
	updates      []*model_pb.EventState
	done         chan struct{}
	expectedDone int
}

func (m *mockStateEngine) HandleEventStateUpdate(ctx context.Context, req *services_pb.HandleEventStateUpdateRequest) (*services_pb.HandleEventStateUpdateResponse, error) {
	m.mu.Lock()
	m.updates = append(m.updates, req.GetEventState())
	if m.done != nil && len(m.updates) >= m.expectedDone {
		close(m.done)
		m.done = nil
	}
	m.mu.Unlock()
	return &services_pb.HandleEventStateUpdateResponse{}, nil
}

func (m *mockStateEngine) waitForUpdates(count int, timeout time.Duration) bool {
	m.mu.Lock()
	m.expectedDone = count
	m.done = make(chan struct{})
	ch := m.done
	if len(m.updates) >= count {
		close(m.done)
		m.done = nil
		m.mu.Unlock()
		return true
	}
	m.mu.Unlock()

	select {
	case <-ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

type mockIdGenerator struct {
	services_pb.UnimplementedIdGeneratorServiceServer
	mu     sync.Mutex
	nextId int
}

func (m *mockIdGenerator) Next(ctx context.Context, req *services_pb.NextIdRequest) (*services_pb.NextIdResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextId++
	return &services_pb.NextIdResponse{Id: "generated-id-" + string(rune('0'+m.nextId))}, nil
}

func mustNewStruct(m map[string]interface{}) *structpb.Struct {
	s, _ := structpb.NewStruct(m)
	return s
}

func TestDelayedProcessor_ProcessEvent_SchedulesEvent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	mockWsStore := &mockWorkflowStateStore{
		workflowStates: map[string]*model_pb.WorkflowState{
			"w1": {WorkflowId: "w1", WorkflowCfgId: "cfg1"},
		},
	}

	mockCfgStore := &mockConfigurationStore{
		workflowConfigs: map[string]*model_pb.Workflow{
			"cfg1": {
				Id:   "cfg1",
				Name: "test-workflow",
				Steps: []*model_pb.Step{
					{
						Id:   1,
						Name: "delayed_step",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Delayed{
									Delayed: &model_pb.DelayedProcessor{
										DurationMs: 100, // 100ms delay
									},
								},
							},
						},
					},
				},
			},
		},
	}

	mockEvtStore := &mockEventStore{}
	mockStateEng := &mockStateEngine{}
	mockIdGen := &mockIdGenerator{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewDelayedEventProcessorService(ctx, DelayedEventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
	})
	require.NoError(t, err)
	defer service.Close()

	// Process a delayed event
	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1, WorkflowCfgId: "cfg1"},
	}

	resp, err := service.GetDelayedProcessorServer().ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Wait for the delayed event to complete (100ms delay + some buffer)
	completed := mockStateEng.waitForUpdates(1, 500*time.Millisecond)
	require.True(t, completed, "delayed event should complete within timeout")

	// Verify the state engine was notified
	mockStateEng.mu.Lock()
	require.Len(t, mockStateEng.updates, 1, "should have 1 state update")
	update := mockStateEng.updates[0]
	mockStateEng.mu.Unlock()

	assert.Equal(t, "w1", update.GetWorkflowId())
	assert.Equal(t, uint32(1), update.GetStepId())

	// Verify output event was stored
	mockEvtStore.mu.Lock()
	require.Len(t, mockEvtStore.events, 1, "should have 1 event stored")
	for _, evt := range mockEvtStore.events {
		fields := evt.GetEvent().GetFields()
		assert.Equal(t, "completed", fields["delayed_result"].GetStringValue())
		assert.NotZero(t, fields["scheduled_at"].GetNumberValue())
		assert.NotZero(t, fields["executed_at"].GetNumberValue())
		assert.Equal(t, float64(100), fields["duration_ms"].GetNumberValue())
	}
	mockEvtStore.mu.Unlock()
}

func TestDelayedProcessor_CancelProcessing_RemovesScheduledEvent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	mockWsStore := &mockWorkflowStateStore{
		workflowStates: map[string]*model_pb.WorkflowState{
			"w1": {WorkflowId: "w1", WorkflowCfgId: "cfg1"},
		},
	}

	mockCfgStore := &mockConfigurationStore{
		workflowConfigs: map[string]*model_pb.Workflow{
			"cfg1": {
				Id:   "cfg1",
				Name: "test-workflow",
				Steps: []*model_pb.Step{
					{
						Id:   1,
						Name: "delayed_step",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Delayed{
									Delayed: &model_pb.DelayedProcessor{
										DurationMs: 5000, // 5 second delay - won't complete during test
									},
								},
							},
						},
					},
				},
			},
		},
	}

	mockEvtStore := &mockEventStore{}
	mockStateEng := &mockStateEngine{}
	mockIdGen := &mockIdGenerator{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewDelayedEventProcessorService(ctx, DelayedEventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
	})
	require.NoError(t, err)
	defer service.Close()

	// Schedule a delayed event
	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1, WorkflowCfgId: "cfg1"},
	}

	_, err = service.GetDelayedProcessorServer().ProcessEvent(ctx, req)
	require.NoError(t, err)

	// Cancel the event before it executes
	cancelResp, err := service.GetDelayedProcessorServer().CancelProcessing(ctx, &services_pb.CancelProcessingRequest{
		EventId: "e1",
	})
	require.NoError(t, err)
	require.NotNil(t, cancelResp)

	// Wait a bit to ensure the event doesn't execute
	time.Sleep(200 * time.Millisecond)

	// Verify the state engine was NOT notified (event was cancelled)
	mockStateEng.mu.Lock()
	assert.Len(t, mockStateEng.updates, 0, "should have no state updates after cancellation")
	mockStateEng.mu.Unlock()

	// Try to cancel again - should get NotFound
	_, err = service.GetDelayedProcessorServer().CancelProcessing(ctx, &services_pb.CancelProcessingRequest{
		EventId: "e1",
	})
	require.Error(t, err)
	assert.Equal(t, codes.NotFound, status.Code(err))
}

func TestDelayedProcessor_ProcessEvent_RejectsNonDelayedProcessor(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	mockWsStore := &mockWorkflowStateStore{
		workflowStates: map[string]*model_pb.WorkflowState{
			"w1": {WorkflowId: "w1", WorkflowCfgId: "cfg1"},
		},
	}

	mockCfgStore := &mockConfigurationStore{
		workflowConfigs: map[string]*model_pb.Workflow{
			"cfg1": {
				Id:   "cfg1",
				Name: "test-workflow",
				Steps: []*model_pb.Step{
					{
						Id:   1,
						Name: "http_step",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas: []*model_pb.Lambda{{Url: "http://example.com"}},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
	})

	service, err := NewDelayedEventProcessorService(ctx, DelayedEventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	})
	require.NoError(t, err)
	defer service.Close()

	// Try to process an HTTP processor event with the delayed processor
	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1, WorkflowCfgId: "cfg1"},
	}

	_, err = service.GetDelayedProcessorServer().ProcessEvent(ctx, req)
	require.Error(t, err)
	assert.Equal(t, codes.FailedPrecondition, status.Code(err))
	assert.Contains(t, err.Error(), "not a delayed processor")
}

func TestDelayedProcessor_ProcessEvent_ValidationErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	service, err := NewDelayedEventProcessorService(ctx, DelayedEventProcessorServiceParams{})
	require.NoError(t, err)
	defer service.Close()

	tests := []struct {
		name    string
		req     *services_pb.ProcessEventRequest
		errCode codes.Code
	}{
		{
			name:    "nil event",
			req:     &services_pb.ProcessEventRequest{EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1}},
			errCode: codes.InvalidArgument,
		},
		{
			name:    "nil event state",
			req:     &services_pb.ProcessEventRequest{Event: &model_pb.Event{EventId: "e1"}},
			errCode: codes.InvalidArgument,
		},
		{
			name:    "empty event id",
			req:     &services_pb.ProcessEventRequest{Event: &model_pb.Event{}, EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1}},
			errCode: codes.InvalidArgument,
		},
		{
			name:    "empty workflow id",
			req:     &services_pb.ProcessEventRequest{Event: &model_pb.Event{EventId: "e1"}, EventState: &model_pb.EventState{StepId: 1}},
			errCode: codes.InvalidArgument,
		},
		{
			name:    "zero step id",
			req:     &services_pb.ProcessEventRequest{Event: &model_pb.Event{EventId: "e1"}, EventState: &model_pb.EventState{WorkflowId: "w1"}},
			errCode: codes.InvalidArgument,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := service.GetDelayedProcessorServer().ProcessEvent(ctx, tt.req)
			require.Error(t, err)
			assert.Equal(t, tt.errCode, status.Code(err))
		})
	}
}

func TestDelayedProcessor_MultipleEventsOrdering(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	mockWsStore := &mockWorkflowStateStore{
		workflowStates: map[string]*model_pb.WorkflowState{
			"w1": {WorkflowId: "w1", WorkflowCfgId: "cfg1"},
		},
	}

	mockCfgStore := &mockConfigurationStore{
		workflowConfigs: map[string]*model_pb.Workflow{
			"cfg1": {
				Id:   "cfg1",
				Name: "test-workflow",
				Steps: []*model_pb.Step{
					{
						Id:   1,
						Name: "short_delay",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Delayed{
									Delayed: &model_pb.DelayedProcessor{
										DurationMs: 50, // 50ms delay
									},
								},
							},
						},
					},
					{
						Id:   2,
						Name: "long_delay",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Delayed{
									Delayed: &model_pb.DelayedProcessor{
										DurationMs: 200, // 200ms delay
									},
								},
							},
						},
					},
				},
			},
		},
	}

	mockEvtStore := &mockEventStore{}
	mockStateEng := &mockStateEngine{}
	mockIdGen := &mockIdGenerator{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewDelayedEventProcessorService(ctx, DelayedEventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
	})
	require.NoError(t, err)
	defer service.Close()

	// Schedule long delay first
	_, err = service.GetDelayedProcessorServer().ProcessEvent(ctx, &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "long", Event: mustNewStruct(map[string]interface{}{})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 2, WorkflowCfgId: "cfg1"},
	})
	require.NoError(t, err)

	// Then schedule short delay
	_, err = service.GetDelayedProcessorServer().ProcessEvent(ctx, &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "short", Event: mustNewStruct(map[string]interface{}{})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1, WorkflowCfgId: "cfg1"},
	})
	require.NoError(t, err)

	// Wait for both events to complete
	completed := mockStateEng.waitForUpdates(2, 1*time.Second)
	require.True(t, completed, "both delayed events should complete within timeout")

	// Verify ordering: short delay should complete before long delay
	mockStateEng.mu.Lock()
	require.Len(t, mockStateEng.updates, 2)
	// First update should be from step 1 (short delay)
	assert.Equal(t, uint32(1), mockStateEng.updates[0].GetStepId(), "short delay should complete first")
	// Second update should be from step 2 (long delay)
	assert.Equal(t, uint32(2), mockStateEng.updates[1].GetStepId(), "long delay should complete second")
	mockStateEng.mu.Unlock()
}
