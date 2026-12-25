// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testOAuthConfig() OAuthConfig {
	return OAuthConfig{
		ResourceURL:            "https://wolveflake.example/mcp",
		ResourceMetadataURL:    "https://wolveflake.example/.well-known/oauth-protected-resource/mcp",
		AuthorizationServerURL: "https://auth.example",
		DocumentationURL:       "https://wolveflake.example/guides/mcp",
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestHandlerChallengesUnauthenticatedMCPRequest(t *testing.T) {
	service := NewService("http://frontend.invalid", testOAuthConfig())
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	rec := httptest.NewRecorder()

	service.Handler().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t,
		`Bearer resource_metadata="https://wolveflake.example/.well-known/oauth-protected-resource/mcp", scope="openid user:org:read"`,
		rec.Header().Get("WWW-Authenticate"),
	)
}

func TestProtectedResourceMetadataHandler(t *testing.T) {
	service := NewService("http://frontend.invalid", testOAuthConfig())
	req := httptest.NewRequest(http.MethodGet, "/.well-known/oauth-protected-resource/mcp", nil)
	rec := httptest.NewRecorder()

	service.ProtectedResourceMetadataHandler().ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"))
	assert.JSONEq(t, `{
      "resource":"https://wolveflake.example/mcp",
      "authorization_servers":["https://auth.example"],
      "scopes_supported":["openid","user:org:read"],
      "bearer_methods_supported":["header"],
      "resource_name":"Wolveflake MCP",
      "resource_documentation":"https://wolveflake.example/guides/mcp"
    }`, rec.Body.String())
}

func TestVerifyBearerTokenUsesGatewayIdentity(t *testing.T) {
	expiresAt := time.Now().Add(time.Hour).Unix()
	service := NewService("http://frontend.test", testOAuthConfig())
	service.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v1/auth/identity", r.URL.Path)
		assert.Equal(t, "Bearer oauth-token", r.Header.Get("Authorization"))
		body := `{"user_id":"user_1","org_id":"org_1","org_role":"admin","scopes":["openid","user:org:read"],"expires_at":` + strconv.FormatInt(expiresAt, 10) + `}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}

	info, err := service.verifyBearerToken(context.Background(), "oauth-token", nil)
	require.NoError(t, err)
	assert.Equal(t, "user_1", info.UserID)
	assert.Equal(t, []string{"openid", "user:org:read"}, info.Scopes)
	assert.Equal(t, expiresAt, info.Expiration.Unix())
	assert.Equal(t, "org_1", info.Extra["org_id"])
}

func TestVerifyBearerTokenGrantsScopesToScopelessCredentials(t *testing.T) {
	service := NewService("http://frontend.test", testOAuthConfig())
	service.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		// Session JWTs, API keys, and no-auth identities carry no scopes.
		body := `{"user_id":"user_1","org_id":"org_1","org_role":"admin"}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}

	info, err := service.verifyBearerToken(context.Background(), "session-jwt", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"openid", "user:org:read"}, info.Scopes)
}

func TestVerifyBearerTokenCachesGatewayIdentity(t *testing.T) {
	calls := 0
	service := NewService("http://frontend.test", testOAuthConfig())
	service.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		body := `{"user_id":"user_1","org_id":"org_1","org_role":"admin","scopes":["openid"]}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}

	for i := 0; i < 3; i++ {
		info, err := service.verifyBearerToken(context.Background(), "oauth-token", nil)
		require.NoError(t, err)
		assert.Equal(t, "user_1", info.UserID)
	}
	assert.Equal(t, 1, calls)
}

func TestVerifyBearerTokenDoesNotCacheTransientGatewayFailure(t *testing.T) {
	calls := 0
	service := NewService("http://frontend.test", testOAuthConfig())
	service.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("bad gateway")),
			}, nil
		}
		body := `{"user_id":"user_1","org_id":"org_1","org_role":"admin","scopes":["openid"]}`
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})}

	_, err := service.verifyBearerToken(context.Background(), "oauth-token", nil)
	require.Error(t, err)

	info, err := service.verifyBearerToken(context.Background(), "oauth-token", nil)
	require.NoError(t, err)
	assert.Equal(t, "user_1", info.UserID)
	assert.Equal(t, 2, calls)
}

func TestVerifyBearerTokenRejectsGatewayUnauthorized(t *testing.T) {
	service := NewService("http://frontend.test", testOAuthConfig())
	service.httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusUnauthorized,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("unauthorized")),
		}, nil
	})}
	_, err := service.verifyBearerToken(context.Background(), "bad-token", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gateway rejected bearer token")
}

func TestTriggerIDOfAcceptsBothSpellings(t *testing.T) {
	cases := map[string]map[string]any{
		"abc": {"trigger_id": "abc"},
		"def": {"triggerId": "def"},
		"":    {"name": "no id"},
	}
	for want, in := range cases {
		if got := triggerIDOf(in); got != want {
			t.Errorf("triggerIDOf(%v) = %q, want %q", in, got, want)
		}
	}
}

// connectTestSession wires an in-memory MCP client to the per-request server so
// tests exercise the real protocol surface (initialize, prompts, tools) rather
// than reaching into the handlers directly.
func connectTestSession(t *testing.T, service *Service) *sdk.ClientSession {
	t.Helper()

	clientTransport, serverTransport := sdk.NewInMemoryTransports()
	serverSession, err := service.buildServer("test-token").Connect(context.Background(), serverTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = serverSession.Close() })

	clientSession, err := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil).
		Connect(context.Background(), clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = clientSession.Close() })

	return clientSession
}

func TestMCPServerAdvertisesPrompts(t *testing.T) {
	session := connectTestSession(t, NewService("http://frontend.test", testOAuthConfig()))

	res, err := session.ListPrompts(context.Background(), nil)
	require.NoError(t, err)

	got := map[string]bool{}
	for _, p := range res.Prompts {
		got[p.Name] = true
	}
	for _, want := range []string{"build_service", "debug_run", "add_ai_routing"} {
		assert.True(t, got[want], "prompt %q should be advertised", want)
	}
}

func TestMCPPromptTemplatesArgument(t *testing.T) {
	session := connectTestSession(t, NewService("http://frontend.test", testOAuthConfig()))

	res, err := session.GetPrompt(context.Background(), &sdk.GetPromptParams{
		Name:      "build_service",
		Arguments: map[string]string{"goal": "post a daily digest to Slack"},
	})
	require.NoError(t, err)
	require.Len(t, res.Messages, 1)

	body := res.Messages[0].Content.(*sdk.TextContent).Text
	assert.Contains(t, body, "post a daily digest to Slack")
	// The approval gate is the point of the prompt; keep it asserted.
	assert.Contains(t, body, "apply_service")
	assert.Contains(t, body, "run_workflow_once")
}

func TestMCPPromptSurvivesMissingOptionalArgument(t *testing.T) {
	session := connectTestSession(t, NewService("http://frontend.test", testOAuthConfig()))

	res, err := session.GetPrompt(context.Background(), &sdk.GetPromptParams{
		Name:      "debug_run",
		Arguments: map[string]string{"workflow_id": "wf-1"},
	})
	require.NoError(t, err)
	require.Len(t, res.Messages, 1)

	body := res.Messages[0].Content.(*sdk.TextContent).Text
	assert.Contains(t, body, "wf-1")
	// symptom was omitted, so the fallback should stand in rather than leaving a hole.
	assert.Contains(t, body, "not stated")
}

func TestMCPServerSendsInstructions(t *testing.T) {
	session := connectTestSession(t, NewService("http://frontend.test", testOAuthConfig()))

	instructions := session.InitializeResult().Instructions
	assert.Contains(t, instructions, "list_processors")
	assert.Contains(t, instructions, "run_workflow_once")
}

func TestMCPPauseAndResumeToolsCallTheirEndpoints(t *testing.T) {
	var gotPaths, gotBodies []string

	service := NewService("http://frontend.test", testOAuthConfig())
	service.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		gotPaths = append(gotPaths, r.Method+" "+r.URL.Path)
		gotBodies = append(gotBodies, string(body))
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"workflow_state":{"status":"PAUSED"}}`)),
		}, nil
	})}

	session := connectTestSession(t, service)

	_, err := session.CallTool(context.Background(), &sdk.CallToolParams{
		Name:      "pause_run",
		Arguments: map[string]any{"workflow_id": "wf-1", "reason": "investigating"},
	})
	require.NoError(t, err)

	_, err = session.CallTool(context.Background(), &sdk.CallToolParams{
		Name:      "resume_run",
		Arguments: map[string]any{"workflow_id": "wf-1"},
	})
	require.NoError(t, err)

	require.Equal(t, []string{
		"POST /v1/workflows/wf-1/pause",
		"POST /v1/workflows/wf-1/resume",
	}, gotPaths)
	assert.Contains(t, gotBodies[0], "investigating")
}

func TestInfoPageSignInNote(t *testing.T) {
	tests := []struct {
		name  string
		oauth OAuthConfig
		want  string
	}{
		{name: "oauth", oauth: testOAuthConfig(), want: "open Wolveflake sign-in"},
		{name: "no auth", oauth: OAuthConfig{ResourceURL: "http://127.0.0.1:8080/mcp"}, want: "does not require sign-in"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
			req.Header.Set("Accept", "text/html")
			rec := httptest.NewRecorder()
			NewService("http://gateway.invalid", tt.oauth).Handler().ServeHTTP(rec, req)
			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), tt.want)
			assert.Contains(t, rec.Body.String(), tt.oauth.ResourceURL)
		})
	}
}

func TestRunWorkflowOnceDropsInlineID(t *testing.T) {
	var gotBody string
	service := NewService("http://frontend.test", testOAuthConfig())
	service.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"workflowId":"wf-1"}`)),
		}, nil
	})}
	session := connectTestSession(t, service)

	// An inline definition that names an existing service would otherwise run
	// the stored version and silently ignore the one sent.
	_, err := session.CallTool(context.Background(), &sdk.CallToolParams{
		Name: "run_workflow_once",
		Arguments: map[string]any{
			"workflow_cfg": map[string]any{"id": "existing-service", "name": "draft", "steps": []any{}},
			"entrypoint":   map[string]any{"x": 1},
		},
	})
	require.NoError(t, err)

	var sent struct {
		WorkflowCfg map[string]any `json:"workflow_cfg"`
		Entrypoint  map[string]any `json:"entrypoint"`
	}
	require.NoError(t, json.Unmarshal([]byte(gotBody), &sent))
	assert.NotContains(t, sent.WorkflowCfg, "id")
	assert.Equal(t, "draft", sent.WorkflowCfg["name"])
	assert.Equal(t, float64(1), sent.Entrypoint["x"])
}

func TestInstructionsDescribeOutputShapesPerProcessorKind(t *testing.T) {
	session := connectTestSession(t, NewService("http://frontend.test", testOAuthConfig()))

	instructions := session.InitializeResult().Instructions
	// Custom http processors return plain JSON; only built-in integrations use
	// the result envelope. Telling agents every output is under "result" breaks
	// mappings to custom processors.
	assert.NotContains(t, instructions, `nested under "result"`)
	assert.Contains(t, instructions, "stepname.result.field")
	assert.Contains(t, instructions, "stepname.post_id")

	for _, prompt := range []struct{ name, arg string }{{"build_service", "goal"}, {"debug_run", "workflow_id"}} {
		res, err := session.GetPrompt(context.Background(), &sdk.GetPromptParams{
			Name: prompt.name, Arguments: map[string]string{prompt.arg: "x"},
		})
		require.NoError(t, err)
		assert.NotContains(t, res.Messages[0].Content.(*sdk.TextContent).Text, `nested under "result"`, prompt.name)
	}
}
