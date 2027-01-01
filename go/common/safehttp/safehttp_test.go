// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package safehttp

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckIP_Blocked(t *testing.T) {
	cases := map[string]string{
		"loopback-v4":       "127.0.0.1",
		"loopback-v6":       "::1",
		"unspecified-v4":    "0.0.0.0",
		"unspecified-v6":    "::",
		"link-local-v4":     "169.254.169.254",
		"link-local-v6":     "fe80::1",
		"private-10":        "10.0.0.1",
		"private-172":       "172.16.0.1",
		"private-192":       "192.168.1.1",
		"unique-local-v6":   "fc00::1",
		"cgnat":             "100.64.0.1",
		"multicast-v4":      "224.0.0.1",
		"multicast-v6":      "ff00::1",
		"benchmark":         "198.18.0.1",
		"reserved-v4":       "240.0.0.1",
	}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			ip := net.ParseIP(s)
			require.NotNil(t, ip, "parse %q", s)
			err := checkIP(ip)
			assert.Error(t, err, "IP %s should be blocked", s)
		})
	}
}

func TestCheckIP_Allowed(t *testing.T) {
	cases := []string{
		"1.1.1.1",          // public
		"8.8.8.8",          // public
		"203.0.113.1",      // TEST-NET-3 (technically documentation, but we don't block)
		"2606:4700:4700::1111", // public v6
	}
	for _, s := range cases {
		t.Run(s, func(t *testing.T) {
			ip := net.ParseIP(s)
			require.NotNil(t, ip)
			assert.NoError(t, checkIP(ip))
		})
	}
}

func TestResolveAndCheck_IPLiteral_Blocked(t *testing.T) {
	_, err := resolveAndCheck(context.Background(), "127.0.0.1")
	assert.Error(t, err)
}

func TestResolveAndCheck_IPLiteral_Allowed(t *testing.T) {
	_, err := resolveAndCheck(context.Background(), "1.1.1.1")
	assert.NoError(t, err)
}

func TestResolveAndCheck_IPLiteral_IgnoresAllowlist(t *testing.T) {
	// Allowlist must not let IP literals through — it's for named hosts
	// only. An attacker could otherwise supply an allowlisted name-like
	// string that is actually an IP literal.
	t.Setenv(EnvAllowHosts, "10.0.0.1,127.0.0.1")
	_, err := resolveAndCheck(context.Background(), "127.0.0.1")
	assert.Error(t, err)
	_, err = resolveAndCheck(context.Background(), "10.0.0.1")
	assert.Error(t, err)
}

func TestIsAllowedHost(t *testing.T) {
	t.Setenv(EnvAllowHosts, "chatgpt, Slack ,telegram")
	assert.True(t, isAllowedHost("chatgpt"))
	assert.True(t, isAllowedHost("CHATGPT"))
	assert.True(t, isAllowedHost("slack"))
	assert.True(t, isAllowedHost("telegram"))
	assert.False(t, isAllowedHost("evil"))
	assert.False(t, isAllowedHost(""))
}

func TestIsAllowedHost_Unset(t *testing.T) {
	t.Setenv(EnvAllowHosts, "")
	assert.False(t, isAllowedHost("chatgpt"))
}

func TestCheckURL(t *testing.T) {
	cases := []struct {
		raw     string
		wantErr bool
	}{
		{"http://example.com", false},
		{"https://example.com", false},
		{"ftp://example.com", true},
		{"file:///etc/passwd", true},
		{"gopher://example.com", true},
		{"http://", true},
	}
	for _, c := range cases {
		t.Run(c.raw, func(t *testing.T) {
			u, _ := url.Parse(c.raw)
			err := checkURL(u)
			if c.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestCheckRedirect_TooManyHops(t *testing.T) {
	via := make([]*http.Request, 10)
	for i := range via {
		via[i] = &http.Request{}
	}
	err := checkRedirect(&http.Request{URL: &url.URL{Scheme: "http", Host: "example.com"}}, via)
	assert.Error(t, err)
}

func TestClient_BlocksLoopback(t *testing.T) {
	// httptest.NewServer binds on 127.0.0.1; the safehttp client must
	// refuse to reach it.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewClient(2 * time.Second)
	resp, err := client.Get(srv.URL)
	if resp != nil {
		resp.Body.Close()
	}
	require.Error(t, err)
	assert.True(t, strings.Contains(err.Error(), "loopback") || strings.Contains(err.Error(), "disallowed"),
		"expected loopback rejection, got %v", err)
}

func TestClient_BlocksMetadataIP(t *testing.T) {
	client := NewClient(2 * time.Second)
	resp, err := client.Get("http://169.254.169.254/latest/meta-data/")
	if resp != nil {
		resp.Body.Close()
	}
	require.Error(t, err)
	assert.Contains(t, err.Error(), "link-local")
}

func TestCheckRedirect_RejectsLocationScheme(t *testing.T) {
	err := checkRedirect(&http.Request{URL: &url.URL{Scheme: "file", Host: "example.com"}}, nil)
	assert.Error(t, err)
}

func TestDemoHostDoesNotEnablePrivateNetwork(t *testing.T) {
	t.Setenv(EnvDisableSaveCheck, "")
	EnableDemoHost()
	t.Cleanup(func() { demoEnabled.Store(false) })
	ctx := context.Background()
	require.NoError(t, CheckURL(ctx, "http://triage.invalid/ticket"))
	for _, raw := range []string{"http://127.0.0.1/ticket", "http://triage.invalid@192.168.1.1/ticket", "http://169.254.169.254/"} {
		require.Error(t, CheckURL(ctx, raw))
	}
}
