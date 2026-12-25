// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_memory

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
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

	"github.com/wolveflake/wolveflow/go/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// mockWorkflowStateStore is a mock implementation of WorkflowStateServiceServer
type mockWorkflowStateStore struct {
	services_pb.UnimplementedWorkflowStateServiceServer
	workflowStates map[string]*model_pb.WorkflowState
	getErr         error
}

func (m *mockWorkflowStateStore) GetWorkflowState(ctx context.Context, req *services_pb.GetWorkflowStateRequest) (*services_pb.GetWorkflowStateResponse, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	ws, ok := m.workflowStates[req.GetWorkflowId()]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "workflow state not found")
	}
	return &services_pb.GetWorkflowStateResponse{WorkflowState: ws}, nil
}

// mockConfigurationStore is a mock implementation of ConfigurationServiceServer
type mockConfigurationStore struct {
	services_pb.UnimplementedConfigurationServiceServer
	workflowConfigs map[string]*model_pb.Workflow
	getErr          error
}

func (m *mockConfigurationStore) GetWorkflowConfiguration(ctx context.Context, req *services_pb.GetWorkflowConfigurationRequest) (*services_pb.GetWorkflowConfigurationResponse, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	cfg, ok := m.workflowConfigs[req.GetWorkflowCfgId()]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "workflow configuration not found")
	}
	return &services_pb.GetWorkflowConfigurationResponse{WorkflowCfg: cfg}, nil
}

func (m *mockConfigurationStore) SetWorkflowConfiguration(ctx context.Context, req *services_pb.SetWorkflowConfigurationRequest) (*services_pb.SetWorkflowConfigurationResponse, error) {
	if m.workflowConfigs == nil {
		m.workflowConfigs = make(map[string]*model_pb.Workflow)
	}
	cfg := req.GetWorkflowCfg()
	m.workflowConfigs[cfg.GetId()] = cfg
	return &services_pb.SetWorkflowConfigurationResponse{}, nil
}

// mockEventStore is a mock implementation of EventServiceServer
type mockEventStore struct {
	services_pb.UnimplementedEventServiceServer
	events      map[string]*model_pb.Event
	eventStates map[string]*model_pb.EventState
	storeErr    error
	getErr      error
}

func (m *mockEventStore) GetEvent(ctx context.Context, req *services_pb.GetEventRequest) (*services_pb.GetEventResponse, error) {
	if m.getErr != nil {
		return nil, m.getErr
	}
	if m.events == nil {
		return nil, status.Errorf(codes.NotFound, "event not found")
	}
	event, ok := m.events[req.GetEventId()]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "event not found")
	}
	return &services_pb.GetEventResponse{Event: event}, nil
}

func (m *mockEventStore) StoreEvent(ctx context.Context, req *services_pb.StoreEventRequest) (*services_pb.StoreEventResponse, error) {
	if m.storeErr != nil {
		return nil, m.storeErr
	}
	if m.events == nil {
		m.events = make(map[string]*model_pb.Event)
	}
	m.events[req.GetEvent().GetEventId()] = req.GetEvent()
	return &services_pb.StoreEventResponse{}, nil
}

func (m *mockEventStore) StoreEventState(ctx context.Context, req *services_pb.StoreEventStateRequest) (*services_pb.StoreEventStateResponse, error) {
	if m.storeErr != nil {
		return nil, m.storeErr
	}
	if m.eventStates == nil {
		m.eventStates = make(map[string]*model_pb.EventState)
	}
	m.eventStates[req.GetEventState().GetEventId()] = req.GetEventState()
	return &services_pb.StoreEventStateResponse{}, nil
}

// mockStateEngine is a mock implementation of StateEngineServiceServer
type mockStateEngine struct {
	services_pb.UnimplementedStateEngineServiceServer
	handleErr   error
	lastRequest *services_pb.HandleEventStateUpdateRequest
	done        chan struct{} // signals when HandleEventStateUpdate is called
	mu          sync.Mutex
}

func (m *mockStateEngine) HandleEventStateUpdate(ctx context.Context, req *services_pb.HandleEventStateUpdateRequest) (*services_pb.HandleEventStateUpdateResponse, error) {
	m.mu.Lock()
	m.lastRequest = req
	m.mu.Unlock()

	if m.done != nil {
		close(m.done)
	}
	if m.handleErr != nil {
		return nil, m.handleErr
	}
	return &services_pb.HandleEventStateUpdateResponse{}, nil
}

// waitForCompletion waits for async processing to complete (up to timeout)
func (m *mockStateEngine) waitForCompletion(timeout time.Duration) bool {
	if m.done == nil {
		return false
	}
	select {
	case <-m.done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// mockIdGenerator is a mock implementation of IdGeneratorServiceServer
type mockIdGenerator struct {
	services_pb.UnimplementedIdGeneratorServiceServer
	nextId  string
	nextErr error
	counter int
}

func (m *mockIdGenerator) Next(ctx context.Context, req *services_pb.NextIdRequest) (*services_pb.NextIdResponse, error) {
	if m.nextErr != nil {
		return nil, m.nextErr
	}
	m.counter++
	id := m.nextId
	if id == "" {
		id = fmt.Sprintf("generated-id-%d", m.counter)
	}
	return &services_pb.NextIdResponse{Id: id}, nil
}

// countingMockStateEngine is a mock that uses a WaitGroup to track completion
type countingMockStateEngine struct {
	services_pb.UnimplementedStateEngineServiceServer
	wg *sync.WaitGroup
}

func (m *countingMockStateEngine) HandleEventStateUpdate(ctx context.Context, req *services_pb.HandleEventStateUpdateRequest) (*services_pb.HandleEventStateUpdateResponse, error) {
	if m.wg != nil {
		m.wg.Done()
	}
	return &services_pb.HandleEventStateUpdateResponse{}, nil
}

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

func TestNewEventProcessorService(t *testing.T) {
	ctx := context.Background()

	params := EventProcessorServiceParams{
		Server: nil,
	}

	service, err := NewEventProcessorService(ctx, params)
	require.NoError(t, err)
	require.NotNil(t, service)

	err = service.Close()
	assert.NoError(t, err)
}

func TestProcessEvent_ValidationErrors(t *testing.T) {
	ctx := context.Background()

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{})
	require.NoError(t, err)
	defer service.Close()

	tests := []struct {
		name        string
		req         *services_pb.ProcessEventRequest
		wantCode    codes.Code
		wantMsgPart string
	}{
		{
			name:        "nil event",
			req:         &services_pb.ProcessEventRequest{EventState: &model_pb.EventState{EventId: "e1", WorkflowId: "w1", StepId: 1}},
			wantCode:    codes.InvalidArgument,
			wantMsgPart: "event is required",
		},
		{
			name:        "nil event_state",
			req:         &services_pb.ProcessEventRequest{Event: &model_pb.Event{EventId: "e1"}},
			wantCode:    codes.InvalidArgument,
			wantMsgPart: "event_state is required",
		},
		{
			name: "empty event_id",
			req: &services_pb.ProcessEventRequest{
				Event:      &model_pb.Event{},
				EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
			},
			wantCode:    codes.InvalidArgument,
			wantMsgPart: "event.event_id is required",
		},
		{
			name: "empty workflow_id",
			req: &services_pb.ProcessEventRequest{
				Event:      &model_pb.Event{EventId: "e1"},
				EventState: &model_pb.EventState{StepId: 1},
			},
			wantCode:    codes.InvalidArgument,
			wantMsgPart: "event_state.workflow_id is required",
		},
		{
			name: "zero step_id",
			req: &services_pb.ProcessEventRequest{
				Event:      &model_pb.Event{EventId: "e1"},
				EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 0},
			},
			wantCode:    codes.InvalidArgument,
			wantMsgPart: "event_state.step_id is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := service.eventProcessorServer.ProcessEvent(ctx, tt.req)
			assert.Nil(t, resp)
			assert.Error(t, err)

			st, ok := status.FromError(err)
			require.True(t, ok, "error should be a gRPC status")
			assert.Equal(t, tt.wantCode, st.Code())
			assert.Contains(t, st.Message(), tt.wantMsgPart)
		})
	}
}

func TestProcessEvent_WorkflowStateStoreNotConfigured(t *testing.T) {
	ctx := context.Background()

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1"},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	assert.Nil(t, resp)
	assert.Error(t, err)

	st, _ := status.FromError(err)
	assert.Equal(t, codes.NotFound, st.Code())
	assert.Contains(t, st.Message(), "workflow state store not configured")
}

func TestProcessEvent_WorkflowStateNotFound(t *testing.T) {
	ctx := context.Background()

	mockStore := &mockWorkflowStateStore{
		workflowStates: make(map[string]*model_pb.WorkflowState),
	}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockStore)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1"},
		EventState: &model_pb.EventState{WorkflowId: "nonexistent", StepId: 1},
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	assert.Nil(t, resp)
	assert.Error(t, err)

	st, _ := status.FromError(err)
	assert.Equal(t, codes.NotFound, st.Code())
}

func TestProcessEvent_ConfigurationStoreNotConfigured(t *testing.T) {
	ctx := context.Background()

	mockStore := &mockWorkflowStateStore{
		workflowStates: map[string]*model_pb.WorkflowState{
			"w1": {WorkflowId: "w1", WorkflowCfgId: "cfg1"},
		},
	}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockStore)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1"},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	assert.Nil(t, resp)
	assert.Error(t, err)

	st, _ := status.FromError(err)
	assert.Equal(t, codes.NotFound, st.Code())
	assert.Contains(t, st.Message(), "configuration store not configured")
}

func TestProcessEvent_WorkflowConfigNotFound(t *testing.T) {
	ctx := context.Background()

	mockWsStore := &mockWorkflowStateStore{
		workflowStates: map[string]*model_pb.WorkflowState{
			"w1": {WorkflowId: "w1", WorkflowCfgId: "cfg1"},
		},
	}

	mockCfgStore := &mockConfigurationStore{
		workflowConfigs: make(map[string]*model_pb.Workflow),
	}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1"},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	assert.Nil(t, resp)
	assert.Error(t, err)

	st, _ := status.FromError(err)
	assert.Equal(t, codes.NotFound, st.Code())
}

func TestProcessEvent_StepNotFound(t *testing.T) {
	ctx := context.Background()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas: []*model_pb.Lambda{{Url: "http://localhost:8080"}},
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

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1"},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 99}, // non-existent step
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	assert.Nil(t, resp)
	assert.Error(t, err)

	st, _ := status.FromError(err)
	assert.Equal(t, codes.NotFound, st.Code())
	assert.Contains(t, st.Message(), "step 99 not found")
}

func TestProcessEvent_LambdaCallSuccess(t *testing.T) {
	ctx := context.Background()

	// Create mock lambda server
	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 2,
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
	mockStateEng := &mockStateEngine{done: make(chan struct{})}
	mockIdGen := &mockIdGenerator{nextId: "output-event-123"}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1, WorkflowCfgId: "cfg1"},
	}

	// ProcessEvent now returns immediately (non-blocking)
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Wait for async processing to complete
	completed := mockStateEng.waitForCompletion(5 * time.Second)
	require.True(t, completed, "async processing should complete within timeout")

	// Verify event was stored
	assert.NotNil(t, mockEvtStore.events["output-event-123"])
	storedEvent := mockEvtStore.events["output-event-123"]
	assert.Equal(t, "output-event-123", storedEvent.GetEventId())
	assert.NotNil(t, storedEvent.GetEvent())
	// Verify the result field is present in the stored event
	resultVal := storedEvent.GetEvent().GetFields()["result"]
	assert.NotNil(t, resultVal)
	assert.Equal(t, "success", resultVal.GetStringValue())

	// Verify event state was stored
	assert.NotNil(t, mockEvtStore.eventStates["output-event-123"])
	storedState := mockEvtStore.eventStates["output-event-123"]
	assert.Equal(t, "output-event-123", storedState.GetEventId())
	assert.Equal(t, "w1", storedState.GetWorkflowId())
	assert.Equal(t, uint32(1), storedState.GetStepId())

	// Verify state engine was called
	mockStateEng.mu.Lock()
	lastReq := mockStateEng.lastRequest
	mockStateEng.mu.Unlock()
	assert.NotNil(t, lastReq)
	assert.Equal(t, "output-event-123", lastReq.GetEventState().GetEventId())
}

func TestProcessEvent_LambdaCallWithRetry(t *testing.T) {
	ctx := context.Background()

	var mu sync.Mutex
	callCount := 0
	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		callCount++
		count := callCount
		mu.Unlock()
		if count < 2 {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("temporary error"))
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 3,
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
	mockStateEng := &mockStateEngine{done: make(chan struct{})}
	mockIdGen := &mockIdGenerator{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	// ProcessEvent returns immediately (non-blocking)
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Wait for async processing to complete
	completed := mockStateEng.waitForCompletion(5 * time.Second)
	require.True(t, completed, "async processing should complete within timeout")

	mu.Lock()
	finalCount := callCount
	mu.Unlock()
	assert.GreaterOrEqual(t, finalCount, 2, "should have retried at least once")
}

func TestProcessEvent_LambdaCallExhaustedRetries(t *testing.T) {
	ctx := context.Background()

	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("always fails"))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 1,
									},
								},
							},
						},
					},
				},
			},
		},
	}

	mockStateEng := &mockStateEngine{done: make(chan struct{})}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	// ProcessEvent returns immediately (non-blocking), error happens in background
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// The permanent lambda failure must be reported to the state engine so
	// it can apply the step's failure policy (silent drops stall the run).
	completed := mockStateEng.waitForCompletion(500 * time.Millisecond)
	assert.True(t, completed, "state engine should receive a failure report when the lambda fails")
	mockStateEng.mu.Lock()
	require.NotNil(t, mockStateEng.lastRequest)
	assert.NotEmpty(t, mockStateEng.lastRequest.GetEventState().GetError())
	assert.Equal(t, uint32(1), mockStateEng.lastRequest.GetEventState().GetStepId())
	mockStateEng.mu.Unlock()
}

func TestProcessEvent_InvalidJSONResponse(t *testing.T) {
	ctx := context.Background()

	// Lambda returns invalid JSON
	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("not valid json"))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
									},
								},
							},
						},
					},
				},
			},
		},
	}

	mockStateEng := &mockStateEngine{done: make(chan struct{})}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	// ProcessEvent returns immediately (non-blocking), error happens in background
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// The failure (lambda call or JSON validation) must be reported to the
	// state engine so it can apply the step's failure policy.
	completed := mockStateEng.waitForCompletion(500 * time.Millisecond)
	assert.True(t, completed, "state engine should receive a failure report")
	mockStateEng.mu.Lock()
	require.NotNil(t, mockStateEng.lastRequest)
	assert.NotEmpty(t, mockStateEng.lastRequest.GetEventState().GetError())
	mockStateEng.mu.Unlock()
}

func TestProcessEvent_IdGeneratorNotConfigured(t *testing.T) {
	ctx := context.Background()

	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
									},
								},
							},
						},
					},
				},
			},
		},
	}

	mockStateEng := &mockStateEngine{done: make(chan struct{})}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
	})

	// No IdGenerator provided
	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	// ProcessEvent returns immediately (non-blocking), error happens in background
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// The lambda call fails under safehttp (loopback target), which is now
	// reported to the state engine as a permanent step failure; the id
	// generator is never reached.
	completed := mockStateEng.waitForCompletion(500 * time.Millisecond)
	assert.True(t, completed, "state engine should receive a failure report")
	mockStateEng.mu.Lock()
	require.NotNil(t, mockStateEng.lastRequest)
	assert.NotEmpty(t, mockStateEng.lastRequest.GetEventState().GetError())
	mockStateEng.mu.Unlock()
}

func TestProcessEvent_EventStoreNotConfigured(t *testing.T) {
	ctx := context.Background()

	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
									},
								},
							},
						},
					},
				},
			},
		},
	}

	mockIdGen := &mockIdGenerator{}
	mockStateEng := &mockStateEngine{done: make(chan struct{})}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
	})

	// No EventStore provided
	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	// ProcessEvent returns immediately (non-blocking), error happens in background
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// The lambda call fails under safehttp (loopback target), which is now
	// reported to the state engine as a permanent step failure; the event
	// store is never reached.
	completed := mockStateEng.waitForCompletion(500 * time.Millisecond)
	assert.True(t, completed, "state engine should receive a failure report")
	mockStateEng.mu.Lock()
	require.NotNil(t, mockStateEng.lastRequest)
	assert.NotEmpty(t, mockStateEng.lastRequest.GetEventState().GetError())
	mockStateEng.mu.Unlock()
}

func TestProcessEvent_StateEngineNotConfigured(t *testing.T) {
	ctx := context.Background()

	lambdaCalled := make(chan struct{})
	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
		close(lambdaCalled)
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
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
	mockIdGen := &mockIdGenerator{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	// No StateEngine provided
	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	// ProcessEvent returns immediately (non-blocking), error happens in background
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Wait for lambda to be called (processing continues in background)
	select {
	case <-lambdaCalled:
		// Lambda was called, but state engine will fail because it's not configured
	case <-time.After(5 * time.Second):
		t.Fatal("lambda was not called within timeout")
	}

	// Give some time for async processing to attempt state engine call
	time.Sleep(100 * time.Millisecond)
}

func TestProcessEvent_EventStoreError(t *testing.T) {
	ctx := context.Background()

	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
									},
								},
							},
						},
					},
				},
			},
		},
	}

	mockEvtStore := &mockEventStore{storeErr: fmt.Errorf("database error")}
	mockStateEng := &mockStateEngine{done: make(chan struct{})}
	mockIdGen := &mockIdGenerator{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	// ProcessEvent returns immediately (non-blocking), error happens in background
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// State engine should NOT be called because event store failed
	completed := mockStateEng.waitForCompletion(500 * time.Millisecond)
	assert.False(t, completed, "state engine should not be called when event store fails")
}

func TestProcessEvent_StateEngineError(t *testing.T) {
	ctx := context.Background()

	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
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
	mockStateEng := &mockStateEngine{handleErr: fmt.Errorf("state engine error"), done: make(chan struct{})}
	mockIdGen := &mockIdGenerator{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	// ProcessEvent returns immediately (non-blocking), error happens in background
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// State engine IS called (even though it returns an error), so we wait for completion
	completed := mockStateEng.waitForCompletion(5 * time.Second)
	assert.True(t, completed, "state engine should be called even though it will return an error")
}

func TestLambdaCaller_SelectLambda(t *testing.T) {
	// Test with single lambda
	t.Run("single lambda", func(t *testing.T) {
		lambdas := createConfigsLambdas([]string{"http://lambda1.example.com"}, []uint32{100})
		selected := selectLambda(lambdas)
		assert.NotNil(t, selected)
		assert.Equal(t, "http://lambda1.example.com", selected.URLString())
	})

	// Test with empty lambdas
	t.Run("empty lambdas", func(t *testing.T) {
		var lambdas []*configs.Lambda
		selected := selectLambda(lambdas)
		assert.Nil(t, selected)
	})

	// Test weighted selection distribution
	t.Run("weighted selection", func(t *testing.T) {
		lambdas := createConfigsLambdas(
			[]string{"http://lambda1.example.com", "http://lambda2.example.com"},
			[]uint32{90, 10},
		)

		counts := make(map[string]int)
		iterations := 1000

		for i := 0; i < iterations; i++ {
			selected := selectLambda(lambdas)
			counts[selected.URLString()]++
		}

		// lambda1 should be selected roughly 90% of the time
		lambda1Ratio := float64(counts["http://lambda1.example.com"]) / float64(iterations)
		assert.InDelta(t, 0.9, lambda1Ratio, 0.1, "lambda1 should be selected ~90%% of the time")
	})
}

// Helper functions for testing

// mustNewStruct creates a new structpb.Struct, panicking on error (for test convenience)
func mustNewStruct(m map[string]interface{}) *structpb.Struct {
	s, err := structpb.NewStruct(m)
	if err != nil {
		panic(err)
	}
	return s
}

func createConfigsLambdas(urls []string, weights []uint32) []*configs.Lambda {
	lambdas := make([]*configs.Lambda, 0, len(urls))
	for i, urlStr := range urls {
		weight := uint32(100)
		if i < len(weights) {
			weight = weights[i]
		}
		// Create Lambda using exported fields
		parsedURL, _ := url.Parse(urlStr)
		lambdas = append(lambdas, &configs.Lambda{
			URL:    parsedURL,
			Weight: weight,
		})
	}
	return lambdas
}

// Helper to check if proto configs work
func TestProcessEvent_MultipleLambdas(t *testing.T) {
	ctx := context.Background()

	var mu sync.Mutex
	server1CallCount := 0
	server2CallCount := 0

	server1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		server1CallCount++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"server": 1}`))
	}))
	defer server1.Close()

	server2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		server2CallCount++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"server": 2}`))
	}))
	defer server2.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas: []*model_pb.Lambda{
											{Url: server1.URL, Weight: 50},
											{Url: server2.URL, Weight: 50},
										},
										MaxRetries: 0,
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
	mockIdGen := &mockIdGenerator{}

	// Use a counting state engine to track completion of all requests
	var wg sync.WaitGroup
	countingStateEng := &countingMockStateEngine{wg: &wg}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, countingStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	// Make multiple requests to test distribution
	numRequests := 20
	wg.Add(numRequests)

	successCount := 0
	for i := 0; i < numRequests; i++ {
		req := &services_pb.ProcessEventRequest{
			Event:      &model_pb.Event{EventId: fmt.Sprintf("e%d", i), Event: mustNewStruct(map[string]interface{}{})},
			EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
		}

		resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
		if err == nil && resp != nil {
			successCount++
		}
	}

	// All ProcessEvent calls should return success immediately
	assert.Equal(t, numRequests, successCount)

	// Wait for all async processing to complete
	wg.Wait()

	// Both servers should have been called at least once with 50/50 weight
	mu.Lock()
	totalCalls := server1CallCount + server2CallCount
	mu.Unlock()
	assert.Equal(t, numRequests, totalCalls)
}

// Tests for sub-workflow support

func TestProcessEvent_SubWorkflowWithCfgId(t *testing.T) {
	ctx := context.Background()

	// Lambda returns a response with wolveflow.workflow_cfg_id to trigger a sub-workflow
	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{
			"result": "success",
			"wolveflow": {
				"workflow_cfg_id": "sub-workflow-config-123"
			}
		}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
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
	mockStateEng := &mockStateEngine{done: make(chan struct{})}
	mockIdGen := &mockIdGenerator{nextId: "output-event-456"}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1, WorkflowCfgId: "cfg1"},
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Wait for async processing to complete
	completed := mockStateEng.waitForCompletion(5 * time.Second)
	require.True(t, completed, "async processing should complete within timeout")

	// Verify event was stored with workflow_cfg_id
	storedEvent := mockEvtStore.events["output-event-456"]
	require.NotNil(t, storedEvent)
	assert.Equal(t, "sub-workflow-config-123", storedEvent.GetWorkflowCfgId())

	// Verify event state has workflow_cfg_id for sub-workflow
	storedState := mockEvtStore.eventStates["output-event-456"]
	require.NotNil(t, storedState)
	assert.Equal(t, "sub-workflow-config-123", storedState.GetWorkflowCfgId())
}

func TestProcessEvent_SubWorkflowWithInlineConfig(t *testing.T) {
	ctx := context.Background()

	// Lambda returns a response with wolveflow.workflow_cfg (inline sub-workflow config)
	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{
			"result": "success",
			"wolveflow": {
				"workflow_cfg": {
					"name": "inline-sub-workflow",
					"steps": [
						{
							"id": 1,
							"name": "sub_step_1",
							"inputs": [0],
							"processor": {
								"http": {"lambdas": [{"url": "http://example.com/sub-lambda"}]}
							}
						}
					]
				}
			}
		}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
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
	mockStateEng := &mockStateEngine{done: make(chan struct{})}
	// ID generator will be called twice: once for output event ID, once for workflow config ID
	mockIdGen := &mockIdGenerator{nextId: "output-event-789"}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1, WorkflowCfgId: "cfg1"},
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Wait for async processing to complete
	completed := mockStateEng.waitForCompletion(5 * time.Second)
	require.True(t, completed, "async processing should complete within timeout")

	// Verify event was stored with workflow_cfg (inline config)
	storedEvent := mockEvtStore.events["output-event-789"]
	require.NotNil(t, storedEvent)
	assert.NotNil(t, storedEvent.GetWorkflowCfg(), "Event should have inline workflow_cfg")
	assert.Equal(t, "inline-sub-workflow", storedEvent.GetWorkflowCfg().GetName())

	// Verify workflow config was stored
	assert.NotEmpty(t, mockCfgStore.workflowConfigs)
	// The auto-generated ID should be used
	storedCfg := mockCfgStore.workflowConfigs[storedEvent.GetWorkflowCfg().GetId()]
	require.NotNil(t, storedCfg, "Workflow config should be stored")
	assert.Equal(t, "inline-sub-workflow", storedCfg.GetName())
	// Verify workflow config type is DYNAMIC (returned by lambda) with event_id
	require.NotNil(t, storedCfg.GetDynamic(), "workflow config type should be DYNAMIC when returned by lambda")
	assert.Equal(t, "e1", storedCfg.GetDynamic().GetEventId(), "dynamic config should have event_id set")

	// Verify event state has workflow_cfg_id
	storedState := mockEvtStore.eventStates["output-event-789"]
	require.NotNil(t, storedState)
	assert.Equal(t, storedEvent.GetWorkflowCfg().GetId(), storedState.GetWorkflowCfgId())
}

func TestProcessEvent_NoSubWorkflow(t *testing.T) {
	ctx := context.Background()

	// Lambda returns a normal response without wolveflow key
	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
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
	mockStateEng := &mockStateEngine{done: make(chan struct{})}
	mockIdGen := &mockIdGenerator{nextId: "output-event-normal"}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1, WorkflowCfgId: "cfg1"},
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Wait for async processing to complete
	completed := mockStateEng.waitForCompletion(5 * time.Second)
	require.True(t, completed, "async processing should complete within timeout")

	// Verify event carries the parent workflow_cfg_id (used by the
	// persistence-service event router to land it on the durable
	// backend for durable workflows). The workflow_cfg inline variant
	// is reserved for trigger entry points.
	storedEvent := mockEvtStore.events["output-event-normal"]
	require.NotNil(t, storedEvent)
	assert.Equal(t, "cfg1", storedEvent.GetWorkflowCfgId(),
		"Event should carry workflow_cfg_id for durability routing")
	assert.Nil(t, storedEvent.GetWorkflowCfg(), "Event should not have inline workflow_cfg")

	// Verify event state does NOT have workflow_cfg_id set when no sub-workflow is triggered.
	// The workflow_cfg_id field is only set when a lambda explicitly returns a sub-workflow to trigger.
	storedState := mockEvtStore.eventStates["output-event-normal"]
	require.NotNil(t, storedState)
	assert.Empty(t, storedState.GetWorkflowCfgId(), "EventState should not have workflow_cfg_id when no sub-workflow is triggered")
}

func TestProcessEvent_PopulatesInputEventPayloads(t *testing.T) {
	ctx := context.Background()

	// Track what payload the lambda receives
	var receivedPayload map[string]interface{}
	var mu sync.Mutex

	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read and parse the incoming payload
		body := make([]byte, r.ContentLength)
		r.Body.Read(body)

		mu.Lock()
		json.Unmarshal(body, &receivedPayload)
		mu.Unlock()

		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
									},
								},
							},
						},
					},
				},
			},
		},
	}

	// Pre-populate the event store with input events
	mockEvtStore := &mockEventStore{
		events: map[string]*model_pb.Event{
			"input-event-1": {
				EventId: "input-event-1",
				Event:   mustNewStruct(map[string]interface{}{"order_id": "12345", "amount": 100.50}),
			},
			"input-event-2": {
				EventId: "input-event-2",
				Event:   mustNewStruct(map[string]interface{}{"validation_status": "passed", "checks": []interface{}{"fraud", "inventory"}}),
			},
		},
	}
	mockStateEng := &mockStateEngine{done: make(chan struct{})}
	mockIdGen := &mockIdGenerator{nextId: "output-event-populated"}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	// Create an event with flat WolveflowRequest structure containing inputs map with event IDs
	inputEventPayload := mustNewStruct(map[string]interface{}{
		"workflowId": "w1",
		"stepId":     float64(1),
		"inputs": map[string]interface{}{
			"validate_order":  "input-event-1",
			"run_validations": "input-event-2",
		},
	})

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "trigger-event", Event: inputEventPayload},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1, WorkflowCfgId: "cfg1"},
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Wait for async processing to complete
	completed := mockStateEng.waitForCompletion(5 * time.Second)
	require.True(t, completed, "async processing should complete within timeout")

	// Verify the lambda received populated input payloads, not just event IDs
	mu.Lock()
	payload := receivedPayload
	mu.Unlock()

	require.NotNil(t, payload, "Lambda should have received a payload")

	// Check that inputs contains actual event payloads, not just IDs (flat WolveflowRequest structure)
	inputs, ok := payload["inputs"].(map[string]interface{})
	require.True(t, ok, "inputs should be a map at top level")

	// Verify validate_order contains the actual event payload
	validateOrder, ok := inputs["validate_order"].(map[string]interface{})
	require.True(t, ok, "validate_order should be populated with event payload")
	assert.Equal(t, "12345", validateOrder["order_id"])
	assert.Equal(t, 100.50, validateOrder["amount"])

	// Verify run_validations contains the actual event payload
	runValidations, ok := inputs["run_validations"].(map[string]interface{})
	require.True(t, ok, "run_validations should be populated with event payload")
	assert.Equal(t, "passed", runValidations["validation_status"])
}

func TestProcessEvent_PopulateInputEvents_MissingInputEvent(t *testing.T) {
	ctx := context.Background()

	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
									},
								},
							},
						},
					},
				},
			},
		},
	}

	// Empty event store - the input event won't be found
	mockEvtStore := &mockEventStore{}
	mockStateEng := &mockStateEngine{done: make(chan struct{})}
	mockIdGen := &mockIdGenerator{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	// Create an event with flat WolveflowRequest structure containing an event ID that doesn't exist
	inputEventPayload := mustNewStruct(map[string]interface{}{
		"workflowId": "w1",
		"stepId":     float64(1),
		"inputs": map[string]interface{}{
			"missing_step": "nonexistent-event-id",
		},
	})

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "trigger-event", Event: inputEventPayload},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1, WorkflowCfgId: "cfg1"},
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// A missing input event is a permanent failure and must be reported to
	// the state engine so the step's failure policy applies.
	completed := mockStateEng.waitForCompletion(500 * time.Millisecond)
	assert.True(t, completed, "state engine should receive a failure report when an input event is missing")
	mockStateEng.mu.Lock()
	require.NotNil(t, mockStateEng.lastRequest)
	assert.NotEmpty(t, mockStateEng.lastRequest.GetEventState().GetError())
	mockStateEng.mu.Unlock()
}

// Tests for CancelProcessing

func TestCancelProcessing_ValidationError(t *testing.T) {
	ctx := context.Background()

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{})
	require.NoError(t, err)
	defer service.Close()

	// Empty event_id should return error
	resp, err := service.eventProcessorServer.CancelProcessing(ctx, &services_pb.CancelProcessingRequest{
		EventId: "",
	})

	assert.Nil(t, resp)
	assert.Error(t, err)
	st, _ := status.FromError(err)
	assert.Equal(t, codes.InvalidArgument, st.Code())
	assert.Contains(t, st.Message(), "event_id is required")
}

func TestCancelProcessing_EventNotBeingProcessed(t *testing.T) {
	ctx := context.Background()

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{})
	require.NoError(t, err)
	defer service.Close()

	// Try to cancel an event that's not being processed - should return NotFound error
	resp, err := service.eventProcessorServer.CancelProcessing(ctx, &services_pb.CancelProcessingRequest{
		EventId: "nonexistent-event",
	})

	assert.Nil(t, resp)
	assert.Error(t, err)
	st, _ := status.FromError(err)
	assert.Equal(t, codes.NotFound, st.Code())
	assert.Contains(t, st.Message(), "not currently being processed")
}

func TestCancelProcessing_CancelsActiveEvent(t *testing.T) {
	ctx := context.Background()

	// Track when lambda is called
	lambdaCalled := make(chan struct{})
	var lambdaCalledOnce sync.Once

	// Create a lambda server with a very long timeout that respects context
	// Use CloseNotifier pattern with hijacking isn't needed - just check if processing stops
	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lambdaCalledOnce.Do(func() { close(lambdaCalled) })
		// Use Flush to enable streaming, then wait
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// This will block - when the client cancels, the connection will close
		<-r.Context().Done()
	}))
	defer lambdaServer.CloseClientConnections()
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
									},
								},
							},
						},
					},
				},
			},
		},
	}

	mockStateEng := &mockStateEngine{done: make(chan struct{})}
	mockIdGen := &mockIdGenerator{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	eventId := "event-to-cancel"
	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: eventId, Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	// Start processing the event
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Wait for lambda to be called
	select {
	case <-lambdaCalled:
		// Lambda started processing
	case <-time.After(5 * time.Second):
		t.Fatal("Lambda was not called within timeout")
	}

	// Give it a moment for the event to be registered as active
	time.Sleep(50 * time.Millisecond)

	// Verify event is in active processing
	service.eventProcessorServer.activeEventsMu.RLock()
	_, isActive := service.eventProcessorServer.activeEvents[eventId]
	service.eventProcessorServer.activeEventsMu.RUnlock()
	assert.True(t, isActive, "event should be in active processing")

	// Now cancel the event
	cancelResp, err := service.eventProcessorServer.CancelProcessing(ctx, &services_pb.CancelProcessingRequest{
		EventId: eventId,
	})

	require.NoError(t, err, "CancelProcessing should succeed for active event")
	require.NotNil(t, cancelResp)

	// Wait for the processing to clean up
	time.Sleep(500 * time.Millisecond)

	// State engine should NOT be called because processing was cancelled
	completed := mockStateEng.waitForCompletion(500 * time.Millisecond)
	assert.False(t, completed, "state engine should not be called when event is cancelled")

	// Verify the event is no longer in active processing (cleanup happened)
	service.eventProcessorServer.activeEventsMu.RLock()
	_, stillActive := service.eventProcessorServer.activeEvents[eventId]
	service.eventProcessorServer.activeEventsMu.RUnlock()
	assert.False(t, stillActive, "event should be removed from active processing after cancellation")
}

func TestCancelProcessing_EventAlreadyCompleted(t *testing.T) {
	ctx := context.Background()

	// Create a lambda that responds immediately
	lambdaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"result": "success"}`))
	}))
	defer lambdaServer.Close()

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
						Name: "step1",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas:    []*model_pb.Lambda{{Url: lambdaServer.URL}},
										MaxRetries: 0,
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
	mockStateEng := &mockStateEngine{done: make(chan struct{})}
	mockIdGen := &mockIdGenerator{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
		services_pb.RegisterEventServiceServer(s, mockEvtStore)
		services_pb.RegisterStateEngineServiceServer(s, mockStateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, mockIdGen)
	})

	service, err := NewEventProcessorService(ctx, EventProcessorServiceParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		StateEnginePicker:  StateEnginePickerFromClient(services_pb.NewStateEngineServiceClient(backend.conn)),
		IdGenerator:        services_pb.NewIdGeneratorServiceClient(backend.conn),
		HTTPClient:         http.DefaultClient,
	})
	require.NoError(t, err)
	defer service.Close()

	eventId := "event-completes-fast"
	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: eventId, Event: mustNewStruct(map[string]interface{}{"input": "data"})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	// Start processing the event
	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// Wait for processing to complete
	completed := mockStateEng.waitForCompletion(5 * time.Second)
	require.True(t, completed, "processing should complete")

	// Wait for the async goroutine to finish cleanup (remove from activeEvents)
	require.Eventually(t, func() bool {
		service.eventProcessorServer.activeEventsMu.RLock()
		_, active := service.eventProcessorServer.activeEvents[eventId]
		service.eventProcessorServer.activeEventsMu.RUnlock()
		return !active
	}, 2*time.Second, 10*time.Millisecond, "event should be removed from active processing")

	// Now try to cancel the already-completed event - should return NotFound error
	cancelResp, err := service.eventProcessorServer.CancelProcessing(ctx, &services_pb.CancelProcessingRequest{
		EventId: eventId,
	})

	assert.Nil(t, cancelResp)
	assert.Error(t, err)
	st, _ := status.FromError(err)
	assert.Equal(t, codes.NotFound, st.Code())
	assert.Contains(t, st.Message(), "not currently being processed")
}

// Tests for navigateDotPath

func TestNavigateDotPath_SingleSegment(t *testing.T) {
	s := mustNewStruct(map[string]interface{}{"channel": "C123"})
	val, err := navigateDotPath(structpb.NewStructValue(s), "channel")
	require.NoError(t, err)
	assert.Equal(t, "C123", val.GetStringValue())
}

func TestNavigateDotPath_MultiSegment(t *testing.T) {
	s := mustNewStruct(map[string]interface{}{
		"entrypoint": map[string]interface{}{
			"channel": "C123",
		},
	})
	val, err := navigateDotPath(structpb.NewStructValue(s), "entrypoint.channel")
	require.NoError(t, err)
	assert.Equal(t, "C123", val.GetStringValue())
}

func TestNavigateDotPath_DeepPath(t *testing.T) {
	s := mustNewStruct(map[string]interface{}{
		"a": map[string]interface{}{
			"b": map[string]interface{}{
				"c": map[string]interface{}{
					"d": "deep_value",
				},
			},
		},
	})
	val, err := navigateDotPath(structpb.NewStructValue(s), "a.b.c.d")
	require.NoError(t, err)
	assert.Equal(t, "deep_value", val.GetStringValue())
}

func TestNavigateDotPath_MissingField(t *testing.T) {
	s := mustNewStruct(map[string]interface{}{"channel": "C123"})
	_, err := navigateDotPath(structpb.NewStructValue(s), "nonexistent")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

func TestNavigateDotPath_NonStructIntermediate(t *testing.T) {
	s := mustNewStruct(map[string]interface{}{"channel": "C123"})
	_, err := navigateDotPath(structpb.NewStructValue(s), "channel.sub")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "non-struct")
}

func TestNavigateDotPath_TypePreservation(t *testing.T) {
	s := mustNewStruct(map[string]interface{}{
		"str":  "hello",
		"num":  42.5,
		"bool": true,
		"obj":  map[string]interface{}{"key": "val"},
		"arr":  []interface{}{"a", "b"},
	})
	root := structpb.NewStructValue(s)

	val, err := navigateDotPath(root, "str")
	require.NoError(t, err)
	assert.Equal(t, "hello", val.GetStringValue())

	val, err = navigateDotPath(root, "num")
	require.NoError(t, err)
	assert.Equal(t, 42.5, val.GetNumberValue())

	val, err = navigateDotPath(root, "bool")
	require.NoError(t, err)
	assert.Equal(t, true, val.GetBoolValue())

	val, err = navigateDotPath(root, "obj")
	require.NoError(t, err)
	assert.NotNil(t, val.GetStructValue())

	val, err = navigateDotPath(root, "arr")
	require.NoError(t, err)
	assert.NotNil(t, val.GetListValue())
}

// Tests for applyInput

func TestApplyInput_NoMappings(t *testing.T) {
	payload := mustNewStruct(map[string]interface{}{
		"workflowId": "wf-1",
		"inputs":     map[string]interface{}{},
	})
	step := newTestStep(t, &model_pb.Step{
		Id:   1,
		Name: "test_step",
	})
	err := applyInput(payload, step)
	assert.NoError(t, err)
}

func TestApplyInput_SingleMapping(t *testing.T) {
	payload := mustNewStruct(map[string]interface{}{
		"workflowId": "wf-1",
		"stepId":     float64(1),
		"inputs": map[string]interface{}{
			"entry": map[string]interface{}{
				"channel": "C123",
			},
		},
	})

	step := newTestStep(t, &model_pb.Step{
		Id:     1,
		Name:   "test_step",
		Inputs: []uint32{0},
		InputMappings: map[string]string{
			"channel": "entry.channel",
		},
	})

	err := applyInput(payload, step)
	assert.NoError(t, err)
	inputStruct := payload.GetFields()["input"].GetStructValue()
	require.NotNil(t, inputStruct)
	assert.Equal(t, "C123", inputStruct.GetFields()["channel"].GetStringValue())
	// Original inputs should still be present
	assert.NotNil(t, payload.GetFields()["inputs"])
}

func TestApplyInput_MultipleMappingsFromDifferentSteps(t *testing.T) {
	payload := mustNewStruct(map[string]interface{}{
		"workflowId": "wf-1",
		"stepId":     float64(2),
		"inputs": map[string]interface{}{
			"entry": map[string]interface{}{
				"channel": "C123",
				"text":    "Hello",
			},
			"step1": map[string]interface{}{
				"result": "processed",
			},
		},
	})

	step := newTestStep(t, &model_pb.Step{
		Id:     2,
		Name:   "test_step",
		Inputs: []uint32{0, 1},
		InputMappings: map[string]string{
			"channel":     "entry.channel",
			"text":        "entry.text",
			"prev_result": "step1.result",
		},
	})

	err := applyInput(payload, step)
	assert.NoError(t, err)
	inputStruct := payload.GetFields()["input"].GetStructValue()
	require.NotNil(t, inputStruct)
	assert.Equal(t, "C123", inputStruct.GetFields()["channel"].GetStringValue())
	assert.Equal(t, "Hello", inputStruct.GetFields()["text"].GetStringValue())
	assert.Equal(t, "processed", inputStruct.GetFields()["prev_result"].GetStringValue())
}

func TestApplyInput_MissingSourceStep(t *testing.T) {
	payload := mustNewStruct(map[string]interface{}{
		"workflowId": "wf-1",
		"inputs": map[string]interface{}{
			"entry": map[string]interface{}{
				"data": "value",
			},
		},
	})

	step := newTestStep(t, &model_pb.Step{
		Id:     1,
		Name:   "test_step",
		Inputs: []uint32{0},
		InputMappings: map[string]string{
			"field": "nonexistent.field",
		},
	})

	err := applyInput(payload, step)
	assert.NoError(t, err) // Graceful skip, no error
	assert.Nil(t, payload.GetFields()["input"])
}

func TestApplyInput_MissingSourcePath(t *testing.T) {
	payload := mustNewStruct(map[string]interface{}{
		"workflowId": "wf-1",
		"inputs": map[string]interface{}{
			"entry": map[string]interface{}{
				"data": "value",
			},
		},
	})

	step := newTestStep(t, &model_pb.Step{
		Id:     1,
		Name:   "test_step",
		Inputs: []uint32{0},
		InputMappings: map[string]string{
			"field": "entry.nonexistent.deep.path",
		},
	})

	err := applyInput(payload, step)
	assert.NoError(t, err) // Graceful skip, no error
	assert.Nil(t, payload.GetFields()["input"])
}

// newTestStep creates a configs.Step for testing without requiring a full processor.
func newTestStep(t *testing.T, proto *model_pb.Step) *configs.Step {
	t.Helper()
	// We need a Step that has Input but doesn't require processor validation.
	// Use a minimal processor if inputs are set, or use a step with sub_workflow.
	if proto.GetProcessorRef() == nil && proto.GetWorkflowCfgId() == "" && proto.GetWorkflowCfg() == nil {
		// Add a dummy processor to pass validation
		proto.ProcessorRef = &model_pb.Step_Processor{
			Processor: &model_pb.Processor{
				Type: &model_pb.Processor_Http{
					Http: &model_pb.HttpProcessor{
						Lambdas: []*model_pb.Lambda{{Url: "http://localhost:8080"}},
					},
				},
			},
		}
	}
	s, err := configs.NewStep(proto)
	require.NoError(t, err)
	return s
}
