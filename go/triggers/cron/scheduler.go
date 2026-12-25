// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package cron

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap"

	"github.com/wolveflake/wolveflow/go/common/logger"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// TriggerCallback is called when a cron trigger fires.
type TriggerCallback func(ctx context.Context, trigger *triggers_pb.Trigger) error

// CronTriggerScheduler manages cron-based trigger scheduling.
type CronTriggerScheduler struct {
	mu       sync.RWMutex
	cron     *cron.Cron
	callback TriggerCallback

	// entryIDs maps trigger_id to cron entry ID
	entryIDs map[string]cron.EntryID
	// triggers maps trigger_id to trigger proto
	triggers map[string]*triggers_pb.Trigger

	log *zap.SugaredLogger
}

// NewCronTriggerScheduler creates a new cron scheduler.
func NewCronTriggerScheduler() *CronTriggerScheduler {
	return &CronTriggerScheduler{
		cron:     cron.New(cron.WithSeconds()),
		entryIDs: make(map[string]cron.EntryID),
		triggers: make(map[string]*triggers_pb.Trigger),
		log:      logger.S(),
	}
}

// Start begins the cron scheduler.
func (s *CronTriggerScheduler) Start() {
	s.cron.Start()
	s.log.Info("Cron scheduler started")
}

// Stop gracefully stops the cron scheduler.
func (s *CronTriggerScheduler) Stop() context.Context {
	s.log.Info("Stopping cron scheduler")
	return s.cron.Stop()
}

// SetCallback sets the function to be called when a trigger fires.
func (s *CronTriggerScheduler) SetCallback(callback TriggerCallback) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.callback = callback
}

// AddTrigger schedules a cron trigger.
func (s *CronTriggerScheduler) AddTrigger(trigger *triggers_pb.Trigger) error {
	if trigger.GetType() != triggers_pb.TriggerType_TRIGGER_TYPE_CRON {
		return fmt.Errorf("trigger %s is not a cron trigger", trigger.GetTriggerId())
	}

	cronConfig := trigger.GetCronConfig()
	if cronConfig == nil {
		return fmt.Errorf("trigger %s has no cron config", trigger.GetTriggerId())
	}

	cronExpr := cronConfig.GetCronExpression()
	if cronExpr == "" {
		return fmt.Errorf("trigger %s has empty cron expression", trigger.GetTriggerId())
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Remove existing entry if present
	if entryID, exists := s.entryIDs[trigger.GetTriggerId()]; exists {
		s.cron.Remove(entryID)
		delete(s.entryIDs, trigger.GetTriggerId())
		delete(s.triggers, trigger.GetTriggerId())
	}

	// Build schedule with timezone support
	schedule, err := s.buildSchedule(cronExpr, cronConfig.GetTimezone())
	if err != nil {
		return fmt.Errorf("invalid cron expression for trigger %s: %w", trigger.GetTriggerId(), err)
	}

	// Store trigger and create job
	triggerID := trigger.GetTriggerId()
	s.triggers[triggerID] = trigger

	entryID := s.cron.Schedule(schedule, cron.FuncJob(func() {
		s.executeTrigger(triggerID)
	}))
	s.entryIDs[triggerID] = entryID

	s.log.Infow("Added cron trigger",
		"trigger_id", triggerID,
		"cron_expression", cronExpr,
		"timezone", cronConfig.GetTimezone(),
		"entry_id", entryID)

	return nil
}

// RemoveTrigger removes a scheduled trigger.
func (s *CronTriggerScheduler) RemoveTrigger(triggerID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if entryID, exists := s.entryIDs[triggerID]; exists {
		s.cron.Remove(entryID)
		delete(s.entryIDs, triggerID)
		delete(s.triggers, triggerID)
		s.log.Infow("Removed cron trigger", "trigger_id", triggerID)
	}
}

// UpdateTrigger updates an existing trigger's schedule.
func (s *CronTriggerScheduler) UpdateTrigger(trigger *triggers_pb.Trigger) error {
	// Simply remove and re-add
	s.RemoveTrigger(trigger.GetTriggerId())
	return s.AddTrigger(trigger)
}

// GetScheduledTriggerIDs returns the IDs of all scheduled triggers.
func (s *CronTriggerScheduler) GetScheduledTriggerIDs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ids := make([]string, 0, len(s.entryIDs))
	for id := range s.entryIDs {
		ids = append(ids, id)
	}
	return ids
}

// GetNextRunTime returns the next scheduled run time for a trigger.
func (s *CronTriggerScheduler) GetNextRunTime(triggerID string) (time.Time, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entryID, exists := s.entryIDs[triggerID]
	if !exists {
		return time.Time{}, false
	}

	entry := s.cron.Entry(entryID)
	if entry.ID == 0 {
		return time.Time{}, false
	}

	return entry.Next, true
}

// buildSchedule creates a cron schedule with optional timezone.
func (s *CronTriggerScheduler) buildSchedule(cronExpr, timezone string) (cron.Schedule, error) {
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

	schedule, err := parser.Parse(cronExpr)
	if err != nil {
		return nil, err
	}

	// Apply timezone if specified
	if timezone != "" {
		loc, err := time.LoadLocation(timezone)
		if err != nil {
			return nil, fmt.Errorf("invalid timezone %q: %w", timezone, err)
		}
		// Wrap schedule with timezone-aware schedule
		schedule = &timezoneSchedule{
			schedule: schedule,
			loc:      loc,
		}
	}

	return schedule, nil
}

// executeTrigger is called when a cron job fires.
func (s *CronTriggerScheduler) executeTrigger(triggerID string) {
	s.mu.RLock()
	trigger, exists := s.triggers[triggerID]
	callback := s.callback
	s.mu.RUnlock()

	if !exists {
		s.log.Warnw("Cron trigger fired but trigger not found", "trigger_id", triggerID)
		return
	}

	if callback == nil {
		s.log.Warnw("Cron trigger fired but no callback set", "trigger_id", triggerID)
		return
	}

	s.log.Infow("Cron trigger firing", "trigger_id", triggerID, "name", trigger.GetName())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	if err := callback(ctx, trigger); err != nil {
		s.log.Errorw("Cron trigger execution failed",
			"trigger_id", triggerID,
			"error", err)
	}
}

// timezoneSchedule wraps a schedule with timezone support.
type timezoneSchedule struct {
	schedule cron.Schedule
	loc      *time.Location
}

// Next returns the next activation time in the specified timezone.
func (s *timezoneSchedule) Next(t time.Time) time.Time {
	// Convert to the target timezone for evaluation
	localTime := t.In(s.loc)
	// Get next time from underlying schedule
	nextLocal := s.schedule.Next(localTime)
	// Convert back to UTC for storage
	return nextLocal.UTC()
}
