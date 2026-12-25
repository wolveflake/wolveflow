// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Package ai_router provides an LLM-backed routing lambda that selects one
// constrained workflow branch.
package ai_router

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"
	// ProviderMock decides without a model or API key; see mockSelector.
	ProviderMock = "mock"

	DefaultAnthropicAPIURL = "https://api.anthropic.com"
	DefaultOpenAIAPIURL    = "https://api.openai.com/v1/chat/completions"
	DefaultAnthropicModel  = "claude-haiku-4-5"
	DefaultOpenAIModel     = "gpt-4.1-mini"

	// Backward-compatible aliases for existing callers and configuration.
	DefaultAPIURL = DefaultAnthropicAPIURL
	DefaultModel  = DefaultAnthropicModel

	DefaultTimeout   = 30 * time.Second
	DefaultMaxTokens = 512

	// ContinueRoute is the conventional fallback route name. A workflow step
	// may map it to a target like any other route, or omit it to end the path.
	ContinueRoute   = "continue"
	selectRouteTool = "select_route"
)

// Route is a named decision option. Workflow dependency edges map it to a
// downstream step.
// WorkflowCfgID is retained temporarily for existing processor configurations.
type Route struct {
	Name          string `json:"name"`
	WorkflowCfgID string `json:"workflow_cfg_id,omitempty"`
	Description   string `json:"description"`
}

// RouterConfig comes from processor configuration and resolved secrets.
type RouterConfig struct {
	// Provider is "anthropic", "openai" or "mock". Empty preserves the
	// historical Anthropic default.
	Provider string
	// APIKey and APIUrl are per-processor overrides for the selected provider.
	APIKey string
	APIUrl string
	Model  string

	Instruction  string
	Routes       []Route
	DefaultRoute string
	Timeout      time.Duration

	// Provider-specific service credentials are environment-backed fallbacks.
	AnthropicAPIKey string
	OpenAIAPIKey    string
	AnthropicAPIUrl string
	OpenAIAPIUrl    string

	AnthropicVersion string
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type RouterInput struct {
	Prompt   string        `json:"prompt,omitempty"`
	Messages []ChatMessage `json:"messages,omitempty"`
}

type RouterDecision struct {
	Route          string `json:"route"`
	WorkflowCfgID  string `json:"workflow_cfg_id,omitempty"`
	BranchSelected bool   `json:"-"`
	Continued      bool   `json:"continued"`
	Reason         string `json:"reason,omitempty"`
	Provider       string `json:"provider,omitempty"`
	Model          string `json:"model,omitempty"`
	Error          string `json:"error,omitempty"`
}

type selectionRequest struct {
	Model         string
	SystemPrompt  string
	UserContent   string
	AllowedRoutes []string
}

type routeSelector interface {
	Select(context.Context, selectionRequest) (route string, reason string, err error)
}

type errorSelector struct{ err error }

func (s errorSelector) Select(context.Context, selectionRequest) (string, string, error) {
	return "", "", s.err
}

type Router struct {
	config   RouterConfig
	selector routeSelector
	provider string
	model    string
}

func NewRouter(config RouterConfig) *Router {
	if config.Timeout == 0 {
		config.Timeout = DefaultTimeout
	}

	provider, providerErr := normalizeProvider(config.Provider)
	if config.Model == "" {
		config.Model = defaultModel(provider)
	}

	apiKey := config.APIKey
	apiURL := config.APIUrl
	if apiKey == "" {
		switch provider {
		case ProviderOpenAI:
			apiKey = config.OpenAIAPIKey
		default:
			apiKey = config.AnthropicAPIKey
		}
	}
	if apiURL == "" {
		switch provider {
		case ProviderOpenAI:
			apiURL = firstNonEmpty(config.OpenAIAPIUrl, DefaultOpenAIAPIURL)
		default:
			apiURL = firstNonEmpty(config.AnthropicAPIUrl, DefaultAnthropicAPIURL)
		}
	}

	var selector routeSelector
	if providerErr != nil {
		selector = errorSelector{err: providerErr}
	} else if provider == ProviderMock {
		selector = mockSelector{routes: config.Routes}
	} else if apiKey == "" {
		selector = errorSelector{err: fmt.Errorf("no %s API key configured", provider)}
	} else {
		switch provider {
		case ProviderOpenAI:
			selector = newOpenAISelector(apiKey, apiURL, config.Timeout)
		default:
			selector = newAnthropicSelector(apiKey, apiURL, config.AnthropicVersion, config.Timeout)
		}
	}

	return &Router{config: config, selector: selector, provider: provider, model: config.Model}
}

// Decide never returns a hard error. Provider failures apply DefaultRoute (or
// continue) and are recorded in the decision so transient AI failures do not
// block the workflow engine.
func (r *Router) Decide(ctx context.Context, input RouterInput) *RouterDecision {
	if len(r.config.Routes) == 0 {
		return r.continueDecision("no routes configured")
	}

	userContent := buildUserContent(input)
	if userContent == "" {
		return r.fallback("router input is empty (no prompt or messages)")
	}

	allowed := make([]string, 0, len(r.config.Routes)+1)
	hasContinue := false
	for _, route := range r.config.Routes {
		allowed = append(allowed, route.Name)
		hasContinue = hasContinue || strings.EqualFold(route.Name, ContinueRoute)
	}
	if !hasContinue {
		allowed = append(allowed, ContinueRoute)
	}

	routeName, reason, err := r.selector.Select(ctx, selectionRequest{
		Model:         r.model,
		SystemPrompt:  r.buildSystemPrompt(),
		UserContent:   userContent,
		AllowedRoutes: allowed,
	})
	if err != nil {
		return r.fallback(fmt.Sprintf("decision call failed: %v", err))
	}
	if routeName == "" {
		return r.fallback("model did not return a route selection")
	}
	return r.resolve(routeName, reason)
}

func (r *Router) buildSystemPrompt() string {
	var sb strings.Builder
	if r.config.Instruction != "" {
		sb.WriteString(r.config.Instruction)
		sb.WriteString("\n\n")
	}
	sb.WriteString("Choose exactly one route by calling the select_route tool.\n")
	sb.WriteString("Available routes:\n")
	for _, route := range r.config.Routes {
		if route.Description != "" {
			fmt.Fprintf(&sb, "- %s: %s\n", route.Name, route.Description)
		} else {
			fmt.Fprintf(&sb, "- %s\n", route.Name)
		}
	}
	if _, ok := r.findRoute(ContinueRoute); !ok {
		fmt.Fprintf(&sb, "- %s: none of the above apply; end this routing path.\n", ContinueRoute)
	}
	return sb.String()
}

func (r *Router) resolve(routeName, reason string) *RouterDecision {
	if route, ok := r.findRoute(routeName); ok {
		return &RouterDecision{
			Route:          route.Name,
			WorkflowCfgID:  route.WorkflowCfgID,
			BranchSelected: route.WorkflowCfgID == "",
			Continued:      strings.EqualFold(route.Name, ContinueRoute),
			Reason:         reason,
			Provider:       r.provider,
			Model:          r.model,
		}
	}
	if strings.EqualFold(routeName, ContinueRoute) {
		decision := r.continueDecision("")
		decision.Reason = reason
		return decision
	}
	return r.fallback(fmt.Sprintf("model returned unknown route %q", routeName))
}

func (r *Router) findRoute(name string) (Route, bool) {
	for _, route := range r.config.Routes {
		if strings.EqualFold(route.Name, name) {
			return route, true
		}
	}
	return Route{}, false
}

func (r *Router) fallback(cause string) *RouterDecision {
	if r.config.DefaultRoute != "" && !strings.EqualFold(r.config.DefaultRoute, ContinueRoute) {
		for _, route := range r.config.Routes {
			if strings.EqualFold(route.Name, r.config.DefaultRoute) {
				return &RouterDecision{
					Route:          route.Name,
					WorkflowCfgID:  route.WorkflowCfgID,
					BranchSelected: route.WorkflowCfgID == "",
					Continued:      false,
					Provider:       r.provider,
					Model:          r.model,
					Error:          cause,
				}
			}
		}
	}
	// Empty defaults retain the historical fail-open behavior. When the
	// workflow defines an explicit continue branch, fail-open must select its
	// target rather than returning an unresolved routing decision.
	decision := r.resolve(ContinueRoute, "")
	decision.Error = cause
	return decision
}

func (r *Router) continueDecision(cause string) *RouterDecision {
	return &RouterDecision{
		Route:     ContinueRoute,
		Continued: true,
		Provider:  r.provider,
		Model:     r.model,
		Error:     cause,
	}
}

func normalizeProvider(value string) (string, error) {
	provider := strings.ToLower(strings.TrimSpace(value))
	if provider == "" {
		return ProviderAnthropic, nil
	}
	if provider != ProviderAnthropic && provider != ProviderOpenAI && provider != ProviderMock {
		return provider, fmt.Errorf("unsupported AI router provider %q", value)
	}
	return provider, nil
}

func defaultModel(provider string) string {
	switch provider {
	case ProviderOpenAI:
		return DefaultOpenAIModel
	case ProviderMock:
		return MockModel
	}
	return DefaultAnthropicModel
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func buildUserContent(input RouterInput) string {
	if len(input.Messages) > 0 {
		var sb strings.Builder
		for _, message := range input.Messages {
			if message.Content == "" {
				continue
			}
			role := message.Role
			if role == "" {
				role = "user"
			}
			fmt.Fprintf(&sb, "%s: %s\n", role, message.Content)
		}
		return strings.TrimSpace(sb.String())
	}
	return strings.TrimSpace(input.Prompt)
}
