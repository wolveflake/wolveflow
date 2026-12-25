// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	"github.com/wolveflake/wolveflow/go/common/auth"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// Concurrent cache misses for the same workflow must all resolve to a single
// cached WorkflowState instance. Separate instances each hold their own copy
// of the state and their own mutex, so parallel step completions (fan-out
// steps of a new run finishing together) would persist over each other and
// silently lose step updates, stalling the run before fan-in.
func TestGetWorkflowState_ConcurrentMissesShareOneInstance(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	wf := loadTestWorkflow(t)
	workflowProto := loadTestWorkflowProto(t)

	mockProcessor := newMockEventProcessor()
	backend := newTestBackendWithMockProcessor(t, mockProcessor)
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

	workflowState := NewWorkflowState(wf, backend.clientParams())
	workflowId := workflowState.proto.GetWorkflowId()
	require.NoError(t, workflowState.PersistState(false))

	tenantMD := metadata.Pairs(auth.HeaderOrgID, "test-org", auth.HeaderUserID, "test-user")

	const workers = 16
	instances := make([]*WorkflowState, workers)
	errs := make([]error, workers)
	var start, done sync.WaitGroup
	start.Add(1)
	done.Add(workers)
	for i := 0; i < workers; i++ {
		go func(i int) {
			defer done.Done()
			start.Wait()
			instances[i], errs[i] = service.GetWorkflowState(workflowId, tenantMD)
		}(i)
	}
	start.Done()
	done.Wait()

	for i := 0; i < workers; i++ {
		require.NoError(t, errs[i])
		require.Same(t, instances[0], instances[i],
			"GetWorkflowState returned distinct instances for the same workflow")
	}
}
