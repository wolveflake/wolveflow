// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package wolveflow_memory

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingTransport struct{ hosts []string }

func (r *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.hosts = append(r.hosts, req.URL.Host)
	return nil, errors.New("blocked by the base transport")
}

func TestInProcessClient(t *testing.T) {
	base := &recordingTransport{}
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"path":"` + r.URL.Path + `","body":` + string(body) + `}`))
	})
	client := NewInProcessClient(&http.Client{Transport: base, Timeout: time.Second},
		map[string]http.Handler{"router.in-process": echo})

	// A served host is answered in-process; the name never needs to resolve.
	resp, err := client.Post("http://router.in-process/v1/lambda", "application/json", strings.NewReader(`{"a":1}`))
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.JSONEq(t, `{"path":"/v1/lambda","body":{"a":1}}`, string(body))
	assert.Empty(t, base.hosts, "served hosts must not reach the base transport")

	// Every other host still goes through the base transport and its checks.
	_, err = client.Get("http://127.0.0.1:9/")
	assert.ErrorContains(t, err, "blocked by the base transport")
	assert.Equal(t, []string{"127.0.0.1:9"}, base.hosts)
	assert.Equal(t, time.Second, client.Timeout, "the base client's settings are kept")
}
