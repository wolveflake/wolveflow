// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package workflow_api

import (
	"context"

	"google.golang.org/grpc"

	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// RoutingWorkflowStateClient implements WorkflowStateServiceClient by routing
// requests to both an in-memory backend and an optional durable
// backend. For reads, it tries memory first, then falls back to durable. For list
// operations, it merges results from both backends.
type RoutingWorkflowStateClient struct {
	memory     services_pb.WorkflowStateServiceClient
	durable    services_pb.WorkflowStateServiceClient
	hasDurable bool
}

// NewRoutingWorkflowStateClient creates a routing client. The durable parameter may be nil
// if no durable store is configured, in which case all operations use memory only.
func NewRoutingWorkflowStateClient(memory, durable services_pb.WorkflowStateServiceClient) *RoutingWorkflowStateClient {
	return &RoutingWorkflowStateClient{
		memory:     memory,
		durable:    durable,
		hasDurable: durable != nil,
	}
}

// GetWorkflowState tries the in-memory store first, then falls back to the durable store.
func (r *RoutingWorkflowStateClient) GetWorkflowState(ctx context.Context, in *services_pb.GetWorkflowStateRequest, opts ...grpc.CallOption) (*services_pb.GetWorkflowStateResponse, error) {
	resp, err := r.memory.GetWorkflowState(ctx, in, opts...)
	if err == nil {
		return resp, nil
	}

	if r.hasDurable {
		return r.durable.GetWorkflowState(ctx, in, opts...)
	}

	return nil, err
}

// SetWorkflowState tries the in-memory store first; if the workflow doesn't exist
// there and a durable store is configured, it writes to the durable store.
func (r *RoutingWorkflowStateClient) SetWorkflowState(ctx context.Context, in *services_pb.SetWorkflowStateRequest, opts ...grpc.CallOption) (*services_pb.SetWorkflowStateResponse, error) {
	// Try memory first to see if this workflow lives there
	_, err := r.memory.GetWorkflowState(ctx, &services_pb.GetWorkflowStateRequest{
		WorkflowId: in.GetWorkflowState().GetWorkflowId(),
	}, opts...)
	if err == nil {
		return r.memory.SetWorkflowState(ctx, in, opts...)
	}

	// Not in memory — try durable if available
	if r.hasDurable {
		return r.durable.SetWorkflowState(ctx, in, opts...)
	}

	// Fallback: write to memory (new workflow)
	return r.memory.SetWorkflowState(ctx, in, opts...)
}

// ListWorkflowStates merges results from both memory and durable stores.
// Memory is always queried without pagination (small set needed for routing dedup).
// The original request (with page_size/page_token) is passed to the durable store.
func (r *RoutingWorkflowStateClient) ListWorkflowStates(ctx context.Context, in *services_pb.ListWorkflowStatesRequest, opts ...grpc.CallOption) (*services_pb.ListWorkflowStatesResponse, error) {
	// Always get all memory workflows (small set) for correct dedup
	memResp, err := r.memory.ListWorkflowStates(ctx, &services_pb.ListWorkflowStatesRequest{}, opts...)
	if err != nil {
		memResp = &services_pb.ListWorkflowStatesResponse{}
	}

	if !r.hasDurable {
		return memResp, nil
	}

	// Pass original request with pagination params to durable store
	durableResp, err := r.durable.ListWorkflowStates(ctx, in, opts...)
	if err != nil {
		return memResp, nil
	}

	// Merge: memory results win for duplicate workflow IDs
	seen := make(map[string]bool, len(memResp.GetWorkflowStates()))
	for _, ws := range memResp.GetWorkflowStates() {
		seen[ws.GetWorkflowId()] = true
	}

	merged := memResp.GetWorkflowStates()
	for _, ws := range durableResp.GetWorkflowStates() {
		if !seen[ws.GetWorkflowId()] {
			merged = append(merged, ws)
		}
	}

	return &services_pb.ListWorkflowStatesResponse{
		WorkflowStates: merged,
		NextPageToken:  durableResp.GetNextPageToken(),
	}, nil
}
