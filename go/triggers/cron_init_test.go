// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/triggers/cron"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

func seedCronTrigger(t *testing.T, store TriggerStore, orgID, triggerID string, status triggers_pb.TriggerStatus) {
	t.Helper()
	ctx := auth.TestContext(orgID, "user-"+orgID)
	_, err := store.CreateTrigger(ctx, &triggers_pb.Trigger{
		TriggerId: triggerID,
		Name:      triggerID,
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Status:    status,
		Tenant:    &model_pb.TenantInfo{OrgId: orgID, UserId: "user-" + orgID},
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "*/5 * * * *",
			},
		},
		Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-" + triggerID},
	})
	require.NoError(t, err)
}

// Startup cron re-arming runs with no tenant context and must see enabled
// cron triggers from EVERY org — a tenant-scoped listing broke this: after
// any triggers-pod restart, no cron trigger fired again.
func TestInitializeCronTriggers_ReArmsAcrossOrgsWithoutTenant(t *testing.T) {
	store := NewMemoryTriggerStore()
	seedCronTrigger(t, store, "org-a", "cron-a", triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED)
	seedCronTrigger(t, store, "org-b", "cron-b", triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED)
	seedCronTrigger(t, store, "org-a", "cron-disabled", triggers_pb.TriggerStatus_TRIGGER_STATUS_DISABLED)

	scheduler := cron.NewCronTriggerScheduler()
	scheduler.SetCallback(func(context.Context, *triggers_pb.Trigger) error { return nil })

	svc := &TriggerService{
		ctx:           context.Background(), // deliberately tenant-free, like real startup
		log:           testLogger(),
		triggerStore:  store,
		cronScheduler: scheduler,
	}
	require.NoError(t, svc.initializeCronTriggers())

	scheduled := scheduler.GetScheduledTriggerIDs()
	assert.ElementsMatch(t, []string{"cron-a", "cron-b"}, scheduled,
		"enabled cron triggers from all orgs must be re-armed; disabled ones must not")
}

// The cross-tenant listing itself must work with a bare context and honor
// the filter.
func TestMemoryStore_ListAllTriggers(t *testing.T) {
	store := NewMemoryTriggerStore()
	seedCronTrigger(t, store, "org-a", "cron-a", triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED)
	seedCronTrigger(t, store, "org-b", "cron-b", triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED)

	all, err := store.ListAllTriggers(context.Background(), &TriggerFilter{
		Type:   triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Status: triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
	})
	require.NoError(t, err)

	ids := make([]string, 0, len(all))
	for _, tr := range all {
		ids = append(ids, tr.GetTriggerId())
	}
	assert.ElementsMatch(t, []string{"cron-a", "cron-b"}, ids)

	// Sanity: the tenant-scoped listing still rejects a bare context.
	_, err = store.ListTriggers(context.Background(), nil)
	require.Error(t, err, fmt.Sprintf("tenant-scoped listing should require tenant, got triggers: %v", ids))
}

// flakyListStore fails ListAllTriggers a fixed number of times before
// delegating, like a durable store that is still starting up.
type flakyListStore struct {
	TriggerStore
	mu       sync.Mutex
	failures int
	calls    int
}

func (f *flakyListStore) ListAllTriggers(ctx context.Context, filter *TriggerFilter) ([]*triggers_pb.Trigger, error) {
	f.mu.Lock()
	f.calls++
	fail := f.calls <= f.failures
	f.mu.Unlock()
	if fail {
		return nil, fmt.Errorf("rpc error: code = Unavailable desc = connection refused")
	}
	return f.TriggerStore.ListAllTriggers(ctx, filter)
}

func (f *flakyListStore) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// A trigger store that is unavailable at startup must not leave cron
// triggers unscheduled for the life of the pod: the load is retried until it
// succeeds.
func TestRetryInitializeCronTriggers_RecoversAfterStoreOutage(t *testing.T) {
	mem := NewMemoryTriggerStore()
	seedCronTrigger(t, mem, "org-a", "cron-a", triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED)
	store := &flakyListStore{TriggerStore: mem, failures: 3}

	scheduler := cron.NewCronTriggerScheduler()
	scheduler.SetCallback(func(context.Context, *triggers_pb.Trigger) error { return nil })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc := &TriggerService{ctx: ctx, log: testLogger(), triggerStore: store, cronScheduler: scheduler}

	require.Error(t, svc.initializeCronTriggers(), "first load hits the outage")

	done := make(chan struct{})
	go func() {
		svc.retryInitializeCronTriggers(time.Millisecond, 4*time.Millisecond)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("retry did not finish after the store recovered")
	}
	assert.Equal(t, []string{"cron-a"}, scheduler.GetScheduledTriggerIDs())
	assert.Equal(t, 4, store.callCount(), "three failures, then one successful load")
}

func TestRetryInitializeCronTriggers_StopsWhenServiceCloses(t *testing.T) {
	store := &flakyListStore{TriggerStore: NewMemoryTriggerStore(), failures: 1 << 30}
	scheduler := cron.NewCronTriggerScheduler()

	ctx, cancel := context.WithCancel(context.Background())
	svc := &TriggerService{ctx: ctx, log: testLogger(), triggerStore: store, cronScheduler: scheduler}

	done := make(chan struct{})
	go func() {
		svc.retryInitializeCronTriggers(time.Millisecond, time.Millisecond)
		close(done)
	}()
	require.Eventually(t, func() bool { return store.callCount() >= 2 }, 5*time.Second, time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("retry kept running after the service context was cancelled")
	}
}

// A trigger the API scheduled while the startup load was pending is at least
// as fresh as the listing and must not be overwritten by it.
func TestInitializeCronTriggers_KeepsAlreadyScheduledTrigger(t *testing.T) {
	store := NewMemoryTriggerStore()
	seedCronTrigger(t, store, "org-a", "cron-a", triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED)

	scheduler := cron.NewCronTriggerScheduler()
	scheduler.SetCallback(func(context.Context, *triggers_pb.Trigger) error { return nil })
	require.NoError(t, scheduler.AddTrigger(&triggers_pb.Trigger{
		TriggerId: "cron-a",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{CronExpression: "0 * * * *"},
		},
	}))
	hourly, ok := scheduler.GetNextRunTime("cron-a")
	require.True(t, ok)

	svc := &TriggerService{ctx: context.Background(), log: testLogger(), triggerStore: store, cronScheduler: scheduler}
	require.NoError(t, svc.initializeCronTriggers())

	next, ok := scheduler.GetNextRunTime("cron-a")
	require.True(t, ok)
	assert.Equal(t, hourly, next, "the API-scheduled hourly copy must be kept, not replaced by the listed */5 one")
}
