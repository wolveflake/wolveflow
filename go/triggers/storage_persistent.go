// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/wolveflake/wolveflow/go/common/auth"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// PersistentTriggerStore implements TriggerStore backed by the ConfigurationService
// in the durable store. It maintains an in-memory cache for fast lookups
// and delegates writes to durable storage via the ConfigurationService gRPC client.
type PersistentTriggerStore struct {
	client services_pb.ConfigurationServiceClient

	mu         sync.RWMutex
	cache      map[string]*triggers_pb.Trigger           // key: triggerId -> trigger
	executions map[string][]*triggers_pb.TriggerExecution // triggerID -> executions (in-memory only)
	loadedOrgs map[string]bool                            // track which orgs have been loaded
}

// NewPersistentTriggerStore creates a new persistent trigger store.
func NewPersistentTriggerStore(client services_pb.ConfigurationServiceClient) *PersistentTriggerStore {
	return &PersistentTriggerStore{
		client:     client,
		cache:      make(map[string]*triggers_pb.Trigger),
		executions: make(map[string][]*triggers_pb.TriggerExecution),
		loadedOrgs: make(map[string]bool),
	}
}

// ensureOrgLoaded loads all triggers for the given org into the cache if not already loaded.
func (s *PersistentTriggerStore) ensureOrgLoaded(ctx context.Context, orgID string) error {
	if s.loadedOrgs[orgID] {
		return nil
	}

	resp, err := s.client.ListTriggerConfigurations(ctx, &services_pb.ListTriggerConfigurationsRequest{})
	if err != nil {
		return fmt.Errorf("load triggers for org %s: %w", orgID, err)
	}

	for _, t := range resp.GetTriggers() {
		s.cache[t.GetTriggerId()] = t
	}
	s.loadedOrgs[orgID] = true
	return nil
}

func (s *PersistentTriggerStore) CountTriggers(ctx context.Context) (int, error) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return 0, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := s.ensureOrgLoaded(ctx, tenant.OrgId); err != nil {
		return 0, err
	}

	count := 0
	for _, t := range s.cache {
		if t.GetTenant().GetOrgId() == tenant.OrgId {
			count++
		}
	}
	return count, nil
}

func (s *PersistentTriggerStore) CreateTrigger(ctx context.Context, trigger *triggers_pb.Trigger) (*triggers_pb.Trigger, error) {
	if trigger.GetTriggerId() == "" {
		return nil, fmt.Errorf("trigger_id is required")
	}

	resp, err := s.client.CreateTriggerConfiguration(ctx, &services_pb.CreateTriggerConfigurationRequest{
		Trigger: trigger,
	})
	if err != nil {
		return nil, err
	}

	created := resp.GetTrigger()

	s.mu.Lock()
	s.cache[created.GetTriggerId()] = created
	s.mu.Unlock()

	return created, nil
}

func (s *PersistentTriggerStore) GetTrigger(ctx context.Context, triggerID string) (*triggers_pb.Trigger, error) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := s.ensureOrgLoaded(ctx, tenant.OrgId); err != nil {
		return nil, err
	}

	trigger, exists := s.cache[triggerID]
	if !exists || trigger.GetTenant().GetOrgId() != tenant.OrgId {
		return nil, fmt.Errorf("trigger %s not found", triggerID)
	}

	return trigger, nil
}

func (s *PersistentTriggerStore) UpdateTrigger(ctx context.Context, trigger *triggers_pb.Trigger) (*triggers_pb.Trigger, error) {
	if trigger.GetTriggerId() == "" {
		return nil, fmt.Errorf("trigger_id is required")
	}

	resp, err := s.client.UpdateTriggerConfiguration(ctx, &services_pb.UpdateTriggerConfigurationRequest{
		Trigger: trigger,
	})
	if err != nil {
		return nil, err
	}

	updated := resp.GetTrigger()

	s.mu.Lock()
	s.cache[updated.GetTriggerId()] = updated
	s.mu.Unlock()

	return updated, nil
}

func (s *PersistentTriggerStore) DeleteTrigger(ctx context.Context, triggerID string) error {
	_, err := s.client.DeleteTriggerConfiguration(ctx, &services_pb.DeleteTriggerConfigurationRequest{
		TriggerId: triggerID,
	})
	if err != nil {
		return err
	}

	s.mu.Lock()
	delete(s.cache, triggerID)
	delete(s.executions, triggerID)
	s.mu.Unlock()

	return nil
}

func (s *PersistentTriggerStore) ListTriggers(ctx context.Context, filter *TriggerFilter) ([]*triggers_pb.Trigger, error) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := s.ensureOrgLoaded(ctx, tenant.OrgId); err != nil {
		return nil, err
	}

	var result []*triggers_pb.Trigger
	for _, trigger := range s.cache {
		if trigger.GetTenant().GetOrgId() != tenant.OrgId {
			continue
		}
		if matchesTriggerFilter(trigger, filter) {
			result = append(result, trigger)
		}
	}

	return result, nil
}

// ListAllTriggers returns matching triggers across every tenant via the
// internal cross-org listing (startup-only cron re-arming; no tenant context
// required). Loaded triggers are cached and their orgs marked loaded.
func (s *PersistentTriggerStore) ListAllTriggers(ctx context.Context, filter *TriggerFilter) ([]*triggers_pb.Trigger, error) {
	resp, err := s.client.ListAllTriggerConfigurations(ctx, &services_pb.ListAllTriggerConfigurationsRequest{})
	if err != nil {
		return nil, fmt.Errorf("list all triggers: %w", err)
	}

	s.mu.Lock()
	for _, t := range resp.GetTriggers() {
		s.cache[t.GetTriggerId()] = t
		if orgID := t.GetTenant().GetOrgId(); orgID != "" {
			s.loadedOrgs[orgID] = true
		}
	}
	s.mu.Unlock()

	var result []*triggers_pb.Trigger
	for _, trigger := range resp.GetTriggers() {
		if matchesTriggerFilter(trigger, filter) {
			result = append(result, trigger)
		}
	}
	return result, nil
}

// RecordExecution stores an execution record (in-memory only).
func (s *PersistentTriggerStore) RecordExecution(ctx context.Context, execution *triggers_pb.TriggerExecution) error {
	if tenant, err := auth.MustGetTenant(ctx); err == nil {
		execution.Tenant = tenant
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	triggerID := execution.GetTriggerId()
	s.executions[triggerID] = append(s.executions[triggerID], execution)

	return nil
}

// ListExecutions returns execution history for a trigger (in-memory only).
func (s *PersistentTriggerStore) ListExecutions(ctx context.Context, triggerID string, filter *ExecutionFilter) ([]*triggers_pb.TriggerExecution, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	executions, exists := s.executions[triggerID]
	if !exists {
		return []*triggers_pb.TriggerExecution{}, nil
	}

	var result []*triggers_pb.TriggerExecution
	for _, exec := range executions {
		if matchesExecutionFilter(exec, filter) {
			result = append(result, exec)
		}
	}

	return result, nil
}

// ResolveTriggerByPath resolves a trigger ID from a webhook URL path.
// Supports two formats:
//   - /v1/hooks/{org_id}/{custom_path} — matches triggers with a custom url_path
//   - /v1/hooks/{org_id}/{trigger_id} — default format using the trigger's UUID
func (s *PersistentTriggerStore) ResolveTriggerByPath(requestPath string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// First try custom url_path match
	for _, trig := range s.cache {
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
		if _, exists := s.cache[candidateID]; exists {
			return candidateID
		}
	}

	return ""
}

func matchesTriggerFilter(trigger *triggers_pb.Trigger, filter *TriggerFilter) bool {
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

func matchesExecutionFilter(exec *triggers_pb.TriggerExecution, filter *ExecutionFilter) bool {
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

// Verify interface compliance
var _ TriggerStore = (*PersistentTriggerStore)(nil)
var _ TriggerPathResolver = (*PersistentTriggerStore)(nil)
