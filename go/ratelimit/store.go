// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package ratelimit

import "sync"

// BucketStore manages token buckets keyed by a composite key (e.g. "orgId/resource").
type BucketStore interface {
	GetOrCreate(key string, maxTokens, refillPerSec float64) *Bucket
}

// MemoryBucketStore is an in-memory BucketStore backed by sync.Map.
type MemoryBucketStore struct {
	buckets sync.Map // key -> *Bucket
}

// NewMemoryBucketStore creates a new in-memory bucket store.
func NewMemoryBucketStore() *MemoryBucketStore {
	return &MemoryBucketStore{}
}

// GetOrCreate returns an existing bucket or creates a new one with the given parameters.
// If a bucket already exists for the key, the existing bucket is returned (parameters are not updated).
func (s *MemoryBucketStore) GetOrCreate(key string, maxTokens, refillPerSec float64) *Bucket {
	if v, ok := s.buckets.Load(key); ok {
		return v.(*Bucket)
	}
	bucket := NewBucket(maxTokens, refillPerSec)
	actual, _ := s.buckets.LoadOrStore(key, bucket)
	return actual.(*Bucket)
}
