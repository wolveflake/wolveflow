// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package event_processor_memory

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// durableWorkflowCfg returns a workflow cfg with is_durable=true and one HTTP
// step pointing at the given lambda URL.
func durableWorkflowCfg(cfgID, lambdaURL string) *model_pb.Workflow {
	return &model_pb.Workflow{
		Id:        cfgID,
		Name:      "durable-workflow",
		IsDurable: true,
		Steps: []*model_pb.Step{{
			Id:   1,
			Name: "step1",
			ProcessorRef: &model_pb.Step_Processor{
				Processor: &model_pb.Processor{
					Type: &model_pb.Processor_Http{
						Http: &model_pb.HttpProcessor{
							Lambdas:    []*model_pb.Lambda{{Url: lambdaURL}},
							MaxRetries: 2,
						},
					},
				},
			},
		}},
	}
}

// lambdaHitCounter tallies how many times the fake lambda server was invoked.
type lambdaHitCounter struct{ hits int64 }

func (c *lambdaHitCounter) handler(w http.ResponseWriter, _ *http.Request) {
	atomic.AddInt64(&c.hits, 1)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"result": "ok"}`))
}

func (c *lambdaHitCounter) count() int64 { return atomic.LoadInt64(&c.hits) }

func TestProcessEvent_Durable_PersistsWithoutInvokingLambda(t *testing.T) {
	ctx := context.Background()

	hits := &lambdaHitCounter{}
	lambdaServer := httptest.NewServer(http.HandlerFunc(hits.handler))
	defer lambdaServer.Close()

	wsStore := &mockWorkflowStateStore{
		workflowStates: map[string]*model_pb.WorkflowState{
			"w-dur": {WorkflowId: "w-dur", WorkflowCfgId: "cfg-dur"},
		},
	}
	cfgStore := &mockConfigurationStore{
		workflowConfigs: map[string]*model_pb.Workflow{
			"cfg-dur": durableWorkflowCfg("cfg-dur", lambdaServer.URL),
		},
	}
	evtStore := &mockEventStore{}
	stateEng := &mockStateEngine{done: make(chan struct{})}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, wsStore)
		services_pb.RegisterConfigurationServiceServer(s, cfgStore)
		services_pb.RegisterEventServiceServer(s, evtStore)
		services_pb.RegisterStateEngineServiceServer(s, stateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, &mockIdGenerator{nextId: "should-not-be-used"})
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
		Event:      &model_pb.Event{EventId: "evt-in", Event: mustNewStruct(map[string]interface{}{"k": "v"})},
		EventState: &model_pb.EventState{EventId: "evt-in", WorkflowId: "w-dur", StepId: 1, WorkflowCfgId: "cfg-dur"},
	}

	resp, err := service.eventProcessorServer.ProcessEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// The input event + state are persisted (WAL publish happens in StoreEvent
	// in the durable store; here we assert the RPC reached the store).
	assert.NotNil(t, evtStore.events["evt-in"], "input event must be persisted for the WAL")
	assert.NotNil(t, evtStore.eventStates["evt-in"], "input event state must be persisted")

	// No lambda call should have happened — the durable dispatcher owns that.
	// Give any stray goroutine a moment to exhibit bad behavior.
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, int64(0), hits.count(), "durable ProcessEvent must not invoke lambda")

	// No state advancement either.
	select {
	case <-stateEng.done:
		t.Fatal("state engine must not be called from durable ProcessEvent")
	default:
	}
}

func TestExecuteEvent_RunsLambdaRegardlessOfDurability(t *testing.T) {
	ctx := context.Background()

	hits := &lambdaHitCounter{}
	lambdaServer := httptest.NewServer(http.HandlerFunc(hits.handler))
	defer lambdaServer.Close()

	wsStore := &mockWorkflowStateStore{
		workflowStates: map[string]*model_pb.WorkflowState{
			"w-dur": {WorkflowId: "w-dur", WorkflowCfgId: "cfg-dur"},
		},
	}
	cfgStore := &mockConfigurationStore{
		workflowConfigs: map[string]*model_pb.Workflow{
			"cfg-dur": durableWorkflowCfg("cfg-dur", lambdaServer.URL),
		},
	}
	evtStore := &mockEventStore{}
	stateEng := &mockStateEngine{done: make(chan struct{})}

	backend := newTestBackend(t, func(s *grpc.Server) {
		services_pb.RegisterWorkflowStateServiceServer(s, wsStore)
		services_pb.RegisterConfigurationServiceServer(s, cfgStore)
		services_pb.RegisterEventServiceServer(s, evtStore)
		services_pb.RegisterStateEngineServiceServer(s, stateEng)
		services_pb.RegisterIdGeneratorServiceServer(s, &mockIdGenerator{nextId: "out-1"})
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

	req := &services_pb.ExecuteEventRequest{
		Event:      &model_pb.Event{EventId: "evt-in", Event: mustNewStruct(map[string]interface{}{"k": "v"})},
		EventState: &model_pb.EventState{EventId: "evt-in", WorkflowId: "w-dur", StepId: 1, WorkflowCfgId: "cfg-dur"},
	}

	resp, err := service.eventProcessorServer.ExecuteEvent(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	// ExecuteEvent must run the full sync path even though is_durable=true.
	completed := stateEng.waitForCompletion(5 * time.Second)
	require.True(t, completed, "state engine must be called; ExecuteEvent bypasses durability check")

	assert.Equal(t, int64(1), hits.count(), "lambda must be invoked exactly once")
	assert.NotNil(t, evtStore.events["out-1"], "output event must be stored")
}
