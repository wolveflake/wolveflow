// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package web

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalOnlyMiddleware(t *testing.T) {
	loopback := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8080}
	lan := &net.TCPAddr{IP: net.ParseIP("192.168.1.5"), Port: 8080}

	tests := []struct {
		name    string
		method  string
		path    string
		host    string
		local   net.Addr
		headers map[string]string
		want    int
	}{
		{name: "agent write, no browser headers", method: http.MethodPost, path: "/v1/workflows/trigger", host: "127.0.0.1:8080", local: loopback, want: http.StatusOK},
		{name: "localhost host name", method: http.MethodPost, path: "/mcp", host: "localhost:8080", local: loopback, want: http.StatusOK},
		{name: "ipv6 loopback host", method: http.MethodGet, path: "/v1/configs", host: "[::1]:8080", local: loopback, want: http.StatusOK},
		{name: "same-origin browser write", method: http.MethodPost, path: "/v1/processors", host: "127.0.0.1:8080", local: loopback,
			headers: map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://127.0.0.1:8080"}, want: http.StatusOK},
		{name: "cross-site browser write", method: http.MethodPost, path: "/v1/processors", host: "127.0.0.1:8080", local: loopback,
			headers: map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}, want: http.StatusForbidden},
		{name: "cross-origin write, Origin only", method: http.MethodPost, path: "/v1/processors", host: "127.0.0.1:8080", local: loopback,
			headers: map[string]string{"Origin": "https://evil.example"}, want: http.StatusForbidden},
		{name: "trusted dev origin", method: http.MethodPost, path: "/v1/processors", host: "127.0.0.1:8080", local: loopback,
			headers: map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "http://localhost:5173"}, want: http.StatusOK},
		{name: "dns rebinding read", method: http.MethodGet, path: "/v1/secrets", host: "evil.example:8080", local: loopback, want: http.StatusForbidden},
		{name: "dns rebinding write", method: http.MethodPost, path: "/mcp", host: "evil.example:8080", local: loopback,
			headers: map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://evil.example:8080"}, want: http.StatusForbidden},
		{name: "tunnelled webhook", method: http.MethodPost, path: "/v1/hooks/local/slack/events", host: "abc.ngrok.app", local: loopback, want: http.StatusOK},
		{name: "lan interface with lan host", method: http.MethodGet, path: "/v1/configs", host: "192.168.1.5:8080", local: lan, want: http.StatusOK},
	}

	mw, err := LocalOnlyMiddleware(LocalOnlyParams{
		TrustedOrigins:     []string{"http://localhost:5173"},
		PublicPathPrefixes: []string{"/v1/hooks/"},
	})
	require.NoError(t, err)
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Host = tt.host
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, tt.local))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assert.Equal(t, tt.want, rec.Code)
		})
	}
}

func TestLocalOnlyMiddlewareRejectsBadTrustedOrigin(t *testing.T) {
	_, err := LocalOnlyMiddleware(LocalOnlyParams{TrustedOrigins: []string{"not a url"}})
	assert.Error(t, err)
}
