// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"context"
	"fmt"
	"sync"

	"github.com/wolveflake/wolveflow/go/common/auth"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// EventStore implements services_pb.EventServiceServer with in-memory storage
type EventStore struct {
	services_pb.UnimplementedEventServiceServer
	services_pb.UnimplementedEventProcessorServer
	mu          sync.RWMutex
	events      map[string]*model_pb.Event
	eventStates map[string]*model_pb.EventState
}

// NewEventStore creates a new in-memory event store
func NewEventStore() *EventStore {
	return &EventStore{
		events:      make(map[string]*model_pb.Event),
		eventStates: make(map[string]*model_pb.EventState),
	}
}

// ProcessEvent processes an event for a workflow.
func (e *EventStore) ProcessEvent(ctx context.Context, req *services_pb.ProcessEventRequest) (*services_pb.ProcessEventResponse, error) {
	evt := req.GetEvent()
	eventState := req.GetEventState()

	if evt == nil {
		return nil, fmt.Errorf("event cannot be nil")
	}
	if eventState == nil {
		return nil, fmt.Errorf("event state cannot be nil")
	}
	if evt.EventId == "" {
		return nil, fmt.Errorf("event id cannot be empty")
	}

	// Stamp tenant on event and event state
	if tenant, err := auth.MustGetTenant(ctx); err == nil {
		evt.Tenant = tenant
		eventState.Tenant = tenant
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	e.events[evt.EventId] = evt
	e.eventStates[evt.EventId] = eventState
	return &services_pb.ProcessEventResponse{}, nil
}

func (e *EventStore) GetEventState(ctx context.Context, req *services_pb.GetEventStateRequest) (*services_pb.GetEventStateResponse, error) {
	eventId := req.GetEventId()
	if eventId == "" {
		return nil, fmt.Errorf("event id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	state, exists := e.eventStates[eventId]
	if !exists || state.GetTenant().GetOrgId() != tenant.OrgId {
		return nil, fmt.Errorf("event state not found for event id: %s", eventId)
	}
	return &services_pb.GetEventStateResponse{EventState: state}, nil
}

func (e *EventStore) GetEvent(ctx context.Context, req *services_pb.GetEventRequest) (*services_pb.GetEventResponse, error) {
	eventId := req.GetEventId()
	if eventId == "" {
		return nil, fmt.Errorf("event id cannot be empty")
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return nil, err
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	evt, exists := e.events[eventId]
	if !exists || evt.GetTenant().GetOrgId() != tenant.OrgId {
		return nil, fmt.Errorf("event not found for event id: %s", eventId)
	}
	return &services_pb.GetEventResponse{Event: evt}, nil
}

func (e *EventStore) StoreEvent(ctx context.Context, req *services_pb.StoreEventRequest) (*services_pb.StoreEventResponse, error) {
	evt := req.GetEvent()
	if evt == nil {
		return nil, fmt.Errorf("event cannot be nil")
	}
	if evt.EventId == "" {
		return nil, fmt.Errorf("event id cannot be empty")
	}

	// Stamp tenant on event
	if tenant, err := auth.MustGetTenant(ctx); err == nil {
		evt.Tenant = tenant
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	e.events[evt.EventId] = evt
	return &services_pb.StoreEventResponse{}, nil
}

func (e *EventStore) StoreEventState(ctx context.Context, req *services_pb.StoreEventStateRequest) (*services_pb.StoreEventStateResponse, error) {
	eventState := req.GetEventState()
	if eventState == nil {
		return nil, fmt.Errorf("event state cannot be nil")
	}
	if eventState.EventId == "" {
		return nil, fmt.Errorf("event id cannot be empty")
	}

	// Stamp tenant on event state
	if tenant, err := auth.MustGetTenant(ctx); err == nil {
		eventState.Tenant = tenant
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	e.eventStates[eventState.EventId] = eventState
	return &services_pb.StoreEventStateResponse{}, nil
}

// CancelProcessing cancels processing of an event that is currently in progress.
// In this in-memory implementation, it simply returns success without doing anything
// since there's no actual processing happening.
func (e *EventStore) CancelProcessing(ctx context.Context, req *services_pb.CancelProcessingRequest) (*services_pb.CancelProcessingResponse, error) {
	eventId := req.GetEventId()
	if eventId == "" {
		return nil, fmt.Errorf("event_id is required")
	}

	// In the in-memory store, we don't have actual processing to cancel.
	// Just return success.
	return &services_pb.CancelProcessingResponse{}, nil
}
