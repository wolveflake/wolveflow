// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"strings"
	"testing"

	"github.com/wolveflake/wolveflow/go/common/auth"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

func TestEvent_ProcessEvent(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	evt := &model_pb.Event{EventId: "event1"}
	state := &model_pb.EventState{}

	_, err := e.ProcessEvent(ctx, &services_pb.ProcessEventRequest{Event: evt, EventState: state})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
}

func TestEvent_ProcessEvent_NilEvent(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	state := &model_pb.EventState{}
	_, err := e.ProcessEvent(ctx, &services_pb.ProcessEventRequest{Event: nil, EventState: state})
	if err == nil {
		t.Error("Expected error for nil event")
	}
	if !strings.Contains(err.Error(), "event cannot be nil") {
		t.Errorf("Expected error message about nil event, got: %v", err)
	}
}

func TestEvent_ProcessEvent_NilState(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	evt := &model_pb.Event{EventId: "event1"}
	_, err := e.ProcessEvent(ctx, &services_pb.ProcessEventRequest{Event: evt, EventState: nil})
	if err == nil {
		t.Error("Expected error for nil event state")
	}
	if !strings.Contains(err.Error(), "event state cannot be nil") {
		t.Errorf("Expected error message about nil event state, got: %v", err)
	}
}

func TestEvent_ProcessEvent_EmptyId(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	evt := &model_pb.Event{EventId: ""}
	state := &model_pb.EventState{}
	_, err := e.ProcessEvent(ctx, &services_pb.ProcessEventRequest{Event: evt, EventState: state})
	if err == nil {
		t.Error("Expected error for empty event id")
	}
	if !strings.Contains(err.Error(), "event id cannot be empty") {
		t.Errorf("Expected error message about empty event id, got: %v", err)
	}
}

func TestEvent_GetEvent(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	evt := &model_pb.Event{EventId: "event1"}
	state := &model_pb.EventState{}
	e.ProcessEvent(ctx, &services_pb.ProcessEventRequest{Event: evt, EventState: state})

	resp, err := e.GetEvent(ctx, &services_pb.GetEventRequest{EventId: "event1"})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
	if resp.Event.EventId != "event1" {
		t.Errorf("Expected event id 'event1', got: %s", resp.Event.EventId)
	}
}

func TestEvent_GetEvent_NotFound(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := e.GetEvent(ctx, &services_pb.GetEventRequest{EventId: "nonexistent"})
	if err == nil {
		t.Error("Expected error for non-existent event")
	}
	if !strings.Contains(err.Error(), "event not found") {
		t.Errorf("Expected error message about event not found, got: %v", err)
	}
}

func TestEvent_GetEvent_EmptyId(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := e.GetEvent(ctx, &services_pb.GetEventRequest{EventId: ""})
	if err == nil {
		t.Error("Expected error for empty event id")
	}
	if !strings.Contains(err.Error(), "event id cannot be empty") {
		t.Errorf("Expected error message about empty event id, got: %v", err)
	}
}

func TestEvent_GetEventState(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	evt := &model_pb.Event{EventId: "event1"}
	state := &model_pb.EventState{}
	e.ProcessEvent(ctx, &services_pb.ProcessEventRequest{Event: evt, EventState: state})

	resp, err := e.GetEventState(ctx, &services_pb.GetEventStateRequest{EventId: "event1"})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
	if resp.EventState == nil {
		t.Error("Expected non-nil event state")
	}
}

func TestEvent_GetEventState_NotFound(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := e.GetEventState(ctx, &services_pb.GetEventStateRequest{EventId: "nonexistent"})
	if err == nil {
		t.Error("Expected error for non-existent event state")
	}
	if !strings.Contains(err.Error(), "event state not found") {
		t.Errorf("Expected error message about event state not found, got: %v", err)
	}
}

func TestEvent_GetEventState_EmptyId(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := e.GetEventState(ctx, &services_pb.GetEventStateRequest{EventId: ""})
	if err == nil {
		t.Error("Expected error for empty event id")
	}
	if !strings.Contains(err.Error(), "event id cannot be empty") {
		t.Errorf("Expected error message about empty event id, got: %v", err)
	}
}

func TestEvent_StoreEventState(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	state := &model_pb.EventState{EventId: "event1", WorkflowId: "workflow1"}
	_, err := e.StoreEventState(ctx, &services_pb.StoreEventStateRequest{EventState: state})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}

	// Verify the state was stored
	resp, err := e.GetEventState(ctx, &services_pb.GetEventStateRequest{EventId: "event1"})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
	if resp.EventState.EventId != "event1" {
		t.Errorf("Expected event id 'event1', got: %s", resp.EventState.EventId)
	}
	if resp.EventState.WorkflowId != "workflow1" {
		t.Errorf("Expected workflow id 'workflow1', got: %s", resp.EventState.WorkflowId)
	}
}

func TestEvent_StoreEventState_NilState(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	_, err := e.StoreEventState(ctx, &services_pb.StoreEventStateRequest{EventState: nil})
	if err == nil {
		t.Error("Expected error for nil event state")
	}
	if !strings.Contains(err.Error(), "event state cannot be nil") {
		t.Errorf("Expected error message about nil event state, got: %v", err)
	}
}

func TestEvent_StoreEventState_EmptyId(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	state := &model_pb.EventState{EventId: ""}
	_, err := e.StoreEventState(ctx, &services_pb.StoreEventStateRequest{EventState: state})
	if err == nil {
		t.Error("Expected error for empty event id")
	}
	if !strings.Contains(err.Error(), "event id cannot be empty") {
		t.Errorf("Expected error message about empty event id, got: %v", err)
	}
}

func TestEvent_StoreEventState_Update(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")

	// Store initial state
	state1 := &model_pb.EventState{EventId: "event1", WorkflowId: "workflow1", Mtime: 100}
	_, err := e.StoreEventState(ctx, &services_pb.StoreEventStateRequest{EventState: state1})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}

	// Update the state
	state2 := &model_pb.EventState{EventId: "event1", WorkflowId: "workflow1", Mtime: 200}
	_, err = e.StoreEventState(ctx, &services_pb.StoreEventStateRequest{EventState: state2})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}

	// Verify the state was updated
	resp, err := e.GetEventState(ctx, &services_pb.GetEventStateRequest{EventId: "event1"})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
	if resp.EventState.Mtime != 200 {
		t.Errorf("Expected mtime 200, got: %d", resp.EventState.Mtime)
	}
}

func TestEvent_Concurrent(t *testing.T) {
	e := NewEventStore()
	ctx := auth.TestContext("test-org", "test-user")
	done := make(chan bool)

	for i := 0; i < 10; i++ {
		go func(idx int) {
			evt := &model_pb.Event{EventId: string(rune('a' + idx))}
			state := &model_pb.EventState{}
			if _, err := e.ProcessEvent(ctx, &services_pb.ProcessEventRequest{Event: evt, EventState: state}); err != nil {
				t.Errorf("Failed to process event: %v", err)
			}
			done <- true
		}(i)
	}

	for i := 0; i < 10; i++ {
		<-done
	}

	for i := 0; i < 10; i++ {
		id := string(rune('a' + i))
		if _, err := e.GetEvent(ctx, &services_pb.GetEventRequest{EventId: id}); err != nil {
			t.Errorf("Failed to get event %s: %v", id, err)
		}
		if _, err := e.GetEventState(ctx, &services_pb.GetEventStateRequest{EventId: id}); err != nil {
			t.Errorf("Failed to get event state %s: %v", id, err)
		}
	}
}
