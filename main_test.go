// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"runtime/debug"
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

func TestBuildVersion(t *testing.T) {
	tests := []struct {
		name   string
		linked string
		module string
		noInfo bool
		want   string
	}{
		{name: "release build keeps the linked version", linked: "v0.2.0", module: "v0.1.0", want: "v0.2.0"},
		{name: "go install uses the module version", linked: "dev", module: "v0.2.1", want: "v0.2.1"},
		{name: "local build without a module version", linked: "dev", module: "(devel)", want: "dev"},
		{name: "empty module version", linked: "dev", want: "dev"},
		{name: "no build info", linked: "dev", noInfo: true, want: "dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildVersion(tt.linked, func() (*debug.BuildInfo, bool) {
				if tt.noInfo {
					return nil, false
				}
				return &debug.BuildInfo{Main: debug.Module{Version: tt.module}}, true
			})
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestDemoFlags(t *testing.T) {
	assert.Equal(t, 0, run([]string{"demo", "--help"}))
	assert.Equal(t, 2, run([]string{"demo", "--allow-local-network"}))
	assert.Equal(t, 2, run([]string{"demo", "unexpected"}))
}
