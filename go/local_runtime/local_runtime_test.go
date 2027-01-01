// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package local_runtime

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDemoReportsBusyPort(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer busy.Close()
	_, port, err := net.SplitHostPort(busy.Addr().String())
	require.NoError(t, err)

	stderr := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = w
	code := Demo([]string{"--http-port", port})
	os.Stderr = stderr
	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)

	assert.Equal(t, 1, code)
	assert.Equal(t, "wolveflow demo: port "+port+" is in use; try wolveflow demo --http-port 0\n", string(out))
}

func TestListenAddress(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "127.0.0.2", "::1", "localhost"} {
		addr, err := listenAddress(host, false)
		assert.NoError(t, err)
		assert.True(t, net.ParseIP(addr).IsLoopback(), host)
	}
	for _, host := range []string{"", "::", "0.0.0.0", "192.0.2.1", "service.internal"} {
		_, err := listenAddress(host, false)
		assert.ErrorContains(t, err, "--allow-unauthenticated-remote")
		addr, err := listenAddress(host, true)
		assert.NoError(t, err)
		assert.Equal(t, host, addr)
	}
}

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
