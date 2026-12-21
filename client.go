package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// defaultURL is the hosted service. Point WOLVEFLOW_URL (or --url) at a local
	// runtime, e.g. http://127.0.0.1:8080, to use that instead.
	defaultURL = "https://wolveflake.io"
	envURL     = "WOLVEFLOW_URL"
	envAPIKey  = "WOLVEFLOW_API_KEY"
)

// apiError is a non-2xx response from the /v1 API.
type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("%s (HTTP %d)", e.Message, e.Status)
}

// client calls the Wolveflake HTTP API: the same /v1 routes on the local
// runtime and on the hosted service.
type client struct {
	baseURL string
	http    *http.Client

	// bearer is the credential sent with each request: an organization API
	// key, or the access token saved by `wolveflow login`. usingAPIKey says which.
	bearer      string
	usingAPIKey bool
	// loadBearer fetches the saved sign-in the first time a request needs
	// it, so commands that never call the API never read the credentials.
	loadBearer func(context.Context) (string, error)
}

func newClient(baseURL, apiKey string) *client {
	return &client{
		baseURL:     strings.TrimRight(baseURL, "/"),
		bearer:      apiKey,
		usingAPIKey: apiKey != "",
		http:        &http.Client{Timeout: 30 * time.Second},
	}
}

// do sends body as JSON (when non-nil) and decodes a 2xx response into out
// (when non-nil).
func (c *client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.bearer == "" && c.loadBearer != nil {
		if c.bearer, err = c.loadBearer(ctx); err != nil {
			return err
		}
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return c.explainTransportError(err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return c.explainStatus(resp.StatusCode, raw)
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode response from %s %s: %w", method, path, err)
	}
	return nil
}

func (c *client) explainTransportError(err error) error {
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return fmt.Errorf("cannot reach Wolveflake at %s: check your connection, or set %s if you meant a different server",
			c.baseURL, envURL)
	}
	return fmt.Errorf("request to %s failed: %w", c.baseURL, err)
}

func (c *client) explainStatus(status int, raw []byte) error {
	var payload struct {
		Message string `json:"message"`
	}
	msg := strings.TrimSpace(string(raw))
	if json.Unmarshal(raw, &payload) == nil && payload.Message != "" {
		msg = payload.Message
	}
	if len(msg) > 300 {
		msg = msg[:300] + "..."
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		hint := fmt.Sprintf("run `wolveflow login`, or set %s to an organization API key", envAPIKey)
		switch {
		case c.usingAPIKey:
			hint = fmt.Sprintf("check that %s is a valid organization API key", envAPIKey)
		case c.bearer != "":
			hint = "your sign-in was not accepted: run `wolveflow login` again"
		}
		if msg == "" {
			msg = "not authorized"
		}
		msg = msg + ": " + hint
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	return &apiError{Status: status, Message: msg}
}

// ---- API shapes (only the fields the CLI reads or writes) ----

type lambda struct {
	URL string `json:"url"`
}

type httpProcessor struct {
	Lambdas    []lambda `json:"lambdas"`
	MaxRetries int      `json:"max_retries"`
}

type processor struct {
	ID            string         `json:"id"`
	Documentation string         `json:"documentation,omitempty"`
	HTTP          *httpProcessor `json:"http,omitempty"`
}

type step struct {
	ID            int               `json:"id"`
	Name          string            `json:"name"`
	Inputs        []int             `json:"inputs"`
	ProcessorID   string            `json:"processor_id"`
	InputMappings map[string]string `json:"input_mappings,omitempty"`
}

type workflowCfg struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Steps       []step `json:"steps"`
}

// Responses use the gateway's camelCase field names.
type listedStep struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	ProcessorID string `json:"processorId"`
}

type listedWorkflow struct {
	ID    string       `json:"id"`
	Steps []listedStep `json:"steps"`
}

type listedProcessor struct {
	ID            string `json:"id"`
	Documentation string `json:"documentation"`
	HTTP          *struct {
		Lambdas []lambda `json:"lambdas"`
	} `json:"http"`
}

type stepState struct {
	StepID  int    `json:"stepId"`
	Status  string `json:"status"`
	EventID string `json:"eventId"`
}

type workflowState struct {
	WorkflowID    string               `json:"workflowId"`
	WorkflowCfgID string               `json:"workflowCfgId"`
	Status        string               `json:"status"`
	Steps         map[string]stepState `json:"steps"`
}

// ---- API calls ----

// saveProcessor registers a processor, or updates it when the id is taken.
// It reports whether the processor already existed.
func (c *client) saveProcessor(ctx context.Context, p processor) (updated bool, err error) {
	body := map[string]any{"processor": p}
	err = c.do(ctx, http.MethodPost, "/v1/processors", body, nil)
	var apiErr *apiError
	if errors.As(err, &apiErr) && strings.Contains(apiErr.Message, "already exists") {
		return true, c.do(ctx, http.MethodPut, "/v1/processors/"+url.PathEscape(p.ID), body, nil)
	}
	return false, err
}

func (c *client) saveWorkflow(ctx context.Context, cfg any) error {
	return c.do(ctx, http.MethodPost, "/v1/configs/workflow", map[string]any{"workflow_cfg": cfg}, nil)
}

func (c *client) getWorkflowCfg(ctx context.Context, id string) (listedWorkflow, error) {
	var out struct {
		WorkflowCfg listedWorkflow `json:"workflowCfg"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/configs/workflow/"+url.PathEscape(id), nil, &out)
	return out.WorkflowCfg, err
}

func (c *client) listConfigs(ctx context.Context) ([]listedWorkflow, []listedProcessor, error) {
	var out struct {
		Config struct {
			Workflows  []listedWorkflow  `json:"workflows"`
			Processors []listedProcessor `json:"processors"`
		} `json:"config"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/configs", nil, &out)
	return out.Config.Workflows, out.Config.Processors, err
}

func (c *client) trigger(ctx context.Context, serviceID string, entry map[string]any) (string, error) {
	var out struct {
		WorkflowID string `json:"workflowId"`
	}
	body := map[string]any{"workflow_cfg_id": serviceID, "entrypoint": entry}
	if err := c.do(ctx, http.MethodPost, "/v1/workflows/trigger", body, &out); err != nil {
		return "", err
	}
	if out.WorkflowID == "" {
		return "", errors.New("the API accepted the run but returned no run id")
	}
	return out.WorkflowID, nil
}

func (c *client) getState(ctx context.Context, runID string) (workflowState, error) {
	var out struct {
		WorkflowState workflowState `json:"workflowState"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/workflow/state/"+url.PathEscape(runID), nil, &out)
	return out.WorkflowState, err
}

// getEventPayload returns a step's output as compact JSON.
func (c *client) getEventPayload(ctx context.Context, eventID string) (json.RawMessage, error) {
	var out struct {
		Event struct {
			Event json.RawMessage `json:"event"`
		} `json:"event"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/events/"+url.PathEscape(eventID), nil, &out)
	return out.Event.Event, err
}
