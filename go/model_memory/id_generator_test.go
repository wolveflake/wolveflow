// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import (
	"context"
	"testing"

	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

func TestIdGenerator_Next(t *testing.T) {
	gen := NewIdGeneratorStore()
	ctx := context.Background()

	resp1, err := gen.Next(ctx, &services_pb.NextIdRequest{})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
	if resp1.Id == "" {
		t.Error("Expected non-empty ID")
	}

	resp2, err := gen.Next(ctx, &services_pb.NextIdRequest{})
	if err != nil {
		t.Errorf("Expected no error, got: %v", err)
	}
	if resp2.Id == "" {
		t.Error("Expected non-empty ID")
	}

	if resp1.Id == resp2.Id {
		t.Errorf("Expected unique IDs, got duplicate: %s", resp1.Id)
	}
}

func TestIdGenerator_Concurrent(t *testing.T) {
	gen := NewIdGeneratorStore()
	ctx := context.Background()
	ids := make(chan string, 100)

	for i := 0; i < 100; i++ {
		go func() {
			resp, err := gen.Next(ctx, &services_pb.NextIdRequest{})
			if err != nil {
				t.Errorf("Expected no error, got: %v", err)
				ids <- ""
				return
			}
			ids <- resp.Id
		}()
	}

	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		id := <-ids
		if id == "" {
			t.Error("Expected non-empty ID")
		}
		if seen[id] {
			t.Errorf("Duplicate ID generated: %s", id)
		}
		seen[id] = true
	}
}
