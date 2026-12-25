// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package processor_router

import (
	"context"
	"net"
	"sync"
	"testing"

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

type mockEventProcessor struct {
	services_pb.UnimplementedEventProcessorServer
	mu             sync.Mutex
	processedReqs  []*services_pb.ProcessEventRequest
	cancelledIds   []string
	processErr     error
	cancelErr      error
	cancelNotFound bool
}

func (m *mockEventProcessor) ProcessEvent(ctx context.Context, req *services_pb.ProcessEventRequest) (*services_pb.ProcessEventResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.processErr != nil {
		return nil, m.processErr
	}
	m.processedReqs = append(m.processedReqs, req)
	return &services_pb.ProcessEventResponse{}, nil
}

func (m *mockEventProcessor) CancelProcessing(ctx context.Context, req *services_pb.CancelProcessingRequest) (*services_pb.CancelProcessingResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancelNotFound {
		return nil, status.Errorf(codes.NotFound, "event not found")
	}
	if m.cancelErr != nil {
		return nil, m.cancelErr
	}
	m.cancelledIds = append(m.cancelledIds, req.GetEventId())
	return &services_pb.CancelProcessingResponse{}, nil
}

func mustNewStruct(m map[string]interface{}) *structpb.Struct {
	s, _ := structpb.NewStruct(m)
	return s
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

func TestProcessorRouter_RoutesToHTTPProcessor(t *testing.T) {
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

	httpProcessor := &mockEventProcessor{}
	delayedProcessor := &mockEventProcessor{}

	router, err := NewProcessorRouter(ProcessorRouterParams{
		HTTPProcessor:      httpProcessor,
		DelayedProcessor:   delayedProcessor,
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	})
	require.NoError(t, err)

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	_, err = router.ProcessEvent(ctx, req)
	require.NoError(t, err)

	// Verify HTTP processor was called
	httpProcessor.mu.Lock()
	assert.Len(t, httpProcessor.processedReqs, 1)
	httpProcessor.mu.Unlock()

	// Verify delayed processor was NOT called
	delayedProcessor.mu.Lock()
	assert.Len(t, delayedProcessor.processedReqs, 0)
	delayedProcessor.mu.Unlock()
}

func TestProcessorRouter_RoutesToDelayedProcessor(t *testing.T) {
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
						Name: "delayed_step",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Delayed{
									Delayed: &model_pb.DelayedProcessor{
										DurationMs: 1000,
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

	httpProcessor := &mockEventProcessor{}
	delayedProcessor := &mockEventProcessor{}

	router, err := NewProcessorRouter(ProcessorRouterParams{
		HTTPProcessor:      httpProcessor,
		DelayedProcessor:   delayedProcessor,
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	})
	require.NoError(t, err)

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	_, err = router.ProcessEvent(ctx, req)
	require.NoError(t, err)

	// Verify delayed processor was called
	delayedProcessor.mu.Lock()
	assert.Len(t, delayedProcessor.processedReqs, 1)
	delayedProcessor.mu.Unlock()

	// Verify HTTP processor was NOT called
	httpProcessor.mu.Lock()
	assert.Len(t, httpProcessor.processedReqs, 0)
	httpProcessor.mu.Unlock()
}

func TestProcessorRouter_CancelProcessing_TriesAllProcessors(t *testing.T) {
	ctx := context.Background()

	mockWsStore := &mockWorkflowStateStore{
		workflowStates: map[string]*model_pb.WorkflowState{},
	}
	mockCfgStore := &mockConfigurationStore{
		workflowConfigs: map[string]*model_pb.Workflow{},
	}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
	})

	// HTTP processor returns NotFound, delayed processor succeeds
	httpProcessor := &mockEventProcessor{cancelNotFound: true}
	delayedProcessor := &mockEventProcessor{}

	router, err := NewProcessorRouter(ProcessorRouterParams{
		HTTPProcessor:      httpProcessor,
		DelayedProcessor:   delayedProcessor,
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	})
	require.NoError(t, err)

	_, err = router.CancelProcessing(ctx, &services_pb.CancelProcessingRequest{EventId: "e1"})
	require.NoError(t, err)

	// Verify delayed processor handled the cancellation
	delayedProcessor.mu.Lock()
	assert.Contains(t, delayedProcessor.cancelledIds, "e1")
	delayedProcessor.mu.Unlock()
}

func TestProcessorRouter_CancelProcessing_ReturnsNotFoundIfNoProcessorHasEvent(t *testing.T) {
	ctx := context.Background()

	mockWsStore := &mockWorkflowStateStore{
		workflowStates: map[string]*model_pb.WorkflowState{},
	}
	mockCfgStore := &mockConfigurationStore{
		workflowConfigs: map[string]*model_pb.Workflow{},
	}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
	})

	// Both processors return NotFound
	httpProcessor := &mockEventProcessor{cancelNotFound: true}
	delayedProcessor := &mockEventProcessor{cancelNotFound: true}

	router, err := NewProcessorRouter(ProcessorRouterParams{
		HTTPProcessor:      httpProcessor,
		DelayedProcessor:   delayedProcessor,
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	})
	require.NoError(t, err)

	_, err = router.CancelProcessing(ctx, &services_pb.CancelProcessingRequest{EventId: "e1"})
	require.Error(t, err)
	assert.Equal(t, codes.NotFound, status.Code(err))
}

func TestProcessorRouter_RequiresStores(t *testing.T) {
	mockCfgStore := &mockConfigurationStore{}
	mockWsStore := &mockWorkflowStateStore{}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, mockWsStore)
		services_pb.RegisterConfigurationServiceServer(s, mockCfgStore)
	})

	_, err := NewProcessorRouter(ProcessorRouterParams{
		WorkflowStateStore: nil,
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WorkflowStateStore")

	_, err = NewProcessorRouter(ProcessorRouterParams{
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: nil,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "ConfigurationStore")
}

func TestProcessorRouter_ReturnsUnimplementedForApprovalProcessor(t *testing.T) {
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
						Name: "approval_step",
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Approval{
									Approval: &model_pb.ApprovalProcessor{},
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

	router, err := NewProcessorRouter(ProcessorRouterParams{
		HTTPProcessor:      &mockEventProcessor{},
		DelayedProcessor:   &mockEventProcessor{},
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	})
	require.NoError(t, err)

	req := &services_pb.ProcessEventRequest{
		Event:      &model_pb.Event{EventId: "e1", Event: mustNewStruct(map[string]interface{}{})},
		EventState: &model_pb.EventState{WorkflowId: "w1", StepId: 1},
	}

	_, err = router.ProcessEvent(ctx, req)
	require.Error(t, err)
	assert.Equal(t, codes.Unimplemented, status.Code(err))
	assert.Contains(t, err.Error(), "Approval processor not yet implemented")
}
