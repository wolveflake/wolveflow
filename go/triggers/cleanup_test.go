// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	"github.com/wolveflake/wolveflow/go/common/auth"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// fakeCleanupClient is an in-memory stand-in for the ConfigurationServiceClient
// surface used by CleanupOrphanedTriggers.
type fakeCleanupClient struct {
	// triggersByOrg maps tenant org id (read from incoming context metadata) to
	// the list of triggers stored for that org.
	triggersByOrg map[string][]*triggers_pb.Trigger

	// workflows maps org id -> set of existing workflow_cfg_ids.
	workflows map[string]map[string]bool

	deletedTriggerIDs []string
	listCalls         int
	getCalls          int
	deleteCalls       int
}

func newFakeCleanupClient() *fakeCleanupClient {
	return &fakeCleanupClient{
		triggersByOrg: map[string][]*triggers_pb.Trigger{},
		workflows:     map[string]map[string]bool{},
	}
}

func (f *fakeCleanupClient) addTrigger(orgID string, trig *triggers_pb.Trigger) {
	f.triggersByOrg[orgID] = append(f.triggersByOrg[orgID], trig)
}

func (f *fakeCleanupClient) addWorkflow(orgID, workflowCfgID string) {
	if f.workflows[orgID] == nil {
		f.workflows[orgID] = map[string]bool{}
	}
	f.workflows[orgID][workflowCfgID] = true
}

func (f *fakeCleanupClient) ListTriggerConfigurations(
	ctx context.Context,
	_ *services_pb.ListTriggerConfigurationsRequest,
	_ ...grpc.CallOption,
) (*services_pb.ListTriggerConfigurationsResponse, error) {
	f.listCalls++
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}
	return &services_pb.ListTriggerConfigurationsResponse{
		Triggers: f.triggersByOrg[tenant.OrgId],
	}, nil
}

func (f *fakeCleanupClient) GetWorkflowConfiguration(
	ctx context.Context,
	req *services_pb.GetWorkflowConfigurationRequest,
	_ ...grpc.CallOption,
) (*services_pb.GetWorkflowConfigurationResponse, error) {
	f.getCalls++
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}
	if f.workflows[tenant.OrgId][req.GetWorkflowCfgId()] {
		return &services_pb.GetWorkflowConfigurationResponse{}, nil
	}
	return nil, fmt.Errorf("workflow configuration not found for id: %s", req.GetWorkflowCfgId())
}

func (f *fakeCleanupClient) DeleteTriggerConfiguration(
	ctx context.Context,
	req *services_pb.DeleteTriggerConfigurationRequest,
	_ ...grpc.CallOption,
) (*services_pb.DeleteTriggerConfigurationResponse, error) {
	f.deleteCalls++
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}
	f.deletedTriggerIDs = append(f.deletedTriggerIDs, req.GetTriggerId())

	// Mirror the persistence behavior of removing the trigger from the in-memory list
	// so a second list call doesn't see it.
	remaining := make([]*triggers_pb.Trigger, 0, len(f.triggersByOrg[tenant.OrgId]))
	for _, t := range f.triggersByOrg[tenant.OrgId] {
		if t.GetTriggerId() != req.GetTriggerId() {
			remaining = append(remaining, t)
		}
	}
	f.triggersByOrg[tenant.OrgId] = remaining
	return &services_pb.DeleteTriggerConfigurationResponse{}, nil
}

type discardLogger struct{}

func (discardLogger) Infow(string, ...interface{})  {}
func (discardLogger) Warnw(string, ...interface{})  {}
func (discardLogger) Errorw(string, ...interface{}) {}

func TestCleanupOrphanedTriggers_RequiresOrgIDs(t *testing.T) {
	_, err := CleanupOrphanedTriggers(context.Background(), newFakeCleanupClient(), nil, discardLogger{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "org id is required")
}

func TestCleanupOrphanedTriggers_KeepsUnassignedTriggers(t *testing.T) {
	// Triggers with empty workflow_cfg_id are intentionally unassigned —
	// they live in the trigger library waiting to be attached. The cleanup
	// must NOT delete them.
	client := newFakeCleanupClient()
	client.addTrigger("org-a", &triggers_pb.Trigger{TriggerId: "t1"})

	stats, err := CleanupOrphanedTriggers(context.Background(), client, []string{"org-a"}, discardLogger{})

	require.NoError(t, err)
	assert.Equal(t, 1, stats.Scanned)
	assert.Equal(t, 0, stats.DeletedMissingCfg)
	assert.Equal(t, 1, stats.Kept)
	assert.Empty(t, client.deletedTriggerIDs)
}

func TestCleanupOrphanedTriggers_DeletesMissingWorkflow(t *testing.T) {
	client := newFakeCleanupClient()
	client.addTrigger("org-a", &triggers_pb.Trigger{TriggerId: "t1", Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-gone"}})

	stats, err := CleanupOrphanedTriggers(context.Background(), client, []string{"org-a"}, discardLogger{})

	require.NoError(t, err)
	assert.Equal(t, 1, stats.Scanned)
	assert.Equal(t, 1, stats.DeletedMissingCfg)
	assert.Equal(t, 0, stats.Kept)
	assert.Equal(t, []string{"t1"}, client.deletedTriggerIDs)
}

func TestCleanupOrphanedTriggers_KeepsValidTriggers(t *testing.T) {
	client := newFakeCleanupClient()
	client.addWorkflow("org-a", "wf-1")
	client.addTrigger("org-a", &triggers_pb.Trigger{TriggerId: "t1", Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-1"}})

	stats, err := CleanupOrphanedTriggers(context.Background(), client, []string{"org-a"}, discardLogger{})

	require.NoError(t, err)
	assert.Equal(t, 1, stats.Scanned)
	assert.Equal(t, 0, stats.DeletedMissingCfg)
	assert.Equal(t, 1, stats.Kept)
	assert.Empty(t, client.deletedTriggerIDs)
}

func TestCleanupOrphanedTriggers_MultipleOrgs(t *testing.T) {
	client := newFakeCleanupClient()

	// org-a: one valid trigger, one trigger pointing at a missing workflow
	client.addWorkflow("org-a", "wf-a1")
	client.addTrigger("org-a", &triggers_pb.Trigger{TriggerId: "t-a1", Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-a1"}})
	client.addTrigger("org-a", &triggers_pb.Trigger{TriggerId: "t-a2", Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-gone"}})

	// org-b: one unassigned trigger (no workflowCfgId) — must be kept.
	client.addTrigger("org-b", &triggers_pb.Trigger{TriggerId: "t-b1"})

	// org-c: triggers are NOT visible from other orgs (tenant scoping)
	client.addWorkflow("org-c", "wf-c1")
	client.addTrigger("org-c", &triggers_pb.Trigger{TriggerId: "t-c1", Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-c1"}})

	stats, err := CleanupOrphanedTriggers(context.Background(), client, []string{"org-a", "org-b"}, discardLogger{})
	require.NoError(t, err)

	assert.Equal(t, 3, stats.Scanned) // t-a1, t-a2, t-b1
	assert.Equal(t, 1, stats.DeletedMissingCfg)
	assert.Equal(t, 2, stats.Kept) // t-a1 (valid) + t-b1 (unassigned)
	assert.ElementsMatch(t, []string{"t-a2"}, client.deletedTriggerIDs)

	// org-c was not scanned because it wasn't in orgIDs.
	assert.Len(t, client.triggersByOrg["org-c"], 1)
	// t-b1 (unassigned) must still be present in org-b.
	assert.Len(t, client.triggersByOrg["org-b"], 1)
}

func TestCleanupOrphanedTriggers_TransientErrorKeepsTrigger(t *testing.T) {
	client := &transientErrorClient{
		fakeCleanupClient: newFakeCleanupClient(),
	}
	client.addTrigger("org-a", &triggers_pb.Trigger{TriggerId: "t1", Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-1"}})

	stats, err := CleanupOrphanedTriggers(context.Background(), client, []string{"org-a"}, discardLogger{})

	require.NoError(t, err)
	assert.Equal(t, 1, stats.Scanned)
	assert.Equal(t, 0, stats.DeletedMissingCfg)
	assert.Equal(t, 1, stats.Kept, "transient errors must not cause deletion")
	assert.Empty(t, client.deletedTriggerIDs)
}

// transientErrorClient returns a non-"not found" error from GetWorkflowConfiguration
// to simulate a transient failure (e.g., a store timeout).
type transientErrorClient struct {
	*fakeCleanupClient
}

func (c *transientErrorClient) GetWorkflowConfiguration(
	_ context.Context,
	_ *services_pb.GetWorkflowConfigurationRequest,
	_ ...grpc.CallOption,
) (*services_pb.GetWorkflowConfigurationResponse, error) {
	return nil, fmt.Errorf("rpc error: deadline exceeded")
}
