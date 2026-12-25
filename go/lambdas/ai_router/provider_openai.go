// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package ai_router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type openAISelector struct {
	apiKey     string
	apiURL     string
	httpClient *http.Client
}

type openAIChatRequest struct {
	Model             string              `json:"model"`
	Messages          []openAIChatMessage `json:"messages"`
	Tools             []openAITool        `json:"tools"`
	ToolChoice        openAIToolChoice    `json:"tool_choice"`
	ParallelToolCalls bool                `json:"parallel_tool_calls"`
}

type openAIChatMessage struct {
	Role      string           `json:"role"`
	Content   string           `json:"content,omitempty"`
	ToolCalls []openAIToolCall `json:"tool_calls,omitempty"`
}

type openAITool struct {
	Type     string             `json:"type"`
	Function openAIFunctionTool `json:"function"`
}

type openAIFunctionTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
	Strict      bool           `json:"strict"`
}

type openAIToolChoice struct {
	Type     string `json:"type"`
	Function struct {
		Name string `json:"name"`
	} `json:"function"`
}

type openAIToolCall struct {
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message openAIChatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func newOpenAISelector(apiKey, apiURL string, timeout time.Duration) routeSelector {
	return &openAISelector{
		apiKey:     apiKey,
		apiURL:     apiURL,
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (s *openAISelector) Select(ctx context.Context, request selectionRequest) (string, string, error) {
	toolChoice := openAIToolChoice{Type: "function"}
	toolChoice.Function.Name = selectRouteTool
	payload := openAIChatRequest{
		Model: request.Model,
		Messages: []openAIChatMessage{
			{Role: "system", Content: request.SystemPrompt},
			{Role: "user", Content: request.UserContent},
		},
		Tools: []openAITool{{
			Type: "function",
			Function: openAIFunctionTool{
				Name:        selectRouteTool,
				Description: "Select which route best handles this request.",
				Parameters: map[string]any{
					"type":                 "object",
					"properties":           routeToolProperties(request.AllowedRoutes),
					"required":             []string{"route", "reason"},
					"additionalProperties": false,
				},
				Strict: true,
			},
		}},
		ToolChoice:        toolChoice,
		ParallelToolCalls: false,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", "", fmt.Errorf("marshal OpenAI request: %w", err)
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, s.apiURL, bytes.NewReader(body))
	if err != nil {
		return "", "", fmt.Errorf("create OpenAI request: %w", err)
	}
	httpRequest.Header.Set("Authorization", "Bearer "+s.apiKey)
	httpRequest.Header.Set("Content-Type", "application/json")

	response, err := s.httpClient.Do(httpRequest)
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return "", "", fmt.Errorf("read OpenAI response: %w", err)
	}
	var output openAIChatResponse
	if err := json.Unmarshal(responseBody, &output); err != nil {
		return "", "", fmt.Errorf("parse OpenAI response: %w", err)
	}
	if output.Error != nil {
		return "", "", fmt.Errorf("OpenAI API: %s", output.Error.Message)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", "", fmt.Errorf("OpenAI API returned HTTP %d", response.StatusCode)
	}
	if len(output.Choices) == 0 {
		return "", "", fmt.Errorf("OpenAI returned no choices")
	}

	for _, toolCall := range output.Choices[0].Message.ToolCalls {
		if toolCall.Type != "function" || toolCall.Function.Name != selectRouteTool {
			continue
		}
		var selection struct {
			Route  string `json:"route"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(toolCall.Function.Arguments), &selection); err != nil {
			return "", "", fmt.Errorf("parse OpenAI route arguments: %w", err)
		}
		return selection.Route, selection.Reason, nil
	}
	return "", "", nil
}
