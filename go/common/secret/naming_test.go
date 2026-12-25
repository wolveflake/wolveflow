// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package secret

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuildManagedSecretName(t *testing.T) {
	name := BuildManagedSecretName("wf", "Org_1", "processor", "my Processor")
	assert.Equal(t, "wf-org-1-processor-my-processor", name)

	long := BuildManagedSecretName("wf", strings.Repeat("abc", 40))
	assert.LessOrEqual(t, len(long), 63)
}

func TestNormalizeSecretKey(t *testing.T) {
	assert.Equal(t, "api_token", NormalizeSecretKey("api token"))
	assert.Equal(t, "value", NormalizeSecretKey("   "))

	long := NormalizeSecretKey(strings.Repeat("a", 400))
	assert.LessOrEqual(t, len(long), 253)
}
