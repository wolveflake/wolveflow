// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/server"
	configs_pb "github.com/wolveflake/wolveflow/proto/configs"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

// setupTestServer creates and starts a test server with ModelMemoryService
func setupTestServer(t *testing.T, ctx context.Context) (*server.Server, string) {
	params := server.Params{
		GrpcPort: 0, // Let OS assign port
		HttpPort: 0, // Let OS assign port
		Id:       "test-model-memory-server",
		Proto:    server.PROTO_GRPC,
	}

	srv, err := server.NewCompositeServer(ctx, params)
	require.NoError(t, err)
	require.NotNil(t, srv)

	// Create shared EventStore that implements both EventServiceServer and EventProcessorServer
	eventStore := NewEventStore()

	// Create and register model memory service
	serviceParams := ModelMemoryServiceParams{
		Server:                         srv,
		EventStore:                     eventStore,
		EventProcessorStore:            eventStore, // EventStore implements EventProcessorServer
		AllowUnverifiedIdentityHeaders: true,
	}
	_, err = NewModelMemoryService(ctx, serviceParams)
	require.NoError(t, err)

	// Start server in background
	go func() {
		_ = srv.Serve()
	}()

	// Give server time to start
	time.Sleep(100 * time.Millisecond)

	return srv, srv.Addr()
}

func TestNewModelMemoryService(t *testing.T) {
	ctx := context.Background()

	// Test without gRPC server
	t.Run("without gRPC server", func(t *testing.T) {
		params := ModelMemoryServiceParams{
			GRPCServer: nil,
		}

		service, err := NewModelMemoryService(ctx, params)
		require.NoError(t, err)
		require.NotNil(t, service)

		// Verify all stores are created
		assert.NotNil(t, service.GetIdGeneratorStore())
		assert.NotNil(t, service.GetEventStore())
		assert.NotNil(t, service.GetWorkflowStateStore())
		assert.NotNil(t, service.GetConfigurationStore())
	})

	// Test with composite server
	t.Run("with composite server", func(t *testing.T) {
		srv, addr := setupTestServer(t, ctx)
		defer srv.Stop()

		// Verify server is running by creating a client connection
		conn, err := server.NewConn(addr)
		require.NoError(t, err)
		defer conn.Close()

		// Verify we can create a client
		client := services_pb.NewIdGeneratorServiceClient(conn)
		require.NotNil(t, client)
	})
}

// grpcTestContext returns a context with tenant metadata for gRPC client calls.
func grpcTestContext() context.Context {
	ctx := context.Background()
	return metadata.AppendToOutgoingContext(
		ctx,
		auth.HeaderOrgID, "test-org",
		auth.HeaderUserID, "test-user",
		auth.HeaderOrgRole, auth.RoleAdmin,
	)
}

// httpTestRequest adds tenant headers to an HTTP request.
// Uses Grpc-Metadata- prefix so grpc-gateway forwards them as gRPC metadata.
func httpTestRequest(req *http.Request) *http.Request {
	req.Header.Set("wolveflow-x-org-id", "test-org")
	req.Header.Set("wolveflow-x-user-id", "test-user")
	req.Header.Set("wolveflow-x-org-role", "admin")
	req.Header.Set("wolveflow-x-org-role", auth.RoleAdmin)
	return req
}

func TestModelMemoryService_IdGenerator(t *testing.T) {
	ctx := context.Background()
	srv, addr := setupTestServer(t, ctx)
	defer srv.Stop()

	// Create client connection
	conn, err := server.NewConn(addr)
	require.NoError(t, err)
	defer conn.Close()

	// Create gRPC client
	client := services_pb.NewIdGeneratorServiceClient(conn)
	grpcCtx := grpcTestContext()

	// Test Next
	req := &services_pb.NextIdRequest{}
	resp, err := client.Next(grpcCtx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.NotEmpty(t, resp.Id)

	// Test that subsequent calls generate different IDs
	resp2, err := client.Next(grpcCtx, req)
	require.NoError(t, err)
	assert.NotEqual(t, resp.Id, resp2.Id)
}

func TestModelMemoryService_Event(t *testing.T) {
	ctx := context.Background()
	srv, addr := setupTestServer(t, ctx)
	defer srv.Stop()

	// Create client connection
	conn, err := server.NewConn(addr)
	require.NoError(t, err)
	defer conn.Close()

	// Create gRPC client
	client := services_pb.NewEventServiceClient(conn)
	grpcCtx := grpcTestContext()

	// Create test event and event state
	eventPayload, _ := structpb.NewStruct(map[string]interface{}{"data": "test payload"})
	event := &model_pb.Event{
		EventId: "test-event-1",
		Event:   eventPayload,
		Ctime:   1234567890,
	}

	eventState := &model_pb.EventState{
		EventId:    "test-event-1",
		WorkflowId: "test-workflow",
		StepId:     1,
		Mtime:      1234567890,
	}

	// Test ProcessEvent
	processorClient := services_pb.NewEventProcessorClient(conn)
	processReq := &services_pb.ProcessEventRequest{
		Event:      event,
		EventState: eventState,
	}
	processResp, err := processorClient.ProcessEvent(grpcCtx, processReq)
	require.NoError(t, err)
	require.NotNil(t, processResp)

	// Test GetEvent
	getEventReq := &services_pb.GetEventRequest{
		EventId: "test-event-1",
	}
	getEventResp, err := client.GetEvent(grpcCtx, getEventReq)
	require.NoError(t, err)
	require.NotNil(t, getEventResp)
	assert.Equal(t, event.EventId, getEventResp.Event.EventId)
	assert.NotNil(t, getEventResp.Event.Event)

	// Test GetEventState
	getStateReq := &services_pb.GetEventStateRequest{
		EventId: "test-event-1",
	}
	getStateResp, err := client.GetEventState(grpcCtx, getStateReq)
	require.NoError(t, err)
	require.NotNil(t, getStateResp)
	assert.Equal(t, eventState.EventId, getStateResp.EventState.EventId)
	assert.Equal(t, eventState.WorkflowId, getStateResp.EventState.WorkflowId)
}

func TestModelMemoryService_WorkflowState(t *testing.T) {
	ctx := context.Background()
	srv, addr := setupTestServer(t, ctx)
	defer srv.Stop()

	// Create client connection
	conn, err := server.NewConn(addr)
	require.NoError(t, err)
	defer conn.Close()

	// Create gRPC client
	client := services_pb.NewWorkflowStateServiceClient(conn)
	grpcCtx := grpcTestContext()

	// Create test workflow state
	workflowState := &model_pb.WorkflowState{
		WorkflowId:    "test-workflow-1",
		WorkflowCfgId: "test-config",
		Steps:         map[uint32]*model_pb.StepState{},
		Ctime:         1234567890,
		Mtime:         1234567890,
	}

	// Test SetWorkflowState
	setReq := &services_pb.SetWorkflowStateRequest{
		WorkflowState: workflowState,
		Intermediate:  false,
	}
	setResp, err := client.SetWorkflowState(grpcCtx, setReq)
	require.NoError(t, err)
	require.NotNil(t, setResp)

	// Test GetWorkflowState
	getReq := &services_pb.GetWorkflowStateRequest{
		WorkflowId: "test-workflow-1",
	}
	getResp, err := client.GetWorkflowState(grpcCtx, getReq)
	require.NoError(t, err)
	require.NotNil(t, getResp)
	assert.Equal(t, workflowState.WorkflowId, getResp.WorkflowState.WorkflowId)
	assert.Equal(t, workflowState.GetWorkflowCfgId(), getResp.WorkflowState.GetWorkflowCfgId())
}

func TestModelMemoryService_Configuration(t *testing.T) {
	ctx := context.Background()
	srv, addr := setupTestServer(t, ctx)
	defer srv.Stop()

	// Create client connection
	conn, err := server.NewConn(addr)
	require.NoError(t, err)
	defer conn.Close()

	// Create gRPC client
	client := services_pb.NewConfigurationServiceClient(conn)
	grpcCtx := grpcTestContext()

	// Create test workflow configuration
	workflowCfg := &model_pb.Workflow{
		Id:   "test-workflow-cfg",
		Name: "Test Workflow",
	}

	// Test SetWorkflowConfiguration
	setWorkflowReq := &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowCfg,
	}
	setWorkflowResp, err := client.SetWorkflowConfiguration(grpcCtx, setWorkflowReq)
	require.NoError(t, err)
	require.NotNil(t, setWorkflowResp)

	// Test GetWorkflowConfiguration
	getWorkflowReq := &services_pb.GetWorkflowConfigurationRequest{
		WorkflowCfgId: "test-workflow-cfg",
	}
	getWorkflowResp, err := client.GetWorkflowConfiguration(grpcCtx, getWorkflowReq)
	require.NoError(t, err)
	require.NotNil(t, getWorkflowResp)
	assert.Equal(t, workflowCfg.Id, getWorkflowResp.WorkflowCfg.Id)
	assert.Equal(t, workflowCfg.Name, getWorkflowResp.WorkflowCfg.Name)

	// Test SetConfig
	config := &configs_pb.Config{
		Workflows: []*model_pb.Workflow{workflowCfg},
		Processors: []*model_pb.Processor{
			{Id: "test-processor"},
		},
	}
	setConfigReq := &services_pb.SetConfigRequest{
		Config: config,
	}
	setConfigResp, err := client.SetConfig(grpcCtx, setConfigReq)
	require.NoError(t, err)
	require.NotNil(t, setConfigResp)

	// Test GetConfig
	getConfigReq := &services_pb.GetConfigRequest{}
	getConfigResp, err := client.GetConfig(grpcCtx, getConfigReq)
	require.NoError(t, err)
	require.NotNil(t, getConfigResp)
	assert.Len(t, getConfigResp.Config.Workflows, 1)
	assert.Equal(t, workflowCfg.Id, getConfigResp.Config.Workflows[0].Id)
	assert.Len(t, getConfigResp.Config.Processors, 1)
	assert.Equal(t, "test-processor", getConfigResp.Config.Processors[0].Id)
}

func TestModelMemoryService_HTTP_IdGenerator(t *testing.T) {
	ctx := context.Background()
	srv, _ := setupTestServer(t, ctx)
	defer srv.Stop()

	client := &http.Client{}
	url := fmt.Sprintf("http://%s%s", srv.HttpAddrPort(), routeIdsNext)

	req, err := http.NewRequest(http.MethodGet, url, nil)
	require.NoError(t, err)
	httpTestRequest(req)
	resp, err := client.Do(req)
	require.NoError(t, err)

	var nextResp services_pb.NextIdResponse
	decodeProtoResponse(t, resp, &nextResp)
	assert.NotEmpty(t, nextResp.Id)
}

func TestModelMemoryService_HTTP_Event(t *testing.T) {
	ctx := context.Background()
	srv, _ := setupTestServer(t, ctx)
	defer srv.Stop()

	client := &http.Client{}
	httpEventPayload, _ := structpb.NewStruct(map[string]interface{}{"data": "payload"})
	event := &model_pb.Event{
		EventId: "http-event-1",
		Event:   httpEventPayload,
		Ctime:   42,
	}
	eventState := &model_pb.EventState{
		EventId:    "http-event-1",
		WorkflowId: "workflow-123",
		StepId:     3,
		Mtime:      84,
	}

	processReq := &services_pb.ProcessEventRequest{
		Event:      event,
		EventState: eventState,
	}
	payload, err := protojson.Marshal(processReq)
	require.NoError(t, err)

	processURL := fmt.Sprintf("http://%s%s", srv.HttpAddrPort(), routeEventProcess)
	processHTTPReq, err := http.NewRequest(http.MethodPost, processURL, bytes.NewReader(payload))
	require.NoError(t, err)
	processHTTPReq.Header.Set("Content-Type", "application/json")
	httpTestRequest(processHTTPReq)
	resp, err := client.Do(processHTTPReq)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	getEventURL := fmt.Sprintf("http://%s/v1/events/%s", srv.HttpAddrPort(), event.EventId)
	getEventHTTPReq, err := http.NewRequest(http.MethodGet, getEventURL, nil)
	require.NoError(t, err)
	httpTestRequest(getEventHTTPReq)
	resp, err = client.Do(getEventHTTPReq)
	require.NoError(t, err)

	var getEventResp services_pb.GetEventResponse
	decodeProtoResponse(t, resp, &getEventResp)
	assert.Equal(t, event.EventId, getEventResp.Event.EventId)
	assert.NotNil(t, getEventResp.Event.Event)

	getEventStateURL := fmt.Sprintf("http://%s/v1/events/%s/state", srv.HttpAddrPort(), event.EventId)
	getStateHTTPReq, err := http.NewRequest(http.MethodGet, getEventStateURL, nil)
	require.NoError(t, err)
	httpTestRequest(getStateHTTPReq)
	resp, err = client.Do(getStateHTTPReq)
	require.NoError(t, err)

	var getStateResp services_pb.GetEventStateResponse
	decodeProtoResponse(t, resp, &getStateResp)
	assert.Equal(t, eventState.WorkflowId, getStateResp.EventState.WorkflowId)
	assert.Equal(t, eventState.StepId, getStateResp.EventState.StepId)
}

func TestModelMemoryService_HTTP_WorkflowState(t *testing.T) {
	ctx := context.Background()
	srv, _ := setupTestServer(t, ctx)
	defer srv.Stop()

	client := &http.Client{}
	workflowState := &model_pb.WorkflowState{
		WorkflowId:    "http-workflow",
		WorkflowCfgId: "cfg-1",
	}
	reqBody := &services_pb.SetWorkflowStateRequest{
		WorkflowState: workflowState,
		Intermediate:  true,
	}
	payload, err := protojson.Marshal(reqBody)
	require.NoError(t, err)

	setURL := fmt.Sprintf("http://%s/v1/workflow/state/%s", srv.HttpAddrPort(), workflowState.WorkflowId)
	putReq, err := http.NewRequest(http.MethodPut, setURL, bytes.NewReader(payload))
	require.NoError(t, err)
	putReq.Header.Set("Content-Type", "application/json")
	httpTestRequest(putReq)
	resp, err := client.Do(putReq)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	getURL := fmt.Sprintf("http://%s/v1/workflow/state/%s", srv.HttpAddrPort(), workflowState.WorkflowId)
	getReq, err := http.NewRequest(http.MethodGet, getURL, nil)
	require.NoError(t, err)
	httpTestRequest(getReq)
	resp, err = client.Do(getReq)
	require.NoError(t, err)

	var getResp services_pb.GetWorkflowStateResponse
	decodeProtoResponse(t, resp, &getResp)
	assert.Equal(t, workflowState.WorkflowId, getResp.WorkflowState.WorkflowId)
	assert.Equal(t, workflowState.GetWorkflowCfgId(), getResp.WorkflowState.GetWorkflowCfgId())
}

func TestModelMemoryService_HTTP_Configuration(t *testing.T) {
	ctx := context.Background()
	srv, _ := setupTestServer(t, ctx)
	defer srv.Stop()

	client := &http.Client{}
	workflowCfg := &model_pb.Workflow{
		Id:   "cfg-http",
		Name: "HTTP Workflow",
	}

	setWorkflowReq := &services_pb.SetWorkflowConfigurationRequest{
		WorkflowCfg: workflowCfg,
	}
	payload, err := protojson.Marshal(setWorkflowReq)
	require.NoError(t, err)

	setWorkflowURL := fmt.Sprintf("http://%s%s", srv.HttpAddrPort(), routeWorkflowConfigurations)
	setWorkflowHTTPReq, err := http.NewRequest(http.MethodPost, setWorkflowURL, bytes.NewReader(payload))
	require.NoError(t, err)
	setWorkflowHTTPReq.Header.Set("Content-Type", "application/json")
	httpTestRequest(setWorkflowHTTPReq)
	resp, err := client.Do(setWorkflowHTTPReq)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	getWorkflowURL := fmt.Sprintf("http://%s/v1/configs/workflow/%s", srv.HttpAddrPort(), workflowCfg.Id)
	getWorkflowHTTPReq, err := http.NewRequest(http.MethodGet, getWorkflowURL, nil)
	require.NoError(t, err)
	httpTestRequest(getWorkflowHTTPReq)
	resp, err = client.Do(getWorkflowHTTPReq)
	require.NoError(t, err)

	var getWorkflowResp services_pb.GetWorkflowConfigurationResponse
	decodeProtoResponse(t, resp, &getWorkflowResp)
	assert.Equal(t, workflowCfg.Name, getWorkflowResp.WorkflowCfg.Name)

	config := &configs_pb.Config{
		Workflows:  []*model_pb.Workflow{workflowCfg},
		Processors: []*model_pb.Processor{{Id: "processor-http"}},
	}
	setConfigReq := &services_pb.SetConfigRequest{Config: config}
	payload, err = protojson.Marshal(setConfigReq)
	require.NoError(t, err)

	setConfigURL := fmt.Sprintf("http://%s%s", srv.HttpAddrPort(), routeConfigs)
	setConfigHTTPReq, err := http.NewRequest(http.MethodPost, setConfigURL, bytes.NewReader(payload))
	require.NoError(t, err)
	setConfigHTTPReq.Header.Set("Content-Type", "application/json")
	httpTestRequest(setConfigHTTPReq)
	resp, err = client.Do(setConfigHTTPReq)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	getConfigHTTPReq, err := http.NewRequest(http.MethodGet, setConfigURL, nil)
	require.NoError(t, err)
	httpTestRequest(getConfigHTTPReq)
	resp, err = client.Do(getConfigHTTPReq)
	require.NoError(t, err)

	var getConfigResp services_pb.GetConfigResponse
	decodeProtoResponse(t, resp, &getConfigResp)
	assert.Len(t, getConfigResp.Config.Workflows, 1)
	assert.Equal(t, "processor-http", getConfigResp.Config.Processors[0].Id)
}

func decodeProtoResponse(t *testing.T, resp *http.Response, msg proto.Message) {
	t.Helper()

	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	err = protojson.Unmarshal(body, msg)
	require.NoError(t, err)
}
