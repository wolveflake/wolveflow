// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package wolveflow_cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeAPI is an in-memory stand-in for the /v1 routes the CLI uses. It
// records every request so tests can assert on what was sent.
type fakeAPI struct {
	t  *testing.T
	mu sync.Mutex

	requests   []recorded
	processors map[string]bool
	// statePolls counts state reads; the run reports IN_PROGRESS until the
	// count reaches pollsUntilDone.
	statePolls     int
	pollsUntilDone int
	finalStatus    string
	stepStates     map[string]stepState
	wantAuth       string

	// oauth, when set, makes the fake also act as the sign-in server.
	oauth *fakeOAuth
}

type recorded struct {
	Method string
	Path   string
	Body   map[string]any
}

func newFakeAPI(t *testing.T) (*fakeAPI, *httptest.Server) {
	f := &fakeAPI{
		t:           t,
		processors:  map[string]bool{},
		finalStatus: "COMPLETED",
		stepStates: map[string]stepState{
			"0": {StepID: 0, Status: "COMPLETED", EventID: "run-1-entry"},
			"1": {StepID: 1, Status: "COMPLETED", EventID: "ev-1"},
			"2": {StepID: 2, Status: "COMPLETED", EventID: "ev-2"},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeAPI) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	f.requests = append(f.requests, recorded{Method: r.Method, Path: r.URL.Path, Body: body})

	if f.oauth != nil && f.oauth.handle(w, r, raw, body) {
		return
	}
	if f.wantAuth != "" && r.Header.Get("Authorization") != f.wantAuth {
		http.Error(w, "Invalid or expired token", http.StatusUnauthorized)
		return
	}

	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}

	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/processors":
		id, _ := body["processor"].(map[string]any)["id"].(string)
		if f.processors[id] {
			reply(http.StatusInternalServerError, map[string]any{"code": 2, "message": "processor already exists with id: " + id})
			return
		}
		f.processors[id] = true
		reply(http.StatusOK, map[string]any{})
	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/v1/processors/"):
		reply(http.StatusOK, map[string]any{})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/configs/workflow":
		reply(http.StatusOK, map[string]any{})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/configs/workflow/refund":
		reply(http.StatusOK, map[string]any{"workflowCfg": map[string]any{
			"id": "refund",
			"steps": []map[string]any{
				{"id": 1, "name": "verify_user", "processorId": "verify_user"},
				{"id": 2, "name": "create_refund", "processorId": "create_refund"},
			},
		}})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/configs":
		reply(http.StatusOK, map[string]any{"config": map[string]any{
			"workflows": []map[string]any{{"id": "refund", "steps": []map[string]any{
				{"id": 1, "name": "verify_user"}, {"id": 2, "name": "create_refund"},
			}}},
			"processors": []map[string]any{
				{"id": "verify_user", "http": map[string]any{"lambdas": []map[string]any{{"url": "https://acme.dev/verify"}}}},
				{"id": "ai_router"},
			},
		}})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/workflows/trigger":
		if body["workflow_cfg_id"] != "refund" {
			reply(http.StatusBadRequest, map[string]any{"code": 3, "message": "workflow configuration not found for id: " + body["workflow_cfg_id"].(string)})
			return
		}
		reply(http.StatusOK, map[string]any{"workflowId": "run-1"})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/workflow/state/run-1":
		f.statePolls++
		status := "IN_PROGRESS"
		if f.statePolls > f.pollsUntilDone {
			status = f.finalStatus
		}
		reply(http.StatusOK, map[string]any{"workflowState": map[string]any{
			"workflowId": "run-1", "workflowCfgId": "refund", "status": status, "steps": f.stepStates,
		}})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/events/ev-1":
		reply(http.StatusOK, map[string]any{"event": map[string]any{"event": map[string]any{"verified": true}}})
	case r.Method == http.MethodGet && r.URL.Path == "/v1/events/ev-2":
		reply(http.StatusOK, map[string]any{"event": map[string]any{"event": map[string]any{"refund_id": "rf_2031"}}})
	default:
		reply(http.StatusNotFound, map[string]any{"code": 5, "message": "not found: " + r.URL.Path})
	}
}

func (f *fakeAPI) find(method, path string) []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recorded
	for _, r := range f.requests {
		if r.Method == method && r.Path == path {
			out = append(out, r)
		}
	}
	return out
}

// wolveflow runs the CLI against srv and returns its exit code and output.
func wolveflow(t *testing.T, srv *httptest.Server, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	// Never touch the developer's real sign-in: default to an empty file.
	credentials := filepath.Join(t.TempDir(), "credentials.json")
	getenv := func(key string) string {
		if v, ok := env[key]; ok {
			return v
		}
		switch key {
		case envURL:
			return srv.URL
		case envCredentialsFile:
			return credentials
		}
		return ""
	}
	code := run(context.Background(), args, getenv, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestAdd(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantOut    string
		wantErr    string
		wantID     string
		wantURL    string
		wantRetry  float64
		wantNoCall bool
	}{
		{
			name:    "name derived from the URL path",
			args:    []string{"add", "https://acme.dev/v1/refunds"},
			wantOut: "✓ capability 'refunds' registered -> https://acme.dev/v1/refunds\n",
			wantID:  "refunds", wantURL: "https://acme.dev/v1/refunds", wantRetry: 2,
		},
		{
			name:    "flags after the URL",
			args:    []string{"add", "https://acme.dev/refunds", "--name", "create_refund", "--retries", "5"},
			wantOut: "✓ capability 'create_refund' registered -> https://acme.dev/refunds\n",
			wantID:  "create_refund", wantURL: "https://acme.dev/refunds", wantRetry: 5,
		},
		{
			name:    "flags before the URL",
			args:    []string{"add", "--name=create_refund", "https://acme.dev/refunds"},
			wantOut: "✓ capability 'create_refund' registered -> https://acme.dev/refunds\n",
			wantID:  "create_refund", wantURL: "https://acme.dev/refunds", wantRetry: 2,
		},
		{name: "not a URL", args: []string{"add", "refunds"}, wantCode: 2, wantErr: "is not an http(s) URL", wantNoCall: true},
		{name: "wrong scheme", args: []string{"add", "ftp://acme.dev/x"}, wantCode: 2, wantErr: "is not an http(s) URL", wantNoCall: true},
		{name: "no path to name it from", args: []string{"add", "https://acme.dev"}, wantCode: 2, wantErr: "pass --name", wantNoCall: true},
		{name: "invalid name", args: []string{"add", "https://acme.dev/x", "--name", "bad id!"}, wantCode: 2, wantErr: "must use only letters", wantNoCall: true},
		{name: "negative retries", args: []string{"add", "https://acme.dev/x", "--retries", "-1"}, wantCode: 2, wantErr: "--retries must be 0 or more", wantNoCall: true},
		{name: "missing URL", args: []string{"add"}, wantCode: 2, wantErr: "expected one endpoint URL", wantNoCall: true},
		{name: "unknown flag", args: []string{"add", "https://acme.dev/x", "--nope"}, wantCode: 2, wantErr: "flag provided but not defined", wantNoCall: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api, srv := newFakeAPI(t)
			code, out, errOut := wolveflow(t, srv, nil, tt.args...)
			assert.Equal(t, tt.wantCode, code)
			assert.Equal(t, tt.wantOut, out)
			if tt.wantErr != "" {
				assert.Contains(t, errOut, tt.wantErr)
			}
			posts := api.find(http.MethodPost, "/v1/processors")
			if tt.wantNoCall {
				assert.Empty(t, posts)
				return
			}
			require.Len(t, posts, 1)
			p := posts[0].Body["processor"].(map[string]any)
			assert.Equal(t, tt.wantID, p["id"])
			httpCfg := p["http"].(map[string]any)
			assert.Equal(t, tt.wantRetry, httpCfg["max_retries"])
			assert.Equal(t, tt.wantURL, httpCfg["lambdas"].([]any)[0].(map[string]any)["url"])
		})
	}
}

func TestAddUpdatesAnExistingCapability(t *testing.T) {
	api, srv := newFakeAPI(t)
	api.processors["create_refund"] = true

	code, out, _ := wolveflow(t, srv, nil, "add", "https://acme.dev/refunds-v2", "--name", "create_refund")

	assert.Equal(t, 0, code)
	assert.Equal(t, "✓ capability 'create_refund' updated -> https://acme.dev/refunds-v2\n", out)
	puts := api.find(http.MethodPut, "/v1/processors/create_refund")
	require.Len(t, puts, 1)
	p := puts[0].Body["processor"].(map[string]any)
	assert.Equal(t, "https://acme.dev/refunds-v2", p["http"].(map[string]any)["lambdas"].([]any)[0].(map[string]any)["url"])
}

func TestBuildChain(t *testing.T) {
	tests := []struct {
		name         string
		capabilities []string
		mappings     []string
		want         []step
		wantErr      string
	}{
		{
			name:         "each step takes the previous step's output",
			capabilities: []string{"verify_user", "create_refund"},
			want: []step{
				{ID: 1, Name: "verify_user", Inputs: []int{0}, ProcessorID: "verify_user"},
				{ID: 2, Name: "create_refund", Inputs: []int{1}, ProcessorID: "create_refund"},
			},
		},
		{
			name:         "mappings from the entry and from an earlier step",
			capabilities: []string{"verify_user", "create_refund"},
			mappings:     []string{"verify_user.user=entry.user", "create_refund.order=entry.order.id", "create_refund.ok=verify_user.verified"},
			want: []step{
				{ID: 1, Name: "verify_user", Inputs: []int{0}, ProcessorID: "verify_user", InputMappings: map[string]string{"user": "entry.user"}},
				{ID: 2, Name: "create_refund", Inputs: []int{1}, ProcessorID: "create_refund", InputMappings: map[string]string{"order": "entry.order.id", "ok": "verify_user.verified"}},
			},
		},
		{
			name:         "a repeated capability gets a numbered step name",
			capabilities: []string{"shout", "shout", "shout"},
			mappings:     []string{"shout_2.text=shout.text"},
			want: []step{
				{ID: 1, Name: "shout", Inputs: []int{0}, ProcessorID: "shout"},
				{ID: 2, Name: "shout_2", Inputs: []int{1}, ProcessorID: "shout", InputMappings: map[string]string{"text": "shout.text"}},
				{ID: 3, Name: "shout_3", Inputs: []int{2}, ProcessorID: "shout"},
			},
		},
		{name: "mapping without '='", capabilities: []string{"a"}, mappings: []string{"a.text"}, wantErr: "must look like STEP.FIELD=SOURCE.PATH"},
		{name: "mapping without a field", capabilities: []string{"a"}, mappings: []string{"a=entry.text"}, wantErr: "must look like STEP.FIELD=SOURCE.PATH"},
		{name: "mapping with an empty source", capabilities: []string{"a"}, mappings: []string{"a.text="}, wantErr: "must look like STEP.FIELD=SOURCE.PATH"},
		{name: "mapping onto an unknown step", capabilities: []string{"a"}, mappings: []string{"b.text=entry.text"}, wantErr: `names step "b"`},
		{name: "mapping from an unknown source", capabilities: []string{"a", "b"}, mappings: []string{"b.text=c.text"}, wantErr: `must be "entry" or a step that runs before "b"`},
		{name: "mapping from a later step", capabilities: []string{"a", "b"}, mappings: []string{"a.text=b.text"}, wantErr: `must be "entry" or a step that runs before "a"`},
		{name: "mapping from itself", capabilities: []string{"a"}, mappings: []string{"a.text=a.text"}, wantErr: `must be "entry" or a step that runs before "a"`},
		{name: "invalid capability name", capabilities: []string{"bad id"}, wantErr: "must use only letters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := buildChain("svc", tt.capabilities, tt.mappings)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "svc", cfg.ID)
			assert.Equal(t, tt.want, cfg.Steps)
		})
	}
}

func TestChainSavesTheService(t *testing.T) {
	api, srv := newFakeAPI(t)

	code, out, _ := wolveflow(t, srv, nil, "chain", "refund", "verify_user", "create_refund", "--map", "create_refund.order=entry.order")

	assert.Equal(t, 0, code)
	assert.Equal(t, "✓ service 'refund' saved (verify_user -> create_refund)\n", out)
	posts := api.find(http.MethodPost, "/v1/configs/workflow")
	require.Len(t, posts, 1)
	cfg := posts[0].Body["workflow_cfg"].(map[string]any)
	assert.Equal(t, "refund", cfg["id"])
	steps := cfg["steps"].([]any)
	require.Len(t, steps, 2)
	second := steps[1].(map[string]any)
	assert.Equal(t, "create_refund", second["processor_id"])
	assert.Equal(t, []any{float64(1)}, second["inputs"])
	assert.Equal(t, map[string]any{"order": "entry.order"}, second["input_mappings"])
}

func TestChainUsageErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "no capabilities", args: []string{"chain", "refund"}, wantErr: "at least one capability"},
		{name: "invalid service name", args: []string{"chain", "my service", "a"}, wantErr: "service name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api, srv := newFakeAPI(t)
			code, _, errOut := wolveflow(t, srv, nil, tt.args...)
			assert.Equal(t, 2, code)
			assert.Contains(t, errOut, tt.wantErr)
			assert.Empty(t, api.find(http.MethodPost, "/v1/configs/workflow"))
		})
	}
}

func TestParseEntry(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "in.json")
	require.NoError(t, os.WriteFile(file, []byte(`{"order":"A-1","n":2}`), 0o600))

	tests := []struct {
		name    string
		input   string
		pairs   []string
		want    map[string]any
		wantErr string
	}{
		{name: "nothing given", want: map[string]any{}},
		{name: "string value", pairs: []string{"order=A-1042"}, want: map[string]any{"order": "A-1042"}},
		{name: "value containing '='", pairs: []string{"q=a=b"}, want: map[string]any{"q": "a=b"}},
		{name: "empty value", pairs: []string{"note="}, want: map[string]any{"note": ""}},
		{
			name:  "JSON-typed values",
			pairs: []string{"count=3", "ok=true", `tags=["a","b"]`, "none=null"},
			want:  map[string]any{"count": float64(3), "ok": true, "tags": []any{"a", "b"}, "none": nil},
		},
		{name: "inline JSON", input: `{"order":"A-1"}`, want: map[string]any{"order": "A-1"}},
		{name: "JSON from a file", input: "@" + file, want: map[string]any{"order": "A-1", "n": float64(2)}},
		{name: "pairs override JSON", input: `{"order":"A-1","keep":1}`, pairs: []string{"order=B-2"}, want: map[string]any{"order": "B-2", "keep": float64(1)}},
		{name: "pair without '='", pairs: []string{"order"}, wantErr: "must look like key=value"},
		{name: "pair without a key", pairs: []string{"=x"}, wantErr: "must look like key=value"},
		{name: "input is not an object", input: `[1,2]`, wantErr: "--input must be a JSON object"},
		{name: "input is not JSON", input: `{order}`, wantErr: "--input must be a JSON object"},
		{name: "input file missing", input: "@" + filepath.Join(dir, "missing.json"), wantErr: "read --input file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseEntry(tt.input, tt.pairs)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRunWaitsAndPrintsTheTrace(t *testing.T) {
	api, srv := newFakeAPI(t)
	api.pollsUntilDone = 2

	code, out, errOut := wolveflow(t, srv, nil, "run", "refund", "order=A-1042", "--timeout", "10s")

	assert.Equal(t, 0, code, errOut)
	assert.Equal(t, strings.Join([]string{
		"✓ run run-1 COMPLETED",
		`  verify_user    COMPLETED  -> {"verified":true}`,
		`  create_refund  COMPLETED  -> {"refund_id":"rf_2031"}`,
		"",
	}, "\n"), out)

	triggers := api.find(http.MethodPost, "/v1/workflows/trigger")
	require.Len(t, triggers, 1)
	assert.Equal(t, "refund", triggers[0].Body["workflow_cfg_id"])
	assert.Equal(t, map[string]any{"order": "A-1042"}, triggers[0].Body["entrypoint"])
	assert.Len(t, api.find(http.MethodGet, "/v1/workflow/state/run-1"), 3, "polls until the run is terminal")
}

func TestRunOutcomes(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		setup    func(*fakeAPI)
		wantCode int
		wantOut  []string
		wantErr  string
	}{
		{
			name: "failed step",
			args: []string{"run", "refund"},
			setup: func(f *fakeAPI) {
				f.finalStatus = "FAILED"
				f.stepStates = map[string]stepState{
					"1": {StepID: 1, Status: "COMPLETED", EventID: "ev-1"},
					"2": {StepID: 2, Status: "FAILED", EventID: "ev-missing"},
				}
			},
			wantCode: 1,
			wantOut:  []string{"✗ run run-1 FAILED", `verify_user    COMPLETED  -> {"verified":true}`, "create_refund  FAILED  (no output recorded"},
			wantErr:  "run run-1 ended FAILED",
		},
		{
			name: "a step that never started",
			args: []string{"run", "refund"},
			setup: func(f *fakeAPI) {
				f.finalStatus = "CANCELLED"
				f.stepStates = map[string]stepState{"1": {StepID: 1, Status: "COMPLETED", EventID: "ev-1"}}
			},
			wantCode: 1,
			wantOut:  []string{"✗ run run-1 CANCELLED", "create_refund  not run"},
			wantErr:  "ended CANCELLED",
		},
		{
			name:     "still running at the timeout",
			args:     []string{"run", "refund", "--timeout", "1ms"},
			setup:    func(f *fakeAPI) { f.pollsUntilDone = 1 << 30 },
			wantCode: 1,
			wantErr:  "still in progress after 1ms: check it later with `wolveflow trace run-1`",
		},
		{
			name:    "no-wait returns the run id without polling",
			args:    []string{"run", "refund", "--no-wait"},
			wantOut: []string{"run run-1 started"},
		},
		{
			name:     "unknown service",
			args:     []string{"run", "nope"},
			wantCode: 1,
			wantErr:  "service \"nope\" not found: list services with `wolveflow ls`",
		},
		{name: "missing service name", args: []string{"run"}, wantCode: 2, wantErr: "expected a service name"},
		{name: "bad input pair", args: []string{"run", "refund", "order"}, wantCode: 2, wantErr: "must look like key=value"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api, srv := newFakeAPI(t)
			if tt.setup != nil {
				tt.setup(api)
			}
			code, out, errOut := wolveflow(t, srv, nil, tt.args...)
			assert.Equal(t, tt.wantCode, code)
			for _, want := range tt.wantOut {
				assert.Contains(t, out, want)
			}
			if tt.wantErr != "" {
				assert.Contains(t, errOut, tt.wantErr)
			}
			if tt.name == "no-wait returns the run id without polling" {
				assert.Empty(t, api.find(http.MethodGet, "/v1/workflow/state/run-1"))
			}
		})
	}
}

func TestTrace(t *testing.T) {
	_, srv := newFakeAPI(t)

	code, out, _ := wolveflow(t, srv, nil, "trace", "run-1")
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "✓ run run-1 COMPLETED")
	assert.Contains(t, out, `create_refund  COMPLETED  -> {"refund_id":"rf_2031"}`)

	code, _, errOut := wolveflow(t, srv, nil, "trace", "no-such-run")
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "not found")

	code, _, errOut = wolveflow(t, srv, nil, "trace")
	assert.Equal(t, 2, code)
	assert.Contains(t, errOut, "expected one run id")
}

func TestTraceOfARunInProgress(t *testing.T) {
	api, srv := newFakeAPI(t)
	api.pollsUntilDone = 1 << 30
	api.stepStates = map[string]stepState{"1": {StepID: 1, Status: "EVENT_IN_PROGRESS"}}

	code, out, _ := wolveflow(t, srv, nil, "trace", "run-1")

	assert.Equal(t, 0, code)
	assert.Contains(t, out, "… run run-1 IN_PROGRESS")
	assert.Contains(t, out, "verify_user    EVENT_IN_PROGRESS")
	assert.Contains(t, out, "create_refund  not run")
}

func TestLs(t *testing.T) {
	_, srv := newFakeAPI(t)

	code, out, _ := wolveflow(t, srv, nil, "ls")

	assert.Equal(t, 0, code)
	assert.Equal(t, strings.Join([]string{
		"Services (1)",
		"  refund  verify_user -> create_refund",
		"Capabilities (2)",
		"  ai_router  (built-in)",
		"  verify_user  https://acme.dev/verify",
		"",
	}, "\n"), out)
}

func TestApply(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
		return p
	}
	proc := write("p.json", `{"processor":{"id":"shout","http":{"lambdas":[{"url":"http://x/shout"}],"max_retries":2}}}`)
	svc := write("s.json", `{"workflow_cfg":{"id":"quickstart","steps":[{"id":1,"name":"shout","inputs":[0],"processor_id":"shout"}]}}`)
	other := write("o.json", `{"something":"else"}`)
	broken := write("b.json", `{not json`)

	t.Run("saves processors and services as written", func(t *testing.T) {
		api, srv := newFakeAPI(t)
		code, out, _ := wolveflow(t, srv, nil, "apply", proc, svc)
		assert.Equal(t, 0, code)
		assert.Contains(t, out, "✓ capability 'shout' saved")
		assert.Contains(t, out, "✓ service 'quickstart' saved")
		posts := api.find(http.MethodPost, "/v1/processors")
		require.Len(t, posts, 1)
		assert.Equal(t, float64(2), posts[0].Body["processor"].(map[string]any)["http"].(map[string]any)["max_retries"])
		require.Len(t, api.find(http.MethodPost, "/v1/configs/workflow"), 1)
	})

	t.Run("updates a processor that already exists", func(t *testing.T) {
		api, srv := newFakeAPI(t)
		api.processors["shout"] = true
		code, _, _ := wolveflow(t, srv, nil, "apply", proc)
		assert.Equal(t, 0, code)
		assert.Len(t, api.find(http.MethodPut, "/v1/processors/shout"), 1)
	})

	errorCases := []struct {
		name     string
		args     []string
		wantCode int
		wantErr  string
	}{
		{name: "unrecognized document", args: []string{"apply", other}, wantCode: 1, wantErr: `expected a top-level "processor" or "workflow_cfg" object`},
		{name: "invalid JSON", args: []string{"apply", broken}, wantCode: 1, wantErr: "is not valid JSON"},
		{name: "missing file", args: []string{"apply", filepath.Join(dir, "nope.json")}, wantCode: 1, wantErr: "read "},
		{name: "no files", args: []string{"apply"}, wantCode: 2, wantErr: "expected one or more JSON files"},
	}
	for _, tt := range errorCases {
		t.Run(tt.name, func(t *testing.T) {
			_, srv := newFakeAPI(t)
			code, _, errOut := wolveflow(t, srv, nil, tt.args...)
			assert.Equal(t, tt.wantCode, code)
			assert.Contains(t, errOut, tt.wantErr)
		})
	}
}

func TestConnectionSettings(t *testing.T) {
	t.Run("the API key is sent as a bearer token", func(t *testing.T) {
		api, srv := newFakeAPI(t)
		api.wantAuth = "Bearer key-123"
		code, _, errOut := wolveflow(t, srv, map[string]string{envAPIKey: "key-123"}, "ls")
		assert.Equal(t, 0, code, errOut)
	})

	t.Run("a missing key explains how to set one", func(t *testing.T) {
		api, srv := newFakeAPI(t)
		api.wantAuth = "Bearer key-123"
		code, _, errOut := wolveflow(t, srv, nil, "ls")
		assert.Equal(t, 1, code)
		assert.Contains(t, errOut, "run `wolveflow login`, or set WOLVEFLOW_API_KEY to an organization API key")
	})

	t.Run("a rejected key says to check it", func(t *testing.T) {
		api, srv := newFakeAPI(t)
		api.wantAuth = "Bearer key-123"
		code, _, errOut := wolveflow(t, srv, map[string]string{envAPIKey: "wrong"}, "ls")
		assert.Equal(t, 1, code)
		assert.Contains(t, errOut, "check that WOLVEFLOW_API_KEY is a valid organization API key")
	})

	t.Run("an unreachable server names the URL and the fix", func(t *testing.T) {
		_, srv := newFakeAPI(t)
		srv.Close()
		code, _, errOut := wolveflow(t, srv, nil, "ls")
		assert.Equal(t, 1, code)
		assert.Contains(t, errOut, "cannot reach Wolveflow at "+srv.URL)
		assert.Contains(t, errOut, "WOLVEFLOW_URL")
	})

	t.Run("the --url flag overrides the environment", func(t *testing.T) {
		api, srv := newFakeAPI(t)
		var stdout, stderr bytes.Buffer
		getenv := func(key string) string {
			if key == envURL {
				return "http://127.0.0.1:1"
			}
			return ""
		}
		code := run(context.Background(), []string{"--url", srv.URL + "/", "ls"}, getenv, &stdout, &stderr)
		assert.Equal(t, 0, code, stderr.String())
		assert.Len(t, api.find(http.MethodGet, "/v1/configs"), 1, "a trailing slash on the URL is tolerated")
	})
}

func TestHelpAndUnknownCommands(t *testing.T) {
	_, srv := newFakeAPI(t)
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no arguments prints usage", args: nil, wantStdout: "Usage:"},
		{name: "help", args: []string{"help"}, wantStdout: "Usage:"},
		{name: "-h", args: []string{"-h"}, wantStdout: "Usage:"},
		{name: "unknown command", args: []string{"deploy"}, wantCode: 2, wantStderr: `unknown command "deploy"`},
		{name: "unknown global flag", args: []string{"--nope", "ls"}, wantCode: 2, wantStderr: "flag provided but not defined"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := wolveflow(t, srv, nil, tt.args...)
			assert.Equal(t, tt.wantCode, code)
			if tt.wantStdout != "" {
				assert.Contains(t, out, tt.wantStdout)
			}
			if tt.wantStderr != "" {
				assert.Contains(t, errOut, tt.wantStderr)
			}
		})
	}
}

func TestNameFromURL(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"https://acme.dev/refunds", "refunds"},
		{"https://acme.dev/v1/create-refund/", "create-refund"},
		{"http://127.0.0.1:9099/shout?x=1", "shout"},
		{"https://acme.dev", ""},
		{"https://acme.dev/", ""},
		{"https://acme.dev/a%20b", ""},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			u, err := url.Parse(tt.url)
			require.NoError(t, err)
			assert.Equal(t, tt.want, nameFromURL(u))
		})
	}
}

func TestVersion(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), args, func(string) string { return "" }, &stdout, &stderr)
		assert.Equal(t, 0, code, args)
		assert.Equal(t, "wolveflow dev\n", stdout.String(), args)
		assert.Empty(t, stderr.String(), args)
	}
}

func TestWithLegacyEnv(t *testing.T) {
	env := map[string]string{
		"WOLVE_URL":         "http://legacy:8080",
		"WOLVE_API_KEY":     "legacy-key",
		"WOLVEFLOW_API_KEY": "new-key",
		"OTHER":             "x",
	}
	getenv := withLegacyEnv(func(k string) string { return env[k] })

	assert.Equal(t, "http://legacy:8080", getenv("WOLVEFLOW_URL"), "falls back to the WOLVE_ name")
	assert.Equal(t, "new-key", getenv("WOLVEFLOW_API_KEY"), "the WOLVEFLOW_ name wins")
	assert.Equal(t, "x", getenv("OTHER"))
	assert.Empty(t, getenv("WOLVEFLOW_CREDENTIALS_FILE"))
}
