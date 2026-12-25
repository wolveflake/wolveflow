// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package wolveflow_memory

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/server"
	"github.com/wolveflake/wolveflow/go/secret_manager"
	"github.com/wolveflake/wolveflow/go/triggers"
)

// Distinct canary per path a credential can take into the system.
const (
	canaryStored      = "CANARY_STORED_7f3a"      // stored via the secrets API, referenced by a processor
	canaryProcessor   = "CANARY_PROCINLINE_9b1c"  // inline text secret on a standalone processor
	canaryStep        = "CANARY_WFINLINE_4d2e"    // inline text secret on a processor inside a workflow step
	canaryNested      = "CANARY_NESTED_1a2b"      // inline text secret inside an inline sub-workflow
	canaryTrigger     = "CANARY_TRIGGER_5e6f"     // webhook trigger signing secret
	canaryTriggerStep = "CANARY_TRIGGERSTEP_3c4d" // inline secret in a trigger's inline workflow
)

var canaryPattern = regexp.MustCompile(`CANARY_[A-Z]+_[0-9a-f]{4}`)

// TestSecretsNeverReturnedByReadAPIs plants a secret in every place one can be
// configured, runs a workflow that uses them, and checks that the lambdas
// receive the resolved values while no read API returns any of them.
func TestSecretsNeverReturnedByReadAPIs(t *testing.T) {
	ctx, cancel := context.WithTimeout(auth.TestContext("test-org", "test-user"), 30*time.Second)
	defer cancel()

	var (
		mu       sync.Mutex
		received bytes.Buffer
	)
	lambda := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		received.Write(body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`)) // never echoes its input
	}))
	defer lambda.Close()

	srv, err := server.NewCompositeServer(ctx, server.Params{Id: "test-secret-leak"})
	require.NoError(t, err)
	defer srv.Stop()
	svc, err := NewWolveflowMemoryService(ctx, WolveflowMemoryServiceParams{
		Server:                         srv,
		HTTPClient:                     http.DefaultClient,
		AllowUnverifiedIdentityHeaders: true,
		SecretService:                  secret_manager.NewLocalSecretService(),
		Triggers:                       triggers.TriggerServiceParams{},
	})
	require.NoError(t, err)
	defer svc.Close()
	go srv.Serve()
	time.Sleep(200 * time.Millisecond)

	base := "http://" + srv.HttpAddrPort()
	call := func(method, path, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(method, base+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("wolveflow-x-org-id", "test-org")
		req.Header.Set("wolveflow-x-user-id", "test-user")
		req.Header.Set("wolveflow-x-org-role", "admin")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(out)
	}
	mustCall := func(method, path, body string) string {
		t.Helper()
		code, out := call(method, path, body)
		require.Equal(t, http.StatusOK, code, "%s %s: %s", method, path, out)
		return out
	}

	httpProc := func(id, secrets string) string {
		return fmt.Sprintf(`{"id":%q,"http":{"lambdas":[{"url":%q}]},"secret_configuration_values":{%s}}`, id, lambda.URL, secrets)
	}

	mustCall("POST", "/v1/secrets/upsert", fmt.Sprintf(`{"name":"canary","key":"token","value":%q}`, canaryStored))
	mustCall("POST", "/v1/processors", fmt.Sprintf(`{"processor":%s}`, httpProc("p1",
		fmt.Sprintf(`"api_key":{"text":%q},"ref_token":{"k8s_secret_ref":{"name":"canary","key":"token"}}`, canaryProcessor))))
	mustCall("POST", "/v1/configs/workflow", fmt.Sprintf(`{"workflow_cfg":{"id":"wf","name":"wf","steps":[
		{"id":1,"name":"by_ref","inputs":[0],"processor_id":"p1"},
		{"id":2,"name":"inline","inputs":[1],"processor":%s},
		{"id":3,"name":"sub","inputs":[2],"processor":%s,"workflow_cfg":{"id":"sub","name":"sub","steps":[
			{"id":1,"name":"nested","inputs":[0],"processor":%s}]}}]}}`,
		httpProc("p2", fmt.Sprintf(`"wf_key":{"text":%q}`, canaryStep)),
		httpProc("p3", ""),
		httpProc("p4", fmt.Sprintf(`"nested_key":{"text":%q}`, canaryNested))))
	triggerOut := mustCall("POST", "/v1/triggers", fmt.Sprintf(`{"trigger":{"name":"hook","type":"TRIGGER_TYPE_WEBHOOK",
		"webhook_config":{"webhook_type":"generic","url_path":"/canary","secret":{"text":%q}},
		"workflow_cfg":{"id":"twf","name":"twf","steps":[{"id":1,"name":"t","inputs":[0],"processor":%s}]}}}`,
		canaryTrigger, httpProc("p5", fmt.Sprintf(`"t_key":{"text":%q}`, canaryTriggerStep))))
	triggerID := regexp.MustCompile(`"triggerId":"([^"]+)"`).FindStringSubmatch(triggerOut)
	require.Len(t, triggerID, 2, triggerOut)

	runOut := mustCall("POST", "/v1/workflows/trigger", `{"workflow_cfg_id":"wf","entrypoint":{"note":"public"}}`)
	runID := regexp.MustCompile(`"workflowId":"([^"]+)"`).FindStringSubmatch(runOut)
	require.Len(t, runID, 2, runOut)

	require.Eventually(t, func() bool {
		_, out := call("GET", "/v1/workflows/"+runID[1], "")
		return strings.Contains(out, `"status":"COMPLETED"`) && strings.Contains(out, `"workflowCfgId":"wf"`)
	}, 15*time.Second, 100*time.Millisecond, "run did not complete")
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Contains(received.String(), canaryNested)
	}, 5*time.Second, 50*time.Millisecond, "nested sub-workflow step was not called")

	// The run must work: every secret it uses reaches its lambda resolved.
	mu.Lock()
	got := received.String()
	mu.Unlock()
	for _, c := range []string{canaryStored, canaryProcessor, canaryStep, canaryNested} {
		assert.Contains(t, got, c, "lambda did not receive resolved secret %s", c)
	}

	// No read API may return any secret value.
	paths := []string{
		"/v1/processors", "/v1/processors/p1",
		"/v1/configs", "/v1/configs/workflow/wf",
		"/v1/triggers", "/v1/triggers/" + triggerID[1],
		"/v1/secrets",
		"/v1/workflows", "/v1/workflows/" + runID[1],
		"/v1/workflow/state/" + runID[1],
	}
	_, state := call("GET", "/v1/workflow/state/"+runID[1], "")
	for _, m := range regexp.MustCompile(`"eventId":"([^"]+)"`).FindAllStringSubmatch(state, -1) {
		paths = append(paths, "/v1/events/"+m[1])
	}
	require.Greater(t, len(paths), 10, "expected event IDs in the run state")
	for _, p := range paths {
		_, out := call("GET", p, "")
		assert.Empty(t, canaryPattern.FindAllString(out, -1), "GET %s returned a secret value", p)
	}
}
