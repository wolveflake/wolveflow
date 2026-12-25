// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package ai_router

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

const legacyMessagesPath = "/v1/messages"

type anthropicSelector struct{ client anthropic.Client }

func newAnthropicSelector(apiKey, apiURL, anthropicVersion string, timeout time.Duration) routeSelector {
	opts := []option.RequestOption{
		option.WithAPIKey(apiKey),
		option.WithHTTPClient(&http.Client{Timeout: timeout}),
	}
	if baseURL := normalizeAnthropicBaseURL(apiURL); baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	if anthropicVersion != "" {
		opts = append(opts, option.WithHeader("anthropic-version", anthropicVersion))
	}
	return &anthropicSelector{client: anthropic.NewClient(opts...)}
}

func (s *anthropicSelector) Select(ctx context.Context, request selectionRequest) (string, string, error) {
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(request.Model),
		MaxTokens: DefaultMaxTokens,
		System:    []anthropic.TextBlockParam{{Text: request.SystemPrompt}},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(request.UserContent)),
		},
		Tools: []anthropic.ToolUnionParam{{
			OfTool: &anthropic.ToolParam{
				Name:        selectRouteTool,
				Description: anthropic.String("Select which route best handles this request."),
				InputSchema: anthropic.ToolInputSchemaParam{
					Properties: routeToolProperties(request.AllowedRoutes),
					Required:   []string{"route"},
				},
			},
		}},
		ToolChoice: anthropic.ToolChoiceParamOfTool(selectRouteTool),
	}

	message, err := s.client.Messages.New(ctx, params)
	if err != nil {
		return "", "", err
	}
	for _, block := range message.Content {
		if block.Type != "tool_use" || block.Name != selectRouteTool {
			continue
		}
		var output struct {
			Route  string `json:"route"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(block.Input, &output); err != nil {
			return "", "", err
		}
		return output.Route, output.Reason, nil
	}
	return "", "", nil
}

func normalizeAnthropicBaseURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	return strings.TrimSuffix(strings.TrimSuffix(value, "/"), legacyMessagesPath)
}

func routeToolProperties(allowedRoutes []string) map[string]any {
	return map[string]any{
		"route": map[string]any{
			"type":        "string",
			"enum":        allowedRoutes,
			"description": "The chosen route. Use \"continue\" when no configured route applies.",
		},
		"reason": map[string]any{
			"type":        "string",
			"description": "One short sentence explaining the choice.",
		},
	}
}
