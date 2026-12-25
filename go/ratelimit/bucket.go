// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package ratelimit

import (
	"math"
	"sync"
	"time"
)

// Bucket implements a lazy-refill token bucket.
// Tokens are refilled based on elapsed time when accessed, not via a background goroutine.
type Bucket struct {
	mu           sync.Mutex
	tokens       float64
	maxTokens    float64
	refillPerSec float64
	lastRefill   time.Time
}

// NewBucket creates a new token bucket that starts full.
func NewBucket(maxTokens, refillPerSec float64) *Bucket {
	return &Bucket{
		tokens:       maxTokens,
		maxTokens:    maxTokens,
		refillPerSec: refillPerSec,
		lastRefill:   time.Now(),
	}
}

// TryConsume attempts to consume n tokens from the bucket.
// Returns whether the operation was allowed, the remaining tokens, and
// a retry-after duration (non-zero only when not allowed).
func (b *Bucket) TryConsume(n float64) (allowed bool, remaining float64, retryAfter time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.refill()

	if b.tokens >= n {
		b.tokens -= n
		return true, b.tokens, 0
	}

	// Not enough tokens — calculate when they'll be available
	deficit := n - b.tokens
	if b.refillPerSec > 0 {
		retryAfter = time.Duration(math.Ceil(deficit/b.refillPerSec*1000)) * time.Millisecond
	}
	return false, b.tokens, retryAfter
}

// Snapshot returns the projected current token count, max, and rate without mutation.
// Safe for concurrent use — used by GetUsage.
func (b *Bucket) Snapshot() (remaining, max, rate float64) {
	b.mu.Lock()
	defer b.mu.Unlock()

	elapsed := time.Since(b.lastRefill).Seconds()
	projected := b.tokens + elapsed*b.refillPerSec
	if projected > b.maxTokens {
		projected = b.maxTokens
	}
	return projected, b.maxTokens, b.refillPerSec
}

// refill adds tokens based on elapsed time. Must be called under lock.
func (b *Bucket) refill() {
	now := time.Now()
	elapsed := now.Sub(b.lastRefill).Seconds()
	if elapsed <= 0 {
		return
	}

	b.tokens += elapsed * b.refillPerSec
	if b.tokens > b.maxTokens {
		b.tokens = b.maxTokens
	}
	b.lastRefill = now
}
