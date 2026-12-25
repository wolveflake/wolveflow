// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/wolveflake/wolveflow/go/common/auth"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// MemoryTriggerStore is an in-memory implementation of TriggerStore for testing.
type MemoryTriggerStore struct {
	mu         sync.RWMutex
	triggers   map[string]*triggers_pb.Trigger            // key: orgId/triggerId
	executions map[string][]*triggers_pb.TriggerExecution  // triggerID -> executions
}

// NewMemoryTriggerStore creates a new in-memory trigger store.
func NewMemoryTriggerStore() *MemoryTriggerStore {
	return &MemoryTriggerStore{
		triggers:   make(map[string]*triggers_pb.Trigger),
		executions: make(map[string][]*triggers_pb.TriggerExecution),
	}
}

func triggerTenantKey(orgID, triggerID string) string {
	return orgID + "/" + triggerID
}

func mustGetTenantInfo(ctx context.Context) (*model_pb.TenantInfo, error) {
	return auth.MustGetTenant(ctx)
}

// CountTriggers returns the number of triggers for the caller's tenant.
func (s *MemoryTriggerStore) CountTriggers(ctx context.Context) (int, error) {
	tenant, err := mustGetTenantInfo(ctx)
	if err != nil {
		return 0, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	count := 0
	for _, trigger := range s.triggers {
		if trigger.GetTenant().GetOrgId() == tenant.OrgId {
			count++
		}
	}
	return count, nil
}

// CreateTrigger stores a new trigger.
func (s *MemoryTriggerStore) CreateTrigger(ctx context.Context, trigger *triggers_pb.Trigger) (*triggers_pb.Trigger, error) {
	if trigger.GetTriggerId() == "" {
		return nil, fmt.Errorf("trigger_id is required")
	}

	tenant, err := mustGetTenantInfo(ctx)
	if err != nil {
		return nil, err
	}

	trigger.Tenant = tenant

	s.mu.Lock()
	defer s.mu.Unlock()

	key := triggerTenantKey(tenant.OrgId, trigger.GetTriggerId())
	if _, exists := s.triggers[key]; exists {
		return nil, fmt.Errorf("trigger %s already exists", trigger.GetTriggerId())
	}

	s.triggers[key] = trigger
	return trigger, nil
}

// GetTrigger retrieves a trigger by ID.
func (s *MemoryTriggerStore) GetTrigger(ctx context.Context, triggerID string) (*triggers_pb.Trigger, error) {
	tenant, err := mustGetTenantInfo(ctx)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	trigger, exists := s.triggers[triggerTenantKey(tenant.OrgId, triggerID)]
	if !exists {
		return nil, fmt.Errorf("trigger %s not found", triggerID)
	}

	return trigger, nil
}

// UpdateTrigger updates an existing trigger.
func (s *MemoryTriggerStore) UpdateTrigger(ctx context.Context, trigger *triggers_pb.Trigger) (*triggers_pb.Trigger, error) {
	tenant, err := mustGetTenantInfo(ctx)
	if err != nil {
		return nil, err
	}

	trigger.Tenant = tenant

	s.mu.Lock()
	defer s.mu.Unlock()

	key := triggerTenantKey(tenant.OrgId, trigger.GetTriggerId())
	if _, exists := s.triggers[key]; !exists {
		return nil, fmt.Errorf("trigger %s not found", trigger.GetTriggerId())
	}

	s.triggers[key] = trigger
	return trigger, nil
}

// DeleteTrigger removes a trigger by ID.
func (s *MemoryTriggerStore) DeleteTrigger(ctx context.Context, triggerID string) error {
	tenant, err := mustGetTenantInfo(ctx)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := triggerTenantKey(tenant.OrgId, triggerID)
	if _, exists := s.triggers[key]; !exists {
		return fmt.Errorf("trigger %s not found", triggerID)
	}

	delete(s.triggers, key)
	delete(s.executions, triggerID)
	return nil
}

// ListTriggers returns triggers matching the filter.
// ListAllTriggers returns matching triggers across every tenant (startup-only
// cron re-arming; no tenant context required).
func (s *MemoryTriggerStore) ListAllTriggers(_ context.Context, filter *TriggerFilter) ([]*triggers_pb.Trigger, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []*triggers_pb.Trigger
	for _, trigger := range s.triggers {
		if s.matchesTriggerFilter(trigger, filter) {
			result = append(result, trigger)
		}
	}
	return result, nil
}

func (s *MemoryTriggerStore) ListTriggers(ctx context.Context, filter *TriggerFilter) ([]*triggers_pb.Trigger, error) {
	tenant, err := mustGetTenantInfo(ctx)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []*triggers_pb.Trigger
	for _, trigger := range s.triggers {
		if trigger.GetTenant().GetOrgId() != tenant.OrgId {
			continue
		}
		if s.matchesTriggerFilter(trigger, filter) {
			result = append(result, trigger)
		}
	}

	return result, nil
}

func (s *MemoryTriggerStore) matchesTriggerFilter(trigger *triggers_pb.Trigger, filter *TriggerFilter) bool {
	if filter == nil {
		return true
	}

	if filter.Type != triggers_pb.TriggerType_TRIGGER_TYPE_UNSPECIFIED && trigger.GetType() != filter.Type {
		return false
	}

	if filter.Status != triggers_pb.TriggerStatus_TRIGGER_STATUS_UNSPECIFIED && trigger.GetStatus() != filter.Status {
		return false
	}

	if filter.WorkflowCfgID != "" && trigger.GetWorkflowCfgId() != filter.WorkflowCfgID {
		return false
	}

	if len(filter.Tags) > 0 {
		triggerTags := make(map[string]bool)
		for _, tag := range trigger.GetTags() {
			triggerTags[tag] = true
		}
		for _, tag := range filter.Tags {
			if !triggerTags[tag] {
				return false
			}
		}
	}

	return true
}

// RecordExecution stores an execution record.
func (s *MemoryTriggerStore) RecordExecution(ctx context.Context, execution *triggers_pb.TriggerExecution) error {
	// Stamp tenant on execution
	if tenant, err := mustGetTenantInfo(ctx); err == nil {
		execution.Tenant = tenant
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	triggerID := execution.GetTriggerId()
	s.executions[triggerID] = append(s.executions[triggerID], execution)

	return nil
}

// ListExecutions returns execution history for a trigger.
func (s *MemoryTriggerStore) ListExecutions(ctx context.Context, triggerID string, filter *ExecutionFilter) ([]*triggers_pb.TriggerExecution, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	executions, exists := s.executions[triggerID]
	if !exists {
		return []*triggers_pb.TriggerExecution{}, nil
	}

	var result []*triggers_pb.TriggerExecution
	for _, exec := range executions {
		if s.matchesExecutionFilter(exec, filter) {
			result = append(result, exec)
		}
	}

	return result, nil
}

func (s *MemoryTriggerStore) matchesExecutionFilter(exec *triggers_pb.TriggerExecution, filter *ExecutionFilter) bool {
	if filter == nil {
		return true
	}

	if filter.StartTime > 0 && exec.GetExecutionTime() < filter.StartTime {
		return false
	}

	if filter.EndTime > 0 && exec.GetExecutionTime() > filter.EndTime {
		return false
	}

	if filter.Status != triggers_pb.TriggerExecution_EXECUTION_STATUS_UNSPECIFIED && exec.GetStatus() != filter.Status {
		return false
	}

	return true
}

// ResolveTriggerByPath resolves a trigger ID from a webhook URL path.
// Supports two formats:
//   - /v1/hooks/{org_id}/{custom_path} — matches triggers with a custom url_path
//   - /v1/hooks/{org_id}/{trigger_id} — default format using the trigger's UUID
func (s *MemoryTriggerStore) ResolveTriggerByPath(requestPath string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// First try custom url_path match
	for _, trig := range s.triggers {
		customPath := GetCustomURLPath(trig)
		if customPath == "" {
			continue
		}
		orgID := trig.GetTenant().GetOrgId()
		if orgID == "" {
			continue
		}
		namespacedPath := fmt.Sprintf("/v1/hooks/%s%s", orgID, customPath)
		if namespacedPath == requestPath {
			return trig.GetTriggerId()
		}
	}

	// Fallback: try /v1/hooks/{org_id}/{trigger_id} format
	parts := strings.SplitN(strings.TrimPrefix(requestPath, "/v1/hooks/"), "/", 2)
	if len(parts) == 2 {
		candidateID := parts[1]
		key := triggerTenantKey(parts[0], candidateID)
		if _, exists := s.triggers[key]; exists {
			return candidateID
		}
	}

	return ""
}

// Verify interface compliance
var _ TriggerStore = (*MemoryTriggerStore)(nil)
var _ TriggerPathResolver = (*MemoryTriggerStore)(nil)
