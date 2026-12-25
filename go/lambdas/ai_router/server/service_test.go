// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wolveflake/wolveflow/go/lambdas/ai_router"
)

func clearRouterEnvironment(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		EnvAnthropicAPIKey,
		EnvAnthropicAPIURL,
		EnvOpenAIAPIKey,
		EnvOpenAIAPIURL,
		EnvRouterProvider,
		EnvRouterModel,
		EnvAnthropicModel,
		EnvOpenAIModel,
	} {
		t.Setenv(name, "")
	}
}

func TestBuildConfigSelectsOpenAIWhenItIsTheOnlyServiceCredential(t *testing.T) {
	clearRouterEnvironment(t)
	t.Setenv(EnvOpenAIAPIKey, "openai-key")

	config := buildConfig(nil)

	assert.Equal(t, ai_router.ProviderOpenAI, config.Provider)
	assert.Equal(t, "openai-key", config.OpenAIAPIKey)
	assert.Equal(t, ai_router.DefaultOpenAIModel, config.Model)
}

func TestBuildConfigPreservesAnthropicDefaultForLegacyDeployments(t *testing.T) {
	clearRouterEnvironment(t)
	t.Setenv(EnvAnthropicAPIKey, "anthropic-key")

	config := buildConfig(nil)

	assert.Equal(t, ai_router.ProviderAnthropic, config.Provider)
	assert.Equal(t, "anthropic-key", config.AnthropicAPIKey)
	assert.Equal(t, ai_router.DefaultAnthropicModel, config.Model)
}

func TestMergeConfigProviderChangeUsesProviderSpecificDefaults(t *testing.T) {
	base := ai_router.RouterConfig{
		Provider: ai_router.ProviderAnthropic,
		APIKey:   "anthropic-key",
		APIUrl:   "https://anthropic.example",
		Model:    ai_router.DefaultAnthropicModel,
	}

	config := mergeConfig(base, map[string]interface{}{"provider": ai_router.ProviderOpenAI})

	assert.Equal(t, ai_router.ProviderOpenAI, config.Provider)
	assert.Empty(t, config.APIKey)
	assert.Empty(t, config.APIUrl)
	assert.Empty(t, config.Model)
}

func TestMergeConfigInfersLegacyAnthropicProcessorFromModel(t *testing.T) {
	base := ai_router.RouterConfig{
		Provider: ai_router.ProviderOpenAI,
		Model:    ai_router.DefaultOpenAIModel,
	}

	config := mergeConfig(base, map[string]interface{}{
		"model":   "claude-haiku-4-5",
		"api_key": "anthropic-key",
	})

	assert.Equal(t, ai_router.ProviderAnthropic, config.Provider)
	assert.Equal(t, "claude-haiku-4-5", config.Model)
	assert.Equal(t, "anthropic-key", config.APIKey)
}

func TestParseRoutesSupportsBranchesAndLegacyWorkflows(t *testing.T) {
	routes := parseRoutes([]interface{}{
		map[string]interface{}{"name": "faq", "description": "answer it"},
		map[string]interface{}{"name": "legacy", "workflow_cfg_id": "child-v1"},
	})

	assert.Equal(t, []ai_router.Route{
		{Name: "faq", Description: "answer it"},
		{Name: "legacy", WorkflowCfgID: "child-v1"},
	}, routes)
}

func TestParseInputStructuredPromptIsSerialized(t *testing.T) {
	in := parseInput(map[string]interface{}{
		"prompt": map[string]interface{}{"title": "Login broken", "body": "500 on POST /login", "number": float64(7)},
	})
	if in.Prompt == "" {
		t.Fatalf("expected structured prompt to be serialized, got empty")
	}
	for _, want := range []string{`"title":"Login broken"`, `"body":"500 on POST /login"`, `"number":7`} {
		if !strings.Contains(in.Prompt, want) {
			t.Fatalf("prompt %q missing %q", in.Prompt, want)
		}
	}
	if got := parseInput(map[string]interface{}{"prompt": "plain"}).Prompt; got != "plain" {
		t.Fatalf("string prompt changed: %q", got)
	}
	if got := parseInput(map[string]interface{}{}).Prompt; got != "" {
		t.Fatalf("missing prompt should be empty, got %q", got)
	}
}

func TestLambdaHandlerMockProviderSelectsBranchWithoutAPIKey(t *testing.T) {
	clearRouterEnvironment(t)
	body := `{
	  "input": {"prompt": "I was charged twice this month", "customer": "acme"},
	  "config": {
	    "provider": "mock",
	    "routes": [
	      {"name": "billing", "description": "Charges, invoices and refunds."},
	      {"name": "technical", "description": "Errors and outages."}
	    ]
	  }
	}`
	rec := httptest.NewRecorder()
	NewLambdaHandler(nil).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/ai_router/lambda", strings.NewReader(body)))

	var resp lambdaResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Empty(t, resp.Error)
	require.NotNil(t, resp.Wolveflow)
	assert.Equal(t, "billing", resp.Wolveflow.Branch)
	assert.Equal(t, "billing", resp.Result["route"])
	assert.Equal(t, ai_router.ProviderMock, resp.Result["provider"])
	assert.Equal(t, ai_router.MockModel, resp.Result["model"])
	assert.Equal(t, `[mock] the request mentions "charges", from the "billing" route`, resp.Result["reason"])
	assert.Equal(t, "acme", resp.Result["input"].(map[string]interface{})["customer"])
	assert.NotContains(t, resp.Result, "error")
}
