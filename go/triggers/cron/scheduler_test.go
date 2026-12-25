// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package cron

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

func TestCronTriggerScheduler_AddRemoveTrigger(t *testing.T) {
	scheduler := NewCronTriggerScheduler()
	defer scheduler.Stop()

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Name:      "Test Cron",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "* * * * *", // Every minute
			},
		},
	}

	err := scheduler.AddTrigger(trigger)
	require.NoError(t, err)

	ids := scheduler.GetScheduledTriggerIDs()
	assert.Contains(t, ids, "trigger-1")

	scheduler.RemoveTrigger("trigger-1")
	ids = scheduler.GetScheduledTriggerIDs()
	assert.NotContains(t, ids, "trigger-1")
}

func TestCronTriggerScheduler_InvalidCronExpression(t *testing.T) {
	scheduler := NewCronTriggerScheduler()
	defer scheduler.Stop()

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "invalid cron",
			},
		},
	}

	err := scheduler.AddTrigger(trigger)
	assert.Error(t, err)
}

func TestCronTriggerScheduler_NonCronTrigger(t *testing.T) {
	scheduler := NewCronTriggerScheduler()
	defer scheduler.Stop()

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
	}

	err := scheduler.AddTrigger(trigger)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not a cron trigger")
}

func TestCronTriggerScheduler_MissingCronConfig(t *testing.T) {
	scheduler := NewCronTriggerScheduler()
	defer scheduler.Stop()

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
	}

	err := scheduler.AddTrigger(trigger)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no cron config")
}

func TestCronTriggerScheduler_UpdateTrigger(t *testing.T) {
	scheduler := NewCronTriggerScheduler()
	defer scheduler.Stop()

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "0 9 * * *",
			},
		},
	}

	err := scheduler.AddTrigger(trigger)
	require.NoError(t, err)

	// Update cron expression - need to modify through GetCronConfig()
	trigger.GetCronConfig().CronExpression = "0 10 * * *"
	err = scheduler.UpdateTrigger(trigger)
	require.NoError(t, err)

	// Verify still scheduled
	ids := scheduler.GetScheduledTriggerIDs()
	assert.Contains(t, ids, "trigger-1")
}

func TestCronTriggerScheduler_GetNextRunTime(t *testing.T) {
	scheduler := NewCronTriggerScheduler()
	scheduler.Start()
	defer scheduler.Stop()

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "* * * * *", // Every minute
			},
		},
	}

	err := scheduler.AddTrigger(trigger)
	require.NoError(t, err)

	nextRun, ok := scheduler.GetNextRunTime("trigger-1")
	assert.True(t, ok)
	assert.True(t, nextRun.After(time.Now()))

	// Non-existent trigger
	_, ok = scheduler.GetNextRunTime("nonexistent")
	assert.False(t, ok)
}

func TestCronTriggerScheduler_TimezoneSupport(t *testing.T) {
	scheduler := NewCronTriggerScheduler()
	defer scheduler.Stop()

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "0 9 * * *",
				Timezone:       "America/New_York",
			},
		},
	}

	err := scheduler.AddTrigger(trigger)
	require.NoError(t, err)
}

func TestCronTriggerScheduler_InvalidTimezone(t *testing.T) {
	scheduler := NewCronTriggerScheduler()
	defer scheduler.Stop()

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "0 9 * * *",
				Timezone:       "Invalid/Timezone",
			},
		},
	}

	err := scheduler.AddTrigger(trigger)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid timezone")
}

func TestCronTriggerScheduler_Callback(t *testing.T) {
	scheduler := NewCronTriggerScheduler()

	var mu sync.Mutex
	var firedTriggers []string

	scheduler.SetCallback(func(ctx context.Context, trigger *triggers_pb.Trigger) error {
		mu.Lock()
		defer mu.Unlock()
		firedTriggers = append(firedTriggers, trigger.GetTriggerId())
		return nil
	})

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Name:      "Quick Trigger",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "* * * * *",
			},
		},
	}

	err := scheduler.AddTrigger(trigger)
	require.NoError(t, err)

	scheduler.Start()
	defer scheduler.Stop()

	// Manually trigger the execution for testing
	scheduler.executeTrigger("trigger-1")

	mu.Lock()
	assert.Contains(t, firedTriggers, "trigger-1")
	mu.Unlock()
}

func TestCronTriggerScheduler_CallbackNotSet(t *testing.T) {
	scheduler := NewCronTriggerScheduler()
	defer scheduler.Stop()

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "* * * * *",
			},
		},
	}

	err := scheduler.AddTrigger(trigger)
	require.NoError(t, err)

	// Should not panic even without callback
	scheduler.executeTrigger("trigger-1")
}

func TestCronTriggerScheduler_ReplaceTrigger(t *testing.T) {
	scheduler := NewCronTriggerScheduler()
	defer scheduler.Stop()

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "0 9 * * *",
			},
		},
	}

	err := scheduler.AddTrigger(trigger)
	require.NoError(t, err)

	// Add same trigger again should replace it
	trigger.GetCronConfig().CronExpression = "0 10 * * *"
	err = scheduler.AddTrigger(trigger)
	require.NoError(t, err)

	ids := scheduler.GetScheduledTriggerIDs()
	assert.Len(t, ids, 1)
}
