// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/wolveflake/wolveflow/go/common/auth"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// WorkflowStateStore implements services_pb.WorkflowStateServiceServer with in-memory storage
type WorkflowStateStore struct {
	services_pb.UnimplementedWorkflowStateServiceServer
	mu             sync.RWMutex
	workflowStates map[string]*model_pb.WorkflowState
}

// NewWorkflowStateStore creates a new in-memory workflow state store
func NewWorkflowStateStore() *WorkflowStateStore {
	return &WorkflowStateStore{
		workflowStates: make(map[string]*model_pb.WorkflowState),
	}
}

func (w *WorkflowStateStore) GetWorkflowState(ctx context.Context, req *services_pb.GetWorkflowStateRequest) (*services_pb.GetWorkflowStateResponse, error) {
	workflowId := req.GetWorkflowId()
	if workflowId == "" {
		return nil, fmt.Errorf("workflow id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	w.mu.RLock()
	defer w.mu.RUnlock()

	state, exists := w.workflowStates[workflowId]
	if !exists || state.OrgId != tenant.OrgId {
		return nil, fmt.Errorf("workflow state not found for workflow id: %s", workflowId)
	}
	return &services_pb.GetWorkflowStateResponse{WorkflowState: state}, nil
}

func (w *WorkflowStateStore) ListWorkflowStates(ctx context.Context, req *services_pb.ListWorkflowStatesRequest) (*services_pb.ListWorkflowStatesResponse, error) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	w.mu.RLock()
	defer w.mu.RUnlock()

	states := make([]*model_pb.WorkflowState, 0)
	for _, state := range w.workflowStates {
		if state.OrgId == tenant.OrgId {
			states = append(states, state)
		}
	}

	// Sort by mtime descending (most recent first)
	sort.Slice(states, func(i, j int) bool {
		return states[i].Mtime > states[j].Mtime
	})

	return &services_pb.ListWorkflowStatesResponse{WorkflowStates: states}, nil
}

// CountActiveWorkflows counts workflows for an org that are in PENDING or IN_PROGRESS status.
func (w *WorkflowStateStore) CountActiveWorkflows(orgID string) int {
	w.mu.RLock()
	defer w.mu.RUnlock()

	count := 0
	for _, state := range w.workflowStates {
		if state.OrgId == orgID &&
			(state.Status == model_pb.WorkflowState_PENDING ||
				state.Status == model_pb.WorkflowState_IN_PROGRESS) {
			count++
		}
	}
	return count
}

func (w *WorkflowStateStore) SetWorkflowState(ctx context.Context, req *services_pb.SetWorkflowStateRequest) (*services_pb.SetWorkflowStateResponse, error) {
	workflowState := req.GetWorkflowState()
	if workflowState == nil {
		return nil, fmt.Errorf("workflow state cannot be nil")
	}
	if workflowState.WorkflowId == "" {
		return nil, fmt.Errorf("workflow id cannot be empty")
	}

	// Stamp org_id/user_id on new workflow states.
	// If the state already exists, preserve its original tenant fields.
	w.mu.Lock()
	defer w.mu.Unlock()

	if existing, exists := w.workflowStates[workflowState.WorkflowId]; exists {
		// Preserve original ownership
		workflowState.OrgId = existing.OrgId
		workflowState.UserId = existing.UserId
	} else {
		// New workflow state — stamp tenant from context if not already set
		if workflowState.OrgId == "" {
			if tenant, err := auth.MustGetTenant(ctx); err == nil {
				workflowState.OrgId = tenant.OrgId
				workflowState.UserId = tenant.UserId
			}
		}
	}

	w.workflowStates[workflowState.WorkflowId] = workflowState
	return &services_pb.SetWorkflowStateResponse{}, nil
}
