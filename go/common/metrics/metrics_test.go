// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"bufio"
	"net"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type hijackableResponseWriter struct {
	header       http.Header
	hijackCalled bool
	statusCode   int
}

func (w *hijackableResponseWriter) Header() http.Header {
	return w.header
}

func (w *hijackableResponseWriter) Write(data []byte) (int, error) {
	return len(data), nil
}

func (w *hijackableResponseWriter) WriteHeader(statusCode int) {
	w.statusCode = statusCode
}

func (w *hijackableResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.hijackCalled = true
	serverConn, clientConn := net.Pipe()
	_ = clientConn.Close()
	return serverConn, bufio.NewReadWriter(bufio.NewReader(serverConn), bufio.NewWriter(serverConn)), nil
}

func TestResponseWriterDelegatesHijack(t *testing.T) {
	base := &hijackableResponseWriter{header: http.Header{}}
	rw := &responseWriter{ResponseWriter: base, statusCode: http.StatusOK}

	conn, buf, err := rw.Hijack()
	require.NoError(t, err)
	defer conn.Close()

	assert.NotNil(t, buf)
	assert.True(t, base.hijackCalled)
}

func TestHTTPMiddlewarePreservesHijacker(t *testing.T) {
	base := &hijackableResponseWriter{header: http.Header{}}
	req, err := http.NewRequest(http.MethodGet, "/admin/grafana/api/live/ws", nil)
	require.NoError(t, err)

	handler := HTTPMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, ok := w.(http.Hijacker)
		require.True(t, ok)

		conn, _, err := h.Hijack()
		require.NoError(t, err)
		defer conn.Close()
	}))

	handler.ServeHTTP(base, req)

	assert.True(t, base.hijackCalled)
}
