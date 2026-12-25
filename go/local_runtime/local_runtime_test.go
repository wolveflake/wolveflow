// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package local_runtime

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLoopbackAddr(t *testing.T) {
	tests := map[string]string{
		"127.0.0.1:8080":   "127.0.0.1:8080",
		"0.0.0.0:8080":     "127.0.0.1:8080",
		"[::]:8080":        "127.0.0.1:8080",
		":8080":            "127.0.0.1:8080",
		"192.168.1.5:8080": "192.168.1.5:8080",
		"[::1]:8080":       "[::1]:8080",
	}
	for in, want := range tests {
		assert.Equal(t, want, loopbackAddr(in), in)
	}
}

func TestLocalRuntimeConfigHandler(t *testing.T) {
	rec := httptest.NewRecorder()
	localRuntimeConfigHandler(rec, httptest.NewRequest(http.MethodGet, "/runtime-config.js", nil))

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	body := rec.Body.String()
	assert.Contains(t, body, `"localMode":true`)
	assert.NotContains(t, body, "clerk", "local mode must not configure sign-in")
	assert.NotContains(t, body, "umami", "local mode must not configure analytics")
}
