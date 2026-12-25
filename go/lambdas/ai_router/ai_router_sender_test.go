// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package ai_router

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// capturedRequest mirrors the parts of the Anthropic Messages wire format we
// assert on (tool-use routing).
type capturedRequest struct {
	Model string `json:"model"`
	Tools []struct {
		Name        string `json:"name"`
		InputSchema struct {
			Properties struct {
				Route struct {
					Enum []string `json:"enum"`
				} `json:"route"`
			} `json:"properties"`
		} `json:"input_schema"`
	} `json:"tools"`
	ToolChoice struct {
		Type string `json:"type"`
		Name string `json:"name"`
	} `json:"tool_choice"`
}

type capturedOpenAIRequest struct {
	Model string `json:"model"`
	Tools []struct {
		Type     string `json:"type"`
		Function struct {
			Name       string `json:"name"`
			Strict     bool   `json:"strict"`
			Parameters struct {
				Properties struct {
					Route struct {
						Enum []string `json:"enum"`
					} `json:"route"`
				} `json:"properties"`
			} `json:"parameters"`
		} `json:"function"`
	} `json:"tools"`
	ToolChoice struct {
		Type     string `json:"type"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tool_choice"`
	ParallelToolCalls bool `json:"parallel_tool_calls"`
}

// fakeAnthropic returns a server that captures the request and replies with a
// forced tool_use block selecting the given route. The returned URL is a base URL.
func fakeAnthropic(t *testing.T, route, reason string) (*httptest.Server, *capturedRequest) {
	t.Helper()
	captured := &capturedRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, captured)
		input, _ := json.Marshal(map[string]string{"route": route, "reason": reason})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "msg_1", "type": "message", "role": "assistant",
			"model": "` + captured.Model + `", "stop_reason": "tool_use",
			"content": [{"type": "tool_use", "id": "tu_1", "name": "select_route", "input": ` + string(input) + `}],
			"usage": {"input_tokens": 10, "output_tokens": 4}
		}`))
	}))
	return srv, captured
}

func fakeOpenAI(t *testing.T, route, reason string) (*httptest.Server, *capturedOpenAIRequest) {
	t.Helper()
	captured := &capturedOpenAIRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer openai-key", r.Header.Get("Authorization"))
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, captured)
		arguments, _ := json.Marshal(map[string]string{"route": route, "reason": reason})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{
					"role": "assistant",
					"tool_calls": []any{map[string]any{
						"type": "function",
						"function": map[string]any{
							"name":      selectRouteTool,
							"arguments": string(arguments),
						},
					}},
				},
			}},
		})
	}))
	return srv, captured
}

func testRoutes() []Route {
	return []Route{
		{Name: "faq", Description: "General questions answerable from docs"},
		{Name: "escalate", Description: "Needs a human / urgent"},
		{Name: ContinueRoute, Description: "No special handling"},
	}
}

func TestDecide_SelectsBranch(t *testing.T) {
	srv, captured := fakeAnthropic(t, "escalate", "user is angry")
	defer srv.Close()

	r := NewRouter(RouterConfig{
		APIUrl:      srv.URL,
		APIKey:      "k",
		Model:       "claude-haiku-4-5",
		Instruction: "Route support tickets.",
		Routes:      testRoutes(),
	})
	d := r.Decide(context.Background(), RouterInput{Prompt: "this is unacceptable, I want a refund now"})

	assert.Equal(t, "escalate", d.Route)
	assert.True(t, d.BranchSelected)
	assert.False(t, d.Continued)
	assert.Equal(t, "user is angry", d.Reason)
	assert.Empty(t, d.Error)

	// A configured continue route appears exactly once.
	require.Len(t, captured.Tools, 1)
	assert.Equal(t, "select_route", captured.Tools[0].Name)
	assert.ElementsMatch(t, []string{"faq", "escalate", ContinueRoute}, captured.Tools[0].InputSchema.Properties.Route.Enum)
	assert.Equal(t, "tool", captured.ToolChoice.Type)
	assert.Equal(t, "select_route", captured.ToolChoice.Name)
}

func TestDecide_ContinueSelectsConfiguredBranch(t *testing.T) {
	srv, _ := fakeAnthropic(t, ContinueRoute, "just a greeting")
	defer srv.Close()

	r := NewRouter(RouterConfig{APIUrl: srv.URL, APIKey: "k", Routes: testRoutes()})
	d := r.Decide(context.Background(), RouterInput{Prompt: "hello"})

	assert.Equal(t, ContinueRoute, d.Route)
	assert.True(t, d.Continued)
	assert.True(t, d.BranchSelected)
}

func TestDecide_OpenAISelectsBranch(t *testing.T) {
	srv, captured := fakeOpenAI(t, "faq", "question can be answered directly")
	defer srv.Close()

	router := NewRouter(RouterConfig{
		Provider:     ProviderOpenAI,
		APIUrl:       srv.URL,
		APIKey:       "openai-key",
		Model:        "gpt-4.1-mini",
		Instruction:  "Route support tickets.",
		Routes:       testRoutes(),
		DefaultRoute: ContinueRoute,
	})
	decision := router.Decide(context.Background(), RouterInput{Prompt: "When are you open?"})

	assert.Equal(t, "faq", decision.Route)
	assert.True(t, decision.BranchSelected)
	assert.Equal(t, ProviderOpenAI, decision.Provider)
	assert.Equal(t, "gpt-4.1-mini", decision.Model)
	assert.False(t, decision.Continued)
	assert.Empty(t, decision.Error)
	require.Len(t, captured.Tools, 1)
	assert.Equal(t, "function", captured.Tools[0].Type)
	assert.Equal(t, selectRouteTool, captured.Tools[0].Function.Name)
	assert.True(t, captured.Tools[0].Function.Strict)
	assert.ElementsMatch(t, []string{"faq", "escalate", ContinueRoute}, captured.Tools[0].Function.Parameters.Properties.Route.Enum)
	assert.Equal(t, "function", captured.ToolChoice.Type)
	assert.Equal(t, selectRouteTool, captured.ToolChoice.Function.Name)
	assert.False(t, captured.ParallelToolCalls)
}

func TestDecide_OpenAIUsesProviderCredentialFallbackAndDefaultModel(t *testing.T) {
	srv, captured := fakeOpenAI(t, ContinueRoute, "no route applies")
	defer srv.Close()

	router := NewRouter(RouterConfig{
		Provider:     ProviderOpenAI,
		OpenAIAPIKey: "openai-key",
		OpenAIAPIUrl: srv.URL,
		Routes:       testRoutes(),
	})
	decision := router.Decide(context.Background(), RouterInput{Prompt: "hello"})

	assert.True(t, decision.Continued)
	assert.Equal(t, DefaultOpenAIModel, decision.Model)
	assert.Equal(t, DefaultOpenAIModel, captured.Model)
}

func TestDecide_UnsupportedProviderFallsBack(t *testing.T) {
	router := NewRouter(RouterConfig{
		Provider:     "unknown",
		APIKey:       "key",
		Routes:       testRoutes(),
		DefaultRoute: ContinueRoute,
	})
	decision := router.Decide(context.Background(), RouterInput{Prompt: "hello"})

	assert.True(t, decision.Continued)
	assert.Contains(t, decision.Error, "unsupported AI router provider")
}

func TestDecide_UnknownRouteFallsBackToDefault(t *testing.T) {
	srv, _ := fakeAnthropic(t, "nonsense-route", "")
	defer srv.Close()

	r := NewRouter(RouterConfig{
		APIUrl:       srv.URL,
		APIKey:       "k",
		Routes:       testRoutes(),
		DefaultRoute: "escalate",
	})
	d := r.Decide(context.Background(), RouterInput{Prompt: "??"})

	// Invalid model output → default route dispatched, cause recorded.
	assert.Equal(t, "escalate", d.Route)
	assert.True(t, d.BranchSelected)
	assert.NotEmpty(t, d.Error)
}

func TestDecide_UnknownRouteNoDefaultContinues(t *testing.T) {
	srv, _ := fakeAnthropic(t, "nonsense-route", "")
	defer srv.Close()

	r := NewRouter(RouterConfig{APIUrl: srv.URL, APIKey: "k", Routes: testRoutes()})
	d := r.Decide(context.Background(), RouterInput{Prompt: "??"})

	assert.True(t, d.Continued)
	assert.Equal(t, ContinueRoute, d.Route)
	assert.True(t, d.BranchSelected)
	assert.NotEmpty(t, d.Error)
}

func TestDecide_NoRoutesConfiguredContinues(t *testing.T) {
	// No API call should be made when there are no routes.
	r := NewRouter(RouterConfig{APIKey: "k"})
	d := r.Decide(context.Background(), RouterInput{Prompt: "anything"})
	assert.True(t, d.Continued)
	assert.Equal(t, ContinueRoute, d.Route)
	assert.False(t, d.BranchSelected)
}

func TestDecide_MessagesInputIsRendered(t *testing.T) {
	srv, _ := fakeAnthropic(t, "faq", "asks about hours")
	defer srv.Close()

	r := NewRouter(RouterConfig{APIUrl: srv.URL, APIKey: "k", Routes: testRoutes()})
	d := r.Decide(context.Background(), RouterInput{
		Messages: []ChatMessage{
			{Role: "user", Content: "what are your opening hours?"},
		},
	})
	assert.Equal(t, "faq", d.Route)
	assert.True(t, d.BranchSelected)
}

func TestDecide_LegacyWorkflowRouteRemainsCompatible(t *testing.T) {
	srv, _ := fakeAnthropic(t, "legacy", "existing processor")
	defer srv.Close()

	r := NewRouter(RouterConfig{
		APIUrl: srv.URL,
		APIKey: "k",
		Routes: []Route{{Name: "legacy", WorkflowCfgID: "legacy-workflow"}},
	})
	d := r.Decide(context.Background(), RouterInput{Prompt: "route this"})

	assert.Equal(t, "legacy-workflow", d.WorkflowCfgID)
	assert.False(t, d.BranchSelected)
}

func TestNormalizeBaseURL(t *testing.T) {
	assert.Equal(t, "", normalizeAnthropicBaseURL(""))
	assert.Equal(t, "https://api.anthropic.com", normalizeAnthropicBaseURL("https://api.anthropic.com"))
	assert.Equal(t, "https://api.anthropic.com", normalizeAnthropicBaseURL("https://api.anthropic.com/v1/messages"))
}
