// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package safehttp

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func withLocalNetwork(t *testing.T, allow bool) {
	t.Helper()
	SetAllowLocalNetwork(allow)
	t.Cleanup(func() { SetAllowLocalNetwork(false) })
}

func TestAllowLocalNetwork_CheckIP(t *testing.T) {
	tests := []struct {
		ip            string
		allowedLocal  bool // with SetAllowLocalNetwork(true)
		allowedStrict bool // default policy
	}{
		{"127.0.0.1", true, false},
		{"::1", true, false},
		{"10.1.2.3", true, false},
		{"192.168.1.5", true, false},
		{"172.16.0.1", true, false},
		{"fd00::1", true, false},
		{"100.64.0.1", true, false},
		{"169.254.169.254", false, false}, // cloud metadata stays blocked
		{"fe80::1", false, false},
		{"0.0.0.0", false, false},
		{"224.0.0.1", false, false},
		{"240.0.0.1", false, false},
		{"8.8.8.8", true, true},
	}
	for _, tt := range tests {
		ip := net.ParseIP(tt.ip)
		withLocalNetwork(t, false)
		assert.Equal(t, tt.allowedStrict, checkIP(ip) == nil, "default policy, %s", tt.ip)
		withLocalNetwork(t, true)
		assert.Equal(t, tt.allowedLocal, checkIP(ip) == nil, "local network allowed, %s", tt.ip)
		assert.Equal(t, tt.allowedLocal, checkIPStrict(ip) == nil, "local network allowed (strict), %s", tt.ip)
	}
}

func TestAllowLocalNetwork_CheckURLAndDial(t *testing.T) {
	t.Setenv(EnvDisableSaveCheck, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	client := NewClient(5 * time.Second)

	withLocalNetwork(t, false)
	assert.Error(t, CheckURL(context.Background(), srv.URL))
	_, err := client.Get(srv.URL)
	assert.Error(t, err)

	withLocalNetwork(t, true)
	assert.NoError(t, CheckURL(context.Background(), srv.URL))
	assert.NoError(t, CheckURL(context.Background(), "http://localhost:1/"))
	resp, err := client.Get(srv.URL)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Error(t, CheckURL(context.Background(), "http://169.254.169.254/latest/meta-data"))
}
