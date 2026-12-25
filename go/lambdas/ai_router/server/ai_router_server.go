// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"go.uber.org/zap"

	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/lambdas/ai_router"
)

const serviceVersion = "1.0.0"

// lambdaRequest is the wolveflow lambda envelope. The engine POSTs a JSON body
// with top-level "input" (resolved input mappings), "inputs", and "config"
// (processor configuration + resolved secrets).
type lambdaRequest struct {
	Input  map[string]interface{} `json:"input"`
	Inputs map[string]interface{} `json:"inputs"`
	Config map[string]interface{} `json:"config"`
}

// wolveflowDispatch is the workflow control envelope consumed by the event
// processor. New configurations select one named branch. WorkflowCfgID is
// retained temporarily for existing AI Router processor configurations.
type wolveflowDispatch struct {
	Branch        string `json:"branch,omitempty"`
	WorkflowCfgID string `json:"workflow_cfg_id,omitempty"`
}

// lambdaResponse is the router's response. The engine turns this whole object
// into the step's output event; "wolveflow" carries the routing control signal.
type lambdaResponse struct {
	Result    map[string]interface{} `json:"result,omitempty"`
	Error     string                 `json:"error,omitempty"`
	Wolveflow *wolveflowDispatch     `json:"wolveflow,omitempty"`
}

// routerHandlers serves the router lambda's HTTP endpoints.
type routerHandlers struct {
	baseConfig ai_router.RouterConfig
	log        *zap.SugaredLogger
}

func newRouterHandlers(baseConfig ai_router.RouterConfig) *routerHandlers {
	return &routerHandlers{baseConfig: baseConfig, log: logger.S()}
}

// handleLambda is the workflow lambda endpoint: POST /v1/router/lambda.
func (h *routerHandlers) handleLambda(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req lambdaRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, lambdaResponse{Error: "invalid JSON body"})
		return
	}

	if req.Input == nil {
		writeJSON(w, lambdaResponse{Error: "input is required — configure input_mappings on the step"})
		return
	}

	cfg := mergeConfig(h.baseConfig, req.Config)
	input := parseInput(req.Input)
	decision := ai_router.NewRouter(cfg).Decide(r.Context(), input)

	h.log.Infof("router decision: route=%s branch_selected=%v continued=%v", decision.Route, decision.BranchSelected, decision.Continued)

	resp := lambdaResponse{
		Result: map[string]interface{}{
			"route":     decision.Route,
			"continued": decision.Continued,
			"reason":    decision.Reason,
			"provider":  decision.Provider,
			"model":     decision.Model,
			// Echo the input so downstream steps can read the original request
			// via <step>.result.input.*.
			"input": req.Input,
		},
	}
	if decision.WorkflowCfgID != "" {
		resp.Result["workflow_cfg_id"] = decision.WorkflowCfgID
	}
	if decision.Error != "" {
		resp.Result["error"] = decision.Error
	}
	if decision.BranchSelected {
		resp.Wolveflow = &wolveflowDispatch{Branch: decision.Route}
	} else if !decision.Continued && decision.WorkflowCfgID != "" {
		// Compatibility for configurations created before step routing.
		resp.Wolveflow = &wolveflowDispatch{WorkflowCfgID: decision.WorkflowCfgID}
	}

	writeJSON(w, resp)
}

// handleHealth is the health endpoint: GET /v1/router/health.
func (h *routerHandlers) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{
		"status":           "healthy",
		"version":          serviceVersion,
		"default_provider": h.baseConfig.Provider,
		"default_model":    h.baseConfig.Model,
	})
}

// mergeConfig overlays per-request processor config onto the service base config.
func mergeConfig(base ai_router.RouterConfig, cfg map[string]interface{}) ai_router.RouterConfig {
	out := base
	if cfg == nil {
		return out
	}
	requestedProvider, _ := cfg["provider"].(string)
	if requestedProvider == "" {
		// Provider-less processor configurations predate explicit selection.
		// Infer their provider from an explicit model when possible.
		if model, _ := cfg["model"].(string); strings.HasPrefix(strings.ToLower(model), "claude-") {
			requestedProvider = ai_router.ProviderAnthropic
		} else if model != "" {
			requestedProvider = ai_router.ProviderOpenAI
		}
	}
	if requestedProvider != "" {
		if requestedProvider != out.Provider {
			// Let the selected provider choose its own defaults unless this request
			// also supplies explicit model/API overrides.
			out.Model = ""
			out.APIUrl = ""
			out.APIKey = ""
		}
		out.Provider = requestedProvider
	}
	if v, ok := cfg["api_key"].(string); ok && v != "" {
		out.APIKey = v
	}
	if v, ok := cfg["api_url"].(string); ok && v != "" {
		out.APIUrl = v
	}
	if v, ok := cfg["model"].(string); ok && v != "" {
		out.Model = v
	}
	if v, ok := cfg["instruction"].(string); ok && v != "" {
		out.Instruction = v
	}
	if v, ok := cfg["default_route"].(string); ok && v != "" {
		out.DefaultRoute = v
	}
	if routes := parseRoutes(cfg["routes"]); routes != nil {
		out.Routes = routes
	}
	return out
}

// parseRoutes reads the routes array injected from the workflow step. Legacy
// processor configurations may still provide workflow_cfg_id during migration.
func parseRoutes(v interface{}) []ai_router.Route {
	arr, ok := v.([]interface{})
	if !ok {
		return nil
	}
	routes := make([]ai_router.Route, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if name == "" {
			continue
		}
		route := ai_router.Route{Name: name}
		route.WorkflowCfgID, _ = m["workflow_cfg_id"].(string)
		route.Description, _ = m["description"].(string)
		routes = append(routes, route)
	}
	if len(routes) == 0 {
		return nil
	}
	return routes
}

// parseInput reads prompt/messages from the resolved step input.
func parseInput(data map[string]interface{}) ai_router.RouterInput {
	var input ai_router.RouterInput
	input.Prompt = promptText(data["prompt"])
	if msgs, ok := data["messages"].([]interface{}); ok {
		for _, m := range msgs {
			mm, ok := m.(map[string]interface{})
			if !ok {
				continue
			}
			msg := ai_router.ChatMessage{}
			msg.Role, _ = mm["role"].(string)
			msg.Content, _ = mm["content"].(string)
			if msg.Content != "" {
				input.Messages = append(input.Messages, msg)
			}
		}
	}
	return input
}

// promptText renders the mapped "prompt" input as text. Input mappings copy
// values verbatim, so a step may map a whole object (for example a GitHub
// issue) onto prompt; structured values are serialized as JSON so the model
// sees every field rather than nothing.
func promptText(v interface{}) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case map[string]interface{}, []interface{}:
		b, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(b)
	default:
		return fmt.Sprint(t)
	}
}

func writeJSON(w http.ResponseWriter, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}
