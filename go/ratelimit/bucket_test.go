// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package ratelimit

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewBucket_StartsFull(t *testing.T) {
	b := NewBucket(10, 1)
	remaining, max, rate := b.Snapshot()
	assert.InDelta(t, 10, remaining, 0.5)
	assert.Equal(t, float64(10), max)
	assert.Equal(t, float64(1), rate)
}

func TestTryConsume_Success(t *testing.T) {
	b := NewBucket(10, 1)
	allowed, remaining, retryAfter := b.TryConsume(3)
	require.True(t, allowed)
	assert.InDelta(t, 7, remaining, 0.5)
	assert.Zero(t, retryAfter)
}

func TestTryConsume_ExceedsTokens(t *testing.T) {
	b := NewBucket(5, 1)
	// Consume all tokens
	allowed, _, _ := b.TryConsume(5)
	require.True(t, allowed)

	// Try to consume more
	allowed, remaining, retryAfter := b.TryConsume(1)
	assert.False(t, allowed)
	assert.InDelta(t, 0, remaining, 0.5)
	assert.Greater(t, retryAfter, time.Duration(0))
}

func TestTryConsume_RefillsOverTime(t *testing.T) {
	b := NewBucket(10, 100) // 100 tokens per second refill
	// Drain bucket
	allowed, _, _ := b.TryConsume(10)
	require.True(t, allowed)

	// Wait for some refill
	time.Sleep(60 * time.Millisecond)

	// Should have refilled ~6 tokens (100/sec * 0.06s)
	allowed, _, _ = b.TryConsume(3)
	assert.True(t, allowed)
}

func TestTryConsume_DoesNotExceedMax(t *testing.T) {
	b := NewBucket(5, 1000) // Very fast refill
	time.Sleep(10 * time.Millisecond)

	remaining, max, _ := b.Snapshot()
	assert.Equal(t, float64(5), max)
	assert.InDelta(t, 5, remaining, 0.5) // Capped at max
}

func TestSnapshot_DoesNotMutate(t *testing.T) {
	b := NewBucket(10, 1)
	b.TryConsume(5)

	r1, _, _ := b.Snapshot()
	r2, _, _ := b.Snapshot()
	// Snapshots taken close together should be nearly identical
	assert.InDelta(t, r1, r2, 0.1)
}

func TestMemoryBucketStore_GetOrCreate(t *testing.T) {
	store := NewMemoryBucketStore()

	b1 := store.GetOrCreate("org1/wf_triggers", 100, 0.0278)
	b2 := store.GetOrCreate("org1/wf_triggers", 100, 0.0278)

	// Should return the same bucket
	assert.Same(t, b1, b2)

	// Different key should return a different bucket
	b3 := store.GetOrCreate("org2/wf_triggers", 100, 0.0278)
	assert.NotSame(t, b1, b3)
}
