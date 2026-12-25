// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package workflow_api

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/model_memory"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// testBackend holds a gRPC server with in-memory stores and a client connection to it.
type testBackend struct {
	conn *grpc.ClientConn
	// Direct server reference for test setup (e.g., pre-storing configs)
	configurationStore services_pb.ConfigurationServiceServer
}

func newTestBackend(t *testing.T) *testBackend {
	t.Helper()

	idGen := model_memory.NewIdGeneratorStore()
	wfState := model_memory.NewWorkflowStateStore()
	eventStore := model_memory.NewEventStore()
	cfgStore := model_memory.NewConfigurationStore()

	grpcServer := grpc.NewServer()
	services_pb.RegisterIdGeneratorServiceServer(grpcServer, idGen)
	services_pb.RegisterWorkflowStateServiceServer(grpcServer, wfState)
	services_pb.RegisterEventServiceServer(grpcServer, eventStore)
	services_pb.RegisterConfigurationServiceServer(grpcServer, cfgStore)

	lis, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)
	go grpcServer.Serve(lis)

	conn, err := grpc.NewClient(lis.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(auth.ForwardTenantInterceptor()),
	)
	require.NoError(t, err)

	t.Cleanup(func() {
		conn.Close()
		grpcServer.Stop()
	})
	return &testBackend{conn: conn, configurationStore: cfgStore}
}

// newTestServer creates a Server backed by gRPC clients to in-memory stores.
func newTestServer(t *testing.T) (*Server, *testBackend) {
	t.Helper()
	backend := newTestBackend(t)
	server := NewServer(Params{
		IdGeneratorStore:   services_pb.NewIdGeneratorServiceClient(backend.conn),
		WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
		EventStore:         services_pb.NewEventServiceClient(backend.conn),
		ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
	})
	return server, backend
}

func TestServer_Trigger_WithWorkflowCfgId(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Create server with stores
	server, backend := newTestServer(t)

	// Pre-store a workflow configuration (use direct server reference)
	testWorkflowCfg := &model_pb.Workflow{
		Id:   "test-workflow-config-123",
		Name: "test-workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "step1",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: "http://localhost:8080/lambda1"},
								},
							},
						},
					},
				},
			},
		},
	}
	_, err := backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: testWorkflowCfg,
	})
	require.NoError(t, err)

	// Create request with workflow config ID
	entrypoint, _ := structpb.NewStruct(map[string]interface{}{"input": "test_data"})
	req := &services_pb.TriggerWorkflowRequest{
		Entrypoint: entrypoint,
		Workflow: &services_pb.TriggerWorkflowRequest_WorkflowCfgId{
			WorkflowCfgId: "test-workflow-config-123",
		},
	}

	// Call Trigger
	resp, err := server.Trigger(ctx, req)

	// Verify response
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.NotEmpty(t, resp.WorkflowId, "workflow ID should be generated")
}

func TestServer_Trigger_WithWorkflowCfg(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Create server with stores
	server, _ := newTestServer(t)

	// Create request with inline workflow configuration
	entrypoint, _ := structpb.NewStruct(map[string]interface{}{"input": "test_data"})
	req := &services_pb.TriggerWorkflowRequest{
		Entrypoint: entrypoint,
		Workflow: &services_pb.TriggerWorkflowRequest_WorkflowCfg{
			WorkflowCfg: &model_pb.Workflow{
				Id:   "inline-workflow-123",
				Name: "test-inline-workflow",
				Steps: []*model_pb.Step{
					{
						Id:     1,
						Name:   "step1",
						Inputs: []uint32{0},
						ProcessorRef: &model_pb.Step_Processor{
							Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{
									Http: &model_pb.HttpProcessor{
										Lambdas: []*model_pb.Lambda{
											{Url: "http://localhost:8080/lambda1"},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	// Call Trigger
	resp, err := server.Trigger(ctx, req)

	// Verify response
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.NotEmpty(t, resp.WorkflowId, "workflow ID should be generated")

	// Verify the stored workflow config has type STATIC
	cfgResp, err := server.configurationStore.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{
		WorkflowCfgId: "inline-workflow-123",
	})
	require.NoError(t, err)
	assert.NotNil(t, cfgResp.GetWorkflowCfg().GetStatic(), "workflow config type should be STATIC when stored via frontend")
}

func TestServer_Trigger_EmptyRequest(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Create server with stores
	server, _ := newTestServer(t)

	// Create empty request
	req := &services_pb.TriggerWorkflowRequest{}

	// Call Trigger - should fail because workflow config is required
	resp, err := server.Trigger(ctx, req)

	assert.Error(t, err, "should fail without workflow config")
	assert.Nil(t, resp)
}

func TestServer_Trigger_MultipleRequests(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Create server with stores
	server, backend := newTestServer(t)

	// Pre-store a workflow configuration
	testWorkflowCfg := &model_pb.Workflow{
		Id:   "test-workflow",
		Name: "test-workflow-multi",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "step1",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: "http://localhost:8080/lambda1"},
								},
							},
						},
					},
				},
			},
		},
	}
	_, err := backend.configurationStore.SetWorkflowConfiguration(ctx, &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: testWorkflowCfg,
	})
	require.NoError(t, err)

	// Make multiple requests and verify unique IDs
	workflowIDs := make(map[string]bool)
	numRequests := 10

	for i := 0; i < numRequests; i++ {
		entrypoint, _ := structpb.NewStruct(map[string]interface{}{"iteration": i})
		req := &services_pb.TriggerWorkflowRequest{
			Entrypoint: entrypoint,
			Workflow: &services_pb.TriggerWorkflowRequest_WorkflowCfgId{
				WorkflowCfgId: "test-workflow",
			},
		}

		resp, err := server.Trigger(ctx, req)
		require.NoError(t, err)
		require.NotNil(t, resp)

		// Verify this ID is unique
		assert.False(t, workflowIDs[resp.WorkflowId], "workflow ID should be unique")
		workflowIDs[resp.WorkflowId] = true
	}

	// Verify we got the expected number of unique IDs
	assert.Len(t, workflowIDs, numRequests, "should have generated unique IDs for all requests")
}

func TestServer_Trigger_InlineCfgWithFixedId_ReusesConfig(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	server, _ := newTestServer(t)

	inlineCfg := &model_pb.Workflow{
		Id:   "fixed-inline-id",
		Name: "reusable-workflow",
		Steps: []*model_pb.Step{
			{
				Id:     1,
				Name:   "step1",
				Inputs: []uint32{0},
				ProcessorRef: &model_pb.Step_Processor{
					Processor: &model_pb.Processor{
						Type: &model_pb.Processor_Http{
							Http: &model_pb.HttpProcessor{
								Lambdas: []*model_pb.Lambda{
									{Url: "http://localhost:8080/lambda1"},
								},
							},
						},
					},
				},
			},
		},
	}

	numRequests := 3
	workflowIDs := make(map[string]bool)

	for i := 0; i < numRequests; i++ {
		entrypoint, _ := structpb.NewStruct(map[string]interface{}{"iteration": i})
		req := &services_pb.TriggerWorkflowRequest{
			Entrypoint: entrypoint,
			Workflow: &services_pb.TriggerWorkflowRequest_WorkflowCfg{
				WorkflowCfg: inlineCfg,
			},
		}

		resp, err := server.Trigger(ctx, req)
		require.NoError(t, err, "trigger %d should succeed", i)
		require.NotNil(t, resp)

		assert.False(t, workflowIDs[resp.WorkflowId], "workflow ID should be unique")
		workflowIDs[resp.WorkflowId] = true
	}

	assert.Len(t, workflowIDs, numRequests, "each trigger should create a distinct workflow instance")

	// Verify the config was stored exactly once and is retrievable
	cfgResp, err := server.configurationStore.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{
		WorkflowCfgId: "fixed-inline-id",
	})
	require.NoError(t, err)
	assert.Equal(t, "reusable-workflow", cfgResp.GetWorkflowCfg().GetName())
}

func TestServer_StreamWorkflowState_gRPC(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	// Create server with stores
	server, _ := newTestServer(t)

	// Pre-populate a workflow state in the store
	workflowID := "stream-test-workflow"
	_, err := server.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: &model_pb.WorkflowState{
			WorkflowId: workflowID,
			Status:     model_pb.WorkflowState_IN_PROGRESS,
			Steps: map[uint32]*model_pb.StepState{
				0: {StepId: 0, Status: model_pb.StepState_COMPLETED, Mtime: 100},
			},
			Mtime: 100,
		},
	})
	require.NoError(t, err)

	// Set up a gRPC server with the frontend service registered
	grpcServer := grpc.NewServer()
	services_pb.RegisterFrontendServiceServer(grpcServer, server)

	lis, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)
	go grpcServer.Serve(lis)
	t.Cleanup(func() { grpcServer.Stop() })

	// Create a gRPC client to the frontend service
	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })

	client := services_pb.NewFrontendServiceClient(conn)

	// Call StreamWorkflowState (outgoing metadata for gRPC client call)
	outgoingCtx := metadata.AppendToOutgoingContext(ctx, auth.HeaderOrgID, "test-org", auth.HeaderUserID, "test-user")
	streamCtx, cancel := context.WithTimeout(outgoingCtx, 3*time.Second)
	defer cancel()

	stream, err := client.StreamWorkflowState(streamCtx, &services_pb.StreamWorkflowStateRequest{
		WorkflowId: workflowID,
	})
	require.NoError(t, err)

	// Should receive at least one state update
	resp, err := stream.Recv()
	require.NoError(t, err)
	require.NotNil(t, resp.GetWorkflowState())
	assert.Equal(t, workflowID, resp.GetWorkflowState().GetWorkflowId())
	assert.Equal(t, model_pb.WorkflowState_IN_PROGRESS, resp.GetWorkflowState().GetStatus())
	assert.Equal(t, int64(100), resp.GetWorkflowState().GetMtime())

	// Update the workflow state and verify we get a new update
	_, err = server.workflowStateStore.SetWorkflowState(ctx, &services_pb.SetWorkflowStateRequest{
		WorkflowState: &model_pb.WorkflowState{
			WorkflowId: workflowID,
			Status:     model_pb.WorkflowState_COMPLETED,
			Steps: map[uint32]*model_pb.StepState{
				0: {StepId: 0, Status: model_pb.StepState_COMPLETED, Mtime: 200},
			},
			Mtime: 200,
		},
	})
	require.NoError(t, err)

	resp, err = stream.Recv()
	require.NoError(t, err)
	assert.Equal(t, model_pb.WorkflowState_COMPLETED, resp.GetWorkflowState().GetStatus())
	assert.Equal(t, int64(200), resp.GetWorkflowState().GetMtime())
}

func TestServer_StreamWorkflowState_EmptyWorkflowId(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	server, _ := newTestServer(t)

	// Set up gRPC server
	grpcServer := grpc.NewServer()
	services_pb.RegisterFrontendServiceServer(grpcServer, server)

	lis, err := net.Listen("tcp", "localhost:0")
	require.NoError(t, err)
	go grpcServer.Serve(lis)
	t.Cleanup(func() { grpcServer.Stop() })

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })

	client := services_pb.NewFrontendServiceClient(conn)

	outgoingCtx := metadata.AppendToOutgoingContext(ctx, auth.HeaderOrgID, "test-org", auth.HeaderUserID, "test-user")
	stream, err := client.StreamWorkflowState(outgoingCtx, &services_pb.StreamWorkflowStateRequest{
		WorkflowId: "",
	})
	require.NoError(t, err)

	// Should receive an error on first Recv
	_, err = stream.Recv()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "workflow_id is required")
}

func TestServer_Trigger_InlineCfgWithoutId_GeneratesUniqueIds(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")

	server, _ := newTestServer(t)

	numRequests := 3
	workflowIDs := make(map[string]bool)

	for i := 0; i < numRequests; i++ {
		entrypoint, _ := structpb.NewStruct(map[string]interface{}{"iteration": i})
		req := &services_pb.TriggerWorkflowRequest{
			Entrypoint: entrypoint,
			Workflow: &services_pb.TriggerWorkflowRequest_WorkflowCfg{
				WorkflowCfg: &model_pb.Workflow{
					// No ID - should be auto-generated each time
					Name: "auto-id-workflow",
					Steps: []*model_pb.Step{
						{
							Id:     1,
							Name:   "step1",
							Inputs: []uint32{0},
							ProcessorRef: &model_pb.Step_Processor{
								Processor: &model_pb.Processor{
									Type: &model_pb.Processor_Http{
										Http: &model_pb.HttpProcessor{
											Lambdas: []*model_pb.Lambda{
												{Url: "http://localhost:8080/lambda1"},
											},
										},
									},
								},
							},
						},
					},
				},
			},
		}

		resp, err := server.Trigger(ctx, req)
		require.NoError(t, err, "trigger %d should succeed", i)
		require.NotNil(t, resp)

		assert.False(t, workflowIDs[resp.WorkflowId], "workflow ID should be unique")
		workflowIDs[resp.WorkflowId] = true
	}

	assert.Len(t, workflowIDs, numRequests, "each trigger should create a distinct workflow instance")
}

func TestServer_CancelWorkflow_RequiresAdminRole(t *testing.T) {
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)

	server, _ := newTestServer(t)

	resp, err := server.CancelWorkflow(ctx, &services_pb.CancelWorkflowRequest{
		WorkflowId: "workflow-1",
	})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "requires admin role")
}

func TestServer_RetryWorkflow_RequiresAdminRole(t *testing.T) {
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)

	server, _ := newTestServer(t)

	resp, err := server.RetryWorkflow(ctx, &services_pb.RetryWorkflowRequest{
		WorkflowId: "workflow-1",
	})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "requires admin role")
}

func TestServer_PauseWorkflow_RequiresAdminRole(t *testing.T) {
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)

	server, _ := newTestServer(t)

	resp, err := server.PauseWorkflow(ctx, &services_pb.PauseWorkflowRequest{
		WorkflowId: "workflow-1",
	})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "requires admin role")
}

func TestServer_ResumeWorkflow_RequiresAdminRole(t *testing.T) {
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)

	server, _ := newTestServer(t)

	resp, err := server.ResumeWorkflow(ctx, &services_pb.ResumeWorkflowRequest{
		WorkflowId: "workflow-1",
	})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "requires admin role")
}

func TestServer_PauseWorkflow_RequiresWorkflowId(t *testing.T) {
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleAdmin)

	server, _ := newTestServer(t)

	resp, err := server.PauseWorkflow(ctx, &services_pb.PauseWorkflowRequest{})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
}

// PauseWorkflowRequest is shared with StateEngineService, so it carries
// cancel_processing. On this surface that would silently turn a pause into a
// cancel, so it is rejected rather than ignored.
func TestServer_PauseWorkflow_RejectsCancelProcessing(t *testing.T) {
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleAdmin)

	server, _ := newTestServer(t)

	resp, err := server.PauseWorkflow(ctx, &services_pb.PauseWorkflowRequest{
		WorkflowId:       "workflow-1",
		CancelProcessing: true,
	})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	assert.Contains(t, err.Error(), "CancelWorkflow")
}

func TestServer_Trigger_RejectDurable(t *testing.T) {
	tests := []struct {
		name          string
		rejectDurable bool
		durable       bool
		wantCode      codes.Code
	}{
		{name: "durable rejected", rejectDurable: true, durable: true, wantCode: codes.FailedPrecondition},
		{name: "ephemeral allowed", rejectDurable: true, durable: false, wantCode: codes.OK},
		{name: "durable allowed when not rejecting", rejectDurable: false, durable: true, wantCode: codes.OK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := auth.TestContext("test-org", "test-user")
			backend := newTestBackend(t)
			server := NewServer(Params{
				IdGeneratorStore:   services_pb.NewIdGeneratorServiceClient(backend.conn),
				WorkflowStateStore: services_pb.NewWorkflowStateServiceClient(backend.conn),
				EventStore:         services_pb.NewEventServiceClient(backend.conn),
				ConfigurationStore: services_pb.NewConfigurationServiceClient(backend.conn),
				RejectDurable:      tt.rejectDurable,
			})

			entrypoint, _ := structpb.NewStruct(map[string]interface{}{"input": "x"})
			_, err := server.Trigger(ctx, &services_pb.TriggerWorkflowRequest{
				Entrypoint: entrypoint,
				Workflow: &services_pb.TriggerWorkflowRequest_WorkflowCfg{
					WorkflowCfg: &model_pb.Workflow{
						Name:      "wf",
						IsDurable: tt.durable,
						Steps: []*model_pb.Step{{
							Id:     1,
							Name:   "step1",
							Inputs: []uint32{0},
							ProcessorRef: &model_pb.Step_Processor{Processor: &model_pb.Processor{
								Type: &model_pb.Processor_Http{Http: &model_pb.HttpProcessor{
									Lambdas: []*model_pb.Lambda{{Url: "http://localhost:8080/lambda1"}},
								}},
							}},
						}},
					},
				},
			})
			assert.Equal(t, tt.wantCode, status.Code(err), "err: %v", err)
			if tt.wantCode == codes.FailedPrecondition {
				assert.Contains(t, err.Error(), "is_durable=false")
			}
		})
	}
}
