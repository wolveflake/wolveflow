// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRunDispatchesClientCommands(t *testing.T) {
	// version and help are client commands; they must not start the runtime.
	assert.Equal(t, 0, run([]string{"version"}))
	assert.Equal(t, 0, run([]string{"help"}))
	assert.Equal(t, 2, run([]string{"no-such-command"}))
}

func TestRunServeRejectsBadFlags(t *testing.T) {
	// serve goes to the runtime, whose flag errors return 2 before anything starts.
	assert.Equal(t, 2, run([]string{"serve", "--no-such-flag"}))
	assert.Equal(t, 2, run([]string{"serve", "extra-argument"}))
	assert.Equal(t, 0, run([]string{"serve", "--help"}))
	assert.Equal(t, 2, run([]string{"serve", "--host", "0.0.0.0", "--allow-local-network"}))
}
