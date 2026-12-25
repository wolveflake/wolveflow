// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package integrations

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetLambdaTargets(t *testing.T) {
	original := Get("ai_router").LambdaTarget
	t.Cleanup(func() { require.NoError(t, SetLambdaTargets(map[string]string{"ai_router": original})) })

	require.NoError(t, SetLambdaTargets(map[string]string{"ai_router": " http://localhost:9080/v1/ai_router/lambda "}))
	assert.Equal(t, "http://localhost:9080/v1/ai_router/lambda", Get("ai_router").LambdaTarget)
}

func TestSetLambdaTargetsRejectsInvalidInputAtomically(t *testing.T) {
	tests := map[string]map[string]string{
		"unknown integration": {"ai_router": "http://localhost:1/x", "no_such_integration": "http://localhost:2/x"},
		"empty url":           {"ai_router": "http://localhost:1/x", "slack": "  "},
	}
	for name, targets := range tests {
		t.Run(name, func(t *testing.T) {
			before := Get("ai_router").LambdaTarget
			assert.Error(t, SetLambdaTargets(targets))
			assert.Equal(t, before, Get("ai_router").LambdaTarget, "no override may be applied when any entry is invalid")
		})
	}
}

// TestOpenSourceRegistryHoldsOnlyAIRouter guards the open-source edition: its
// runtime can call no connector but the in-process AI Router, so the public
// registry must not list any other.
func TestOpenSourceRegistryHoldsOnlyAIRouter(t *testing.T) {
	assert.Equal(t, []string{"ai_router"}, Names())
}

func TestRegisterRejectsDuplicatesAndUnnamed(t *testing.T) {
	assert.Panics(t, func() { Register(&Definition{Name: "ai_router"}) })
	assert.Panics(t, func() { Register(&Definition{}) })
	assert.Panics(t, func() { Register(nil) })
}
