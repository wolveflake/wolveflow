// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package workflow_api

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// fakeStateStore is a map-backed WorkflowStateServiceClient. Methods the
// routing client does not call panic through the nil embedded interface.
type fakeStateStore struct {
	services_pb.WorkflowStateServiceClient
	states map[string]*model_pb.WorkflowState
	order  []string
	sets   []string
	next   string
}

func newFakeStateStore(ids ...string) *fakeStateStore {
	f := &fakeStateStore{states: map[string]*model_pb.WorkflowState{}}
	for _, id := range ids {
		f.states[id] = &model_pb.WorkflowState{WorkflowId: id}
		f.order = append(f.order, id)
	}
	return f
}

func (f *fakeStateStore) GetWorkflowState(_ context.Context, in *services_pb.GetWorkflowStateRequest, _ ...grpc.CallOption) (*services_pb.GetWorkflowStateResponse, error) {
	ws, ok := f.states[in.GetWorkflowId()]
	if !ok {
		return nil, status.Error(codes.NotFound, "not found")
	}
	return &services_pb.GetWorkflowStateResponse{WorkflowState: ws}, nil
}

func (f *fakeStateStore) SetWorkflowState(_ context.Context, in *services_pb.SetWorkflowStateRequest, _ ...grpc.CallOption) (*services_pb.SetWorkflowStateResponse, error) {
	f.sets = append(f.sets, in.GetWorkflowState().GetWorkflowId())
	return &services_pb.SetWorkflowStateResponse{}, nil
}

func (f *fakeStateStore) ListWorkflowStates(_ context.Context, _ *services_pb.ListWorkflowStatesRequest, _ ...grpc.CallOption) (*services_pb.ListWorkflowStatesResponse, error) {
	resp := &services_pb.ListWorkflowStatesResponse{NextPageToken: f.next}
	for _, id := range f.order {
		resp.WorkflowStates = append(resp.WorkflowStates, f.states[id])
	}
	return resp, nil
}

func ids(states []*model_pb.WorkflowState) []string {
	out := make([]string, 0, len(states))
	for _, ws := range states {
		out = append(out, ws.GetWorkflowId())
	}
	return out
}

func TestRoutingWorkflowStateClient_Get(t *testing.T) {
	tests := []struct {
		name     string
		durable  bool
		id       string
		wantCode codes.Code
	}{
		{name: "memory hit", durable: true, id: "mem"},
		{name: "falls back to durable", durable: true, id: "dur"},
		{name: "missing everywhere", durable: true, id: "none", wantCode: codes.NotFound},
		{name: "no durable store", durable: false, id: "dur", wantCode: codes.NotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var durable services_pb.WorkflowStateServiceClient
			if tt.durable {
				durable = newFakeStateStore("dur")
			}
			r := NewRoutingWorkflowStateClient(newFakeStateStore("mem"), durable)

			resp, err := r.GetWorkflowState(context.Background(), &services_pb.GetWorkflowStateRequest{WorkflowId: tt.id})
			if tt.wantCode != codes.OK {
				assert.Equal(t, tt.wantCode, status.Code(err))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.id, resp.GetWorkflowState().GetWorkflowId())
		})
	}
}

func TestRoutingWorkflowStateClient_Set(t *testing.T) {
	tests := []struct {
		name        string
		durable     bool
		id          string
		wantMemory  []string
		wantDurable []string
	}{
		{name: "known to memory", durable: true, id: "mem", wantMemory: []string{"mem"}},
		{name: "unknown goes to durable", durable: true, id: "new", wantDurable: []string{"new"}},
		{name: "unknown without durable goes to memory", durable: false, id: "new", wantMemory: []string{"new"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			memory := newFakeStateStore("mem")
			durableFake := newFakeStateStore()
			var durable services_pb.WorkflowStateServiceClient
			if tt.durable {
				durable = durableFake
			}
			r := NewRoutingWorkflowStateClient(memory, durable)

			_, err := r.SetWorkflowState(context.Background(), &services_pb.SetWorkflowStateRequest{
				WorkflowState: &model_pb.WorkflowState{WorkflowId: tt.id},
			})
			require.NoError(t, err)
			assert.Equal(t, tt.wantMemory, memory.sets)
			assert.Equal(t, tt.wantDurable, durableFake.sets)
		})
	}
}

func TestRoutingWorkflowStateClient_List(t *testing.T) {
	memory := newFakeStateStore("a", "b")

	t.Run("no durable store", func(t *testing.T) {
		resp, err := NewRoutingWorkflowStateClient(memory, nil).ListWorkflowStates(context.Background(), &services_pb.ListWorkflowStatesRequest{})
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, ids(resp.GetWorkflowStates()))
		assert.Empty(t, resp.GetNextPageToken())
	})

	t.Run("merges durable, memory wins duplicates", func(t *testing.T) {
		durable := newFakeStateStore("b", "c")
		durable.next = "page-2"
		resp, err := NewRoutingWorkflowStateClient(memory, durable).ListWorkflowStates(context.Background(), &services_pb.ListWorkflowStatesRequest{PageSize: 10})
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b", "c"}, ids(resp.GetWorkflowStates()))
		assert.Equal(t, "page-2", resp.GetNextPageToken())
	})
}
