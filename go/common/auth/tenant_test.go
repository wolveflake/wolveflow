// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWolveflowHeaderMatcherRejectsReservedIdentityHeaders(t *testing.T) {
	tests := []string{
		HeaderOrgID,
		HeaderUserID,
		HeaderOrgRole,
		"Wolveflow-X-Org-Id",
		"wolveflow-x-future-identity",
	}

	for _, header := range tests {
		t.Run(header, func(t *testing.T) {
			mapped, ok := WolveflowHeaderMatcher(header)
			assert.False(t, ok)
			assert.Empty(t, mapped)
		})
	}
}

func TestWolveflowHeaderMatcherAllowsStandardGatewayHeaders(t *testing.T) {
	mapped, ok := WolveflowHeaderMatcher("Authorization")
	assert.True(t, ok)
	assert.Equal(t, "authorization", mapped)
}

func TestUnverifiedIdentityHeaderMatcherAllowsIdentityHeaders(t *testing.T) {
	t.Parallel()

	got, ok := UnverifiedIdentityHeaderMatcher("Wolveflow-X-Org-Id")
	assert.True(t, ok)
	assert.Equal(t, HeaderOrgID, got)
}
