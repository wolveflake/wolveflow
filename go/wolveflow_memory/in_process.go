// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package wolveflow_memory

import (
	"net/http"
	"net/http/httptest"
)

// NewInProcessClient returns a copy of base whose requests to the named hosts
// are answered by the matching handler inside this process, without opening a
// connection. Requests to any other host go through base's transport, so its
// dial-time checks still apply to them.
//
// The local runtime uses it to serve built-in integration lambdas such as the
// AI Router without running them as separate servers or exposing them on a
// port. The host names need not resolve: no request for them reaches DNS.
func NewInProcessClient(base *http.Client, handlers map[string]http.Handler) *http.Client {
	next := base.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	client := *base
	client.Transport = &inProcessTransport{handlers: handlers, next: next}
	return &client
}

type inProcessTransport struct {
	handlers map[string]http.Handler
	next     http.RoundTripper
}

func (t *inProcessTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	handler, ok := t.handlers[req.URL.Host]
	if !ok {
		return t.next.RoundTrip(req)
	}
	if req.Body != nil {
		defer req.Body.Close()
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req.Clone(req.Context()))
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}
