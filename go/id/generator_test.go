// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package id

import (
	"testing"

	"github.com/google/uuid"
)

func TestNextGeneratorProducesValidUUIDs(t *testing.T) {
	const iterations = 10
	seen := make(map[string]struct{}, iterations)

	for i := 0; i < iterations; i++ {
		value := Next()
		if _, err := uuid.Parse(value); err != nil {
			t.Fatalf("Next() returned invalid uuid %q: %v", value, err)
		}

		if _, exists := seen[value]; exists {
			t.Fatalf("Next() returned duplicate uuid %q on iteration %d", value, i)
		}
		seen[value] = struct{}{}
	}
}
