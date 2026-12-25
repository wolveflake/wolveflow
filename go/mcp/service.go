// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Package mcp exposes the Wolveflake control plane as a Model Context
// Protocol server (Streamable HTTP, stateless) so MCP-capable agents can
// register processors, compose services, and run them.
//
// The MCP layer holds no credentials and no business logic: every tool call
// becomes an HTTP request to the frontend gateway's /v1 API with the caller's
// Authorization header forwarded verbatim. The gateway remains the single
// place tokens are validated, roles enforced, and payloads validated
// (including safehttp URL checks).
package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	sdkauth "github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/wolveflake/wolveflow/go/common/logger"
)

const serverName = "wolveflake"
const serverVersion = "0.1.0"

var defaultOAuthScopes = []string{"openid", "user:org:read"}

// OAuthConfig describes Wolveflake as an OAuth protected resource. The identity provider is
// the authorization server; the MCP service only publishes discovery metadata
// and verifies bearer credentials through the existing frontend gateway.
type OAuthConfig struct {
	ResourceURL            string
	ResourceMetadataURL    string
	AuthorizationServerURL string
	DocumentationURL       string
	Scopes                 []string
}

// Verified bearer tokens are cached briefly: the server is stateless, so
// every JSON-RPC request would otherwise cost a gateway identity round trip.
// Revocation propagates within the TTL, matching the gateway's own caches.
const tokenInfoCacheTTL = 60 * time.Second

type tokenInfoCacheEntry struct {
	info    *sdkauth.TokenInfo
	err     error
	expires time.Time
}

// Service serves the Wolveflake MCP endpoint.
type Service struct {
	gatewayURL string
	httpClient *http.Client
	oauth      OAuthConfig

	tokenMu    sync.Mutex
	tokenCache map[string]tokenInfoCacheEntry
}

// NewService creates an OAuth-protected MCP service. gatewayURL is the base
// URL of the frontend gateway (e.g. http://frontend:8080).
func NewService(gatewayURL string, oauth OAuthConfig) *Service {
	if len(oauth.Scopes) == 0 {
		oauth.Scopes = append([]string(nil), defaultOAuthScopes...)
	}
	return &Service{
		gatewayURL: strings.TrimRight(gatewayURL, "/"),
		httpClient: &http.Client{Timeout: 60 * time.Second},
		oauth:      oauth,
		tokenCache: map[string]tokenInfoCacheEntry{},
	}
}

// Handler returns the http.Handler for the /mcp endpoint. Browser GETs
// receive a short info page; MCP JSON-RPC traffic is served stateless.
func (s *Service) Handler() http.Handler {
	streamable := sdk.NewStreamableHTTPHandler(
		func(r *http.Request) *sdk.Server {
			return s.buildServer(r.Header.Get("Authorization"))
		},
		&sdk.StreamableHTTPOptions{Stateless: true},
	)
	var protocolHandler http.Handler = streamable
	if s.oauth.ResourceMetadataURL != "" {
		protocolHandler = sdkauth.RequireBearerToken(s.verifyBearerToken, &sdkauth.RequireBearerTokenOptions{
			ResourceMetadataURL:    s.oauth.ResourceMetadataURL,
			Scopes:                 s.oauth.Scopes,
			AllowMissingExpiration: true, // organization API keys do not carry exp
			ClockSkew:              5 * time.Second,
		})(protocolHandler)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(s.infoPage()))
			return
		}
		protocolHandler.ServeHTTP(w, r)
	})
}

func (s *Service) infoPage() string {
	resourceURL := s.oauth.ResourceURL
	if resourceURL == "" {
		resourceURL = "https://wolveflake.io/mcp"
	}
	return fmt.Sprintf(`<!doctype html><html><head><title>Wolveflake MCP</title></head>
<body style="font-family:system-ui;max-width:640px;margin:4rem auto;line-height:1.6">
<h1>Wolveflake MCP server</h1>
<p>This is a Model Context Protocol endpoint. Connect an agent:</p>
<pre style="background:#f1f5f9;padding:1rem;border-radius:8px;overflow-x:auto">claude mcp add --transport http wolveflake %s</pre>
<p>%s</p>
<p>Docs: <a href="https://wolveflake.io/guides/mcp">wolveflake.io</a></p>
</body></html>`, html.EscapeString(resourceURL), s.signInNote())
}

func (s *Service) signInNote() string {
	if s.oauth.ResourceMetadataURL == "" {
		return "This endpoint does not require sign-in."
	}
	return "Your agent will open Wolveflake sign-in and ask you to choose an organization."
}

// ProtectedResourceMetadataHandler publishes RFC 9728 metadata used by MCP
// clients to discover the authorization server and begin the browser authorization flow.
func (s *Service) ProtectedResourceMetadataHandler() http.Handler {
	return sdkauth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               s.oauth.ResourceURL,
		AuthorizationServers:   []string{s.oauth.AuthorizationServerURL},
		ScopesSupported:        s.oauth.Scopes,
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "Wolveflake MCP",
		ResourceDocumentation:  s.oauth.DocumentationURL,
	})
}

// AuthorizationServerMetadataHandler proxies the authorization server's RFC 8414 document for
// older MCP clients that still discover authorization metadata on the MCP
// resource host.
func (s *Service) AuthorizationServerMetadataHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		metadataURL := strings.TrimRight(s.oauth.AuthorizationServerURL, "/") + "/.well-known/oauth-authorization-server"
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, metadataURL, nil)
		if err != nil {
			http.Error(w, "authorization metadata unavailable", http.StatusBadGateway)
			return
		}
		resp, err := s.httpClient.Do(req)
		if err != nil {
			http.Error(w, "authorization metadata unavailable", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			http.Error(w, "authorization metadata unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = io.Copy(w, io.LimitReader(resp.Body, 1<<20))
	})
}

type gatewayIdentity struct {
	UserID    string   `json:"user_id"`
	OrgID     string   `json:"org_id"`
	OrgRole   string   `json:"org_role"`
	Scopes    []string `json:"scopes"`
	ExpiresAt int64    `json:"expires_at"`
}

func (s *Service) verifyBearerToken(ctx context.Context, token string, _ *http.Request) (*sdkauth.TokenInfo, error) {
	sum := sha256.Sum256([]byte(token))
	cacheKey := hex.EncodeToString(sum[:])

	now := time.Now()
	s.tokenMu.Lock()
	if entry, ok := s.tokenCache[cacheKey]; ok && now.Before(entry.expires) {
		s.tokenMu.Unlock()
		return entry.info, entry.err
	}
	s.tokenMu.Unlock()

	info, err := s.verifyBearerTokenRemote(ctx, token)

	// Cache successes and definitive rejections; transient gateway failures
	// must not pin an error for the TTL.
	if err == nil || errors.Is(err, sdkauth.ErrInvalidToken) {
		expires := now.Add(tokenInfoCacheTTL)
		if info != nil && !info.Expiration.IsZero() && info.Expiration.Before(expires) {
			expires = info.Expiration
		}
		s.tokenMu.Lock()
		if len(s.tokenCache) > 10000 {
			s.tokenCache = map[string]tokenInfoCacheEntry{}
		}
		s.tokenCache[cacheKey] = tokenInfoCacheEntry{info: info, err: err, expires: expires}
		s.tokenMu.Unlock()
	}
	return info, err
}

func (s *Service) verifyBearerTokenRemote(ctx context.Context, token string) (*sdkauth.TokenInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.gatewayURL+"/v1/auth/identity", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		logger.S().Errorw("MCP bearer verification: gateway unreachable", "error", err)
		return nil, fmt.Errorf("verify token with gateway: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		logger.S().Infow("MCP bearer verification: gateway rejected token",
			"status", resp.StatusCode, "body", strings.TrimSpace(string(body)))
		return nil, fmt.Errorf("%w: gateway rejected bearer token", sdkauth.ErrInvalidToken)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		logger.S().Errorw("MCP bearer verification: unexpected gateway response",
			"status", resp.StatusCode, "body", strings.TrimSpace(string(body)))
		return nil, fmt.Errorf("gateway identity check returned %d", resp.StatusCode)
	}

	var identity gatewayIdentity
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&identity); err != nil {
		return nil, fmt.Errorf("decode gateway identity: %w", err)
	}
	if identity.UserID == "" || identity.OrgID == "" {
		return nil, fmt.Errorf("%w: organization-scoped identity required", sdkauth.ErrInvalidToken)
	}

	scopes := identity.Scopes
	if len(scopes) == 0 {
		// Credentials the gateway validates but that carry no OAuth scope
		// claims — organization API keys, identity-provider session JWTs, local
		// no-auth mode — predate OAuth scopes and remain supported. The
		// gateway re-checks the role on every forwarded call, so scopes are
		// only the MCP-level gate.
		scopes = append([]string(nil), s.oauth.Scopes...)
	}
	tokenInfo := &sdkauth.TokenInfo{
		Scopes: scopes,
		UserID: identity.UserID,
		Extra: map[string]any{
			"org_id":   identity.OrgID,
			"org_role": identity.OrgRole,
		},
	}
	if identity.ExpiresAt > 0 {
		tokenInfo.Expiration = time.Unix(identity.ExpiresAt, 0)
	}
	return tokenInfo, nil
}

// ── Gateway client ──────────────────────────────────────────────────────

type gatewayError struct {
	status int
	body   string
}

func (e *gatewayError) Error() string {
	return fmt.Sprintf("gateway returned %d: %s", e.status, e.body)
}

// call performs an authenticated request against the gateway and returns the
// raw response body. Gateway error bodies (validation, safehttp, role checks)
// carry actionable messages, so they are surfaced verbatim for the agent to
// self-correct.
func (s *Service) call(ctx context.Context, auth, method, path string, body any) (string, error) {
	// A missing header is only an error when OAuth protection is configured;
	// in no-auth deployments the gateway accepts unauthenticated requests.
	if auth == "" && s.oauth.ResourceMetadataURL != "" {
		return "", fmt.Errorf("no Authorization header on this MCP connection; reconnect and complete the Wolveflake OAuth flow")
	}

	var reqBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return "", fmt.Errorf("marshal request: %w", err)
		}
		reqBody = strings.NewReader(string(data))
	}

	req, err := http.NewRequestWithContext(ctx, method, s.gatewayURL+path, reqBody)
	if err != nil {
		return "", err
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("gateway request failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read gateway response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &gatewayError{status: resp.StatusCode, body: string(data)}
	}
	if len(data) == 0 {
		return "{}", nil
	}
	return string(data), nil
}

// ── Tool inputs ─────────────────────────────────────────────────────────

type emptyInput struct{}

type processorInput struct {
	Processor map[string]any `json:"processor" jsonschema:"the full processor definition. For an AI Router, use integration {integration: ai_router, operation: route} and put reusable branch definitions in configuration_values.routes as [{name, description}]; include a continue branch. Do not put workflow_cfg_id or target step IDs in processor routes."`
}

type processorUpdateInput struct {
	ProcessorID string         `json:"processor_id" jsonschema:"the ID of the processor to update"`
	Processor   map[string]any `json:"processor" jsonschema:"the full replacement processor definition"`
}

type processorIDInput struct {
	ProcessorID string `json:"processor_id" jsonschema:"the processor ID"`
}

type serviceIDInput struct {
	WorkflowCfgID string `json:"workflow_cfg_id" jsonschema:"the service (workflow configuration) ID"`
}

type applyServiceInput struct {
	WorkflowCfg map[string]any `json:"workflow_cfg" jsonschema:"the full service definition: {id, name, description, steps, result_step_ids, is_durable}. Ordinary steps use inputs with upstream step IDs. To connect an AI Router branch, the target step uses dependencies: [{step_id: ROUTER_STEP_ID, branches: [BRANCH_NAME]}]. Branch names/descriptions belong to the processor configuration_values.routes, not the workflow step. A step uses inputs or dependencies, never both. Target steps may independently run processors or sub-workflows. Set is_durable true for persisted production/approval runs; false for in-memory speed."`
}

type runServiceInput struct {
	WorkflowCfgID string         `json:"workflow_cfg_id" jsonschema:"the ID of the saved service to run"`
	Entrypoint    map[string]any `json:"entrypoint,omitempty" jsonschema:"optional JSON payload passed as the workflow's initial input (step 0 output)"`
}

type runOnceInput struct {
	WorkflowCfg map[string]any `json:"workflow_cfg" jsonschema:"a full inline service definition to execute one time. Any id is ignored: the definition is stored under a new generated id (it then appears in list_services) so that exactly this definition runs. Uses the same routing model as apply_service: AI Router branches are owned by processor configuration_values.routes, and target dependencies bind branch names to steps. is_durable false (default) is an in-memory dry-run; true persists run state."`
	Entrypoint  map[string]any `json:"entrypoint,omitempty" jsonschema:"optional JSON payload passed as the workflow's initial input"`
}

type runIDInput struct {
	WorkflowID string `json:"workflow_id" jsonschema:"the run (workflow execution) ID"`
}

type pauseRunInput struct {
	WorkflowID string `json:"workflow_id" jsonschema:"the run (workflow execution) ID"`
	Reason     string `json:"reason,omitempty" jsonschema:"optional note recorded on the run explaining why it was paused"`
}

type listRunsInput struct {
	PageSize  int    `json:"page_size,omitempty" jsonschema:"max results (default 20, max 100)"`
	PageToken string `json:"page_token,omitempty" jsonschema:"opaque cursor from a previous response"`
}

type triggerIDInput struct {
	TriggerID string `json:"trigger_id" jsonschema:"the trigger ID"`
}

type applyTriggerInput struct {
	Trigger map[string]any `json:"trigger" jsonschema:"the full trigger definition: {\"trigger_id\" (omit to create), \"name\", \"type\": TRIGGER_TYPE_SLACK|TRIGGER_TYPE_WEBHOOK|TRIGGER_TYPE_CRON|TRIGGER_TYPE_TELEGRAM, \"status\": TRIGGER_STATUS_ENABLED|TRIGGER_STATUS_DISABLED, \"workflow_cfg_id\", one type-specific config (slack_config / webhook_config / cron_config / telegram_config), optional \"entrypoint_template\": {\"static_data\": {...}}}. Secrets are referenced, never inlined: {\"k8s_secret_ref\": {\"name\", \"key\"}} from list_secrets. Slack example: {\"type\": \"TRIGGER_TYPE_SLACK\", \"slack_config\": {\"event_types\": [\"app_mention\"], \"signing_secret\": {\"k8s_secret_ref\": {\"name\": \"...\", \"key\": \"signing-key\"}}}}; the workflow then reads entry.event.text / entry.event.channel / entry.event.ts. Webhook example: {\"type\": \"TRIGGER_TYPE_WEBHOOK\", \"webhook_config\": {\"webhook_type\": \"generic\", \"secret\": {\"k8s_secret_ref\": {...}}}} GitHub example: {\"type\": \"TRIGGER_TYPE_WEBHOOK\", \"webhook_config\": {\"webhook_type\": \"github\", \"event_types\": [\"issues.opened\"], \"secret\": {\"k8s_secret_ref\": {...}}}} — GitHub signs with X-Hub-Signature-256; the workflow reads entry.github_event, entry.event_type, entry.issue.title, entry.issue.body, entry.repository.full_name."`
}

type createCronTriggerInput struct {
	Name          string         `json:"name" jsonschema:"human-readable trigger name"`
	WorkflowCfgID string         `json:"workflow_cfg_id" jsonschema:"the saved service this trigger starts"`
	CronExpr      string         `json:"cron_expression" jsonschema:"5-field cron format, e.g. '*/5 * * * *' for every 5 minutes or '0 8 * * *' for 08:00 daily"`
	Timezone      string         `json:"timezone,omitempty" jsonschema:"IANA timezone for evaluation, e.g. America/Los_Angeles; defaults to UTC"`
	Entrypoint    map[string]any `json:"entrypoint,omitempty" jsonschema:"optional static JSON merged into the workflow entrypoint on every firing"`
}

type upsertSecretInput struct {
	Name  string `json:"name" jsonschema:"secret name, referenced from processor configurations"`
	Key   string `json:"key" jsonschema:"key within the secret"`
	Value string `json:"value" jsonschema:"the secret value (write-only; never returned by any read endpoint)"`
}

// ── Server construction ─────────────────────────────────────────────────

// buildServer creates a per-request MCP server bound to the caller's
// Authorization header. Registration is cheap; stateless mode means one
// server per HTTP request, mirroring the caller's exact permissions.

// serverInstructions is sent to MCP clients in the initialize result. Tool
// descriptions explain one call each; this explains how the pieces fit, and
// front-loads the composition rules that otherwise cost a failed run to learn.
const serverInstructions = `Wolveflake orchestrates services: a service is a DAG of steps, each step runs a processor, and a trigger starts the service.

Start by calling list_processors and list_services — compose from the capabilities the org already has rather than inventing endpoints.

Before saving anything, dry-run the composition with run_workflow_once and show the user the result. Real processors execute, so it is a run, not a validation. Call apply_service only after the user confirms.

Composing steps — the rules that are not obvious from the schema:

1. A step's output is exactly the JSON object its processor returned, read by step name. Built-in integration processors (slack, chatgpt, claude, ai_router, ...) return a {"result": {...}} envelope, so their fields read as stepname.result.field. A custom http processor's output is whatever its endpoint returns: {"post_id":"po-1"} reads as stepname.post_id, unless that endpoint also uses the result envelope. Check the processor's documentation (get_processor) for its response shape before writing a mapping.
2. A step can only read from its own direct inputs. Referencing a step that is not in this step's inputs (or its branch dependency) silently fails to resolve. If a tail step needs the trigger payload, list 0 in its inputs.
3. Use either inputs or dependencies on a step, never both. Plain inputs wait for ALL of them; typed dependencies carry branch names and activate only on the selected branch.
4. An AI Router's branch catalog lives on the PROCESSOR, in configuration_values.routes. A step binds one with dependencies: [{step_id, branches: ["NAME"]}]. The error "branch X is not configured on a downstream dependency" points at the dependency, but the fix usually belongs on the processor.
5. Only the selected branch arm's steps are ever created, so a shared fan-in step downstream of several arms waits forever — give every arm its own tail. min_ready_inputs does not help; quorum fan-in rejects branch-gated dependencies.
6. A sub-workflow's entry event IS the parent step's output. They share an event id, so the child reads the parent step's output as entry, exactly as returned: a top-level field post_id reads as entry.post_id.
7. Steps cannot supply literals. Every value a step reads comes from some step's output, so a constant must arrive in the trigger entrypoint or be returned by an earlier step.
8. on_failure offers FAIL (default), SKIP and DEFAULT_OUTPUT. There is no "run this step only on failure" — convert the failure into a recognisable value with DEFAULT_OUTPUT, then branch on it.

Processor types that execute today: http, delayed, and integration. Integration processors name a registry key (slack, telegram, chatgpt, claude, ai_router, dropbox, instagram, instagram_poster, snapchat) and an operation; the platform supplies the connector URL and token refresh. Approval processors still return Unimplemented.

Writes (apply_*, delete_*, upsert_secret, cancel/retry) require an admin or owner role in the active org, and the delete tools are irreversible — confirm with the user first.`

func (s *Service) buildServer(auth string) *sdk.Server {
	srv := sdk.NewServer(&sdk.Implementation{Name: serverName, Version: serverVersion}, &sdk.ServerOptions{
		Instructions: serverInstructions,
	})

	text := func(body string) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: body}}}, nil, nil
	}
	fail := func(err error) (*sdk.CallToolResult, any, error) {
		return nil, nil, err
	}

	// ── Discovery / read ────────────────────────────────────────────

	sdk.AddTool(srv, &sdk.Tool{
		Name: "list_processors",
		Description: "List the organization's processors (capabilities): id, type, retry configuration. " +
			"This is the catalog to compose services from. Call this before proposing a service.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodGet, "/v1/processors", nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "delete_processor",
		Description: "Delete a processor by ID. Requires admin/owner role. Irreversible; confirm with the user first and make sure no saved service still references it.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in processorIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodDelete, "/v1/processors/"+in.ProcessorID, nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "delete_service",
		Description: "Delete a saved service (workflow configuration) by ID. Requires admin/owner role. Irreversible; confirm with the user first and detach or delete triggers that start it.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in serviceIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodDelete, "/v1/configs/workflow/"+in.WorkflowCfgID, nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "get_processor",
		Description: "Get one processor's full definition by ID.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in processorIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodGet, "/v1/processors/"+in.ProcessorID, nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "list_services",
		Description: "List saved services (workflow configurations): id, name, description, steps. " +
			"A service is a composed automation built from processors.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodGet, "/v1/configs", nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "get_service",
		Description: "Get one service's full JSON definition by ID. This is the document to edit when changing a service.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in serviceIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodGet, "/v1/configs/workflow/"+in.WorkflowCfgID, nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "list_runs",
		Description: "List recent runs (workflow executions) for the organization with their statuses.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in listRunsInput) (*sdk.CallToolResult, any, error) {
		path := "/v1/workflows"
		params := []string{}
		if in.PageSize > 0 {
			params = append(params, fmt.Sprintf("page_size=%d", in.PageSize))
		}
		if in.PageToken != "" {
			params = append(params, "page_token="+in.PageToken)
		}
		if len(params) > 0 {
			path += "?" + strings.Join(params, "&")
		}
		out, err := s.call(ctx, auth, http.MethodGet, path, nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "get_run",
		Description: "Get a run's step-level state snapshot by workflow_id. " +
			"After run_service or run_workflow_once, poll this until the run completes or fails.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in runIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodGet, "/v1/workflows/"+in.WorkflowID, nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "list_triggers",
		Description: "List the organization's triggers (cron schedules, webhooks, chat integrations) and the services they start.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodGet, "/v1/triggers", nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "list_secrets",
		Description: "List managed secret names and keys (metadata only; values are never returned).",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, _ emptyInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodGet, "/v1/secrets", nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	// ── Capability lifecycle (admin/owner role) ─────────────────────

	sdk.AddTool(srv, &sdk.Tool{
		Name: "create_processor",
		Description: "Register a processor (capability). Requires admin/owner role. The lambda URL must be " +
			"publicly reachable — private and loopback addresses are rejected. Store API keys with " +
			"upsert_secret and reference them instead of embedding raw keys. For AI Router processors, define " +
			"branch names and selection descriptions in configuration_values.routes; workflow target connections are configured separately.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in processorInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/processors", map[string]any{"processor": in.Processor})
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "update_processor",
		Description: "Replace a processor's definition. Requires admin/owner role. AI Router branch catalogs belong to the processor; renaming or removing a branch requires reconnecting any service dependency that references its old name.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in processorUpdateInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodPut, "/v1/processors/"+in.ProcessorID, map[string]any{"processor": in.Processor})
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "upsert_secret",
		Description: "Create or update a managed secret key. Requires admin/owner role. Write-only: " +
			"no tool or endpoint returns secret values. Reference the secret by name from processor configurations.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in upsertSecretInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/secrets/upsert",
			map[string]any{"name": in.Name, "key": in.Key, "value": in.Value})
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "apply_service",
		Description: "Create or update a saved service (workflow configuration). Requires admin/owner role. " +
			"AI Router branches come from the referenced processor; connect them by putting branch names on target-step dependencies. " +
			"Recommended flow: dry-run the composition with run_workflow_once first, show the user the result, " +
			"and call apply_service only after the user has confirmed.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in applyServiceInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/configs/workflow", map[string]any{"workflow_cfg": in.WorkflowCfg})
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	// ── Execution ───────────────────────────────────────────────────

	sdk.AddTool(srv, &sdk.Tool{
		Name: "run_service",
		Description: "Manually trigger a saved service. entrypoint is the JSON payload the first step receives. " +
			"Returns a workflow_id; poll get_run for step-level progress.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in runServiceInput) (*sdk.CallToolResult, any, error) {
		body := map[string]any{"workflow_cfg_id": in.WorkflowCfgID}
		if in.Entrypoint != nil {
			body["entrypoint"] = in.Entrypoint
		}
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/workflows/trigger", body)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "run_workflow_once",
		Description: "Execute a full inline service definition one time. It is stored under a new generated id " +
			"(and appears in list_services); any id you pass is ignored so the definition you send is the one that runs. Real processors " +
			"execute — this is a run, not a validation. Use it for ad-hoc jobs, or to dry-run a composition " +
			"before asking the user to approve apply_service. Returns a workflow_id; poll get_run.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in runOnceInput) (*sdk.CallToolResult, any, error) {
		body := map[string]any{"workflow_cfg": inlineWorkflowWithoutID(in.WorkflowCfg)}
		if in.Entrypoint != nil {
			body["entrypoint"] = in.Entrypoint
		}
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/workflows/trigger", body)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "get_trigger",
		Description: "Get one trigger's full definition by ID. This is the document to edit, then pass back to apply_trigger.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in triggerIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodGet, "/v1/triggers/"+in.TriggerID, nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "apply_trigger",
		Description: "Create or update a trigger of any type (Slack, webhook, cron, Telegram). Requires admin/owner role. " +
			"Omit trigger_id to create; include it (typically from get_trigger) to update in place — the whole " +
			"definition is replaced, so send the full object. Set workflow_cfg_id to the service the trigger starts " +
			"then enable_trigger to make it live. Verify wiring with fire_trigger.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in applyTriggerInput) (*sdk.CallToolResult, any, error) {
		method, path := http.MethodPost, "/v1/triggers"
		if id := triggerIDOf(in.Trigger); id != "" {
			method, path = http.MethodPut, "/v1/triggers/"+id
		}
		out, err := s.call(ctx, auth, method, path, map[string]any{"trigger": in.Trigger})
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "delete_trigger",
		Description: "Delete a trigger by ID. Requires admin/owner role. Irreversible; confirm with the user first.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in triggerIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodDelete, "/v1/triggers/"+in.TriggerID, nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "enable_trigger",
		Description: "Enable a trigger so it starts firing. Requires admin/owner role. The trigger must already have a workflow_cfg_id (set it with apply_trigger first).",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in triggerIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/triggers/"+in.TriggerID+"/enable", nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "disable_trigger",
		Description: "Disable a trigger so it stops firing; its configuration is kept. Requires admin/owner role.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in triggerIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/triggers/"+in.TriggerID+"/disable", nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "fire_trigger",
		Description: "Manually fire an existing trigger once, for testing its wiring. Requires admin/owner role.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in triggerIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/triggers/"+in.TriggerID+"/trigger", nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "create_cron_trigger",
		Description: "Schedule a saved service on a cron cadence. Requires admin/owner role. The trigger is " +
			"created enabled; verify wiring with fire_trigger. For Slack, webhook, or Telegram triggers, or to " +
			"edit an existing trigger, use apply_trigger.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in createCronTriggerInput) (*sdk.CallToolResult, any, error) {
		trigger := map[string]any{
			"name":            in.Name,
			"type":            "TRIGGER_TYPE_CRON",
			"status":          "TRIGGER_STATUS_ENABLED",
			"workflow_cfg_id": in.WorkflowCfgID,
			"cron_config": map[string]any{
				"cron_expression": in.CronExpr,
				"timezone":        in.Timezone,
			},
		}
		if in.Entrypoint != nil {
			trigger["entrypoint_template"] = map[string]any{"static_data": in.Entrypoint}
		}
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/triggers", map[string]any{"trigger": trigger})
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "cancel_run",
		Description: "Cancel a running workflow execution. Requires admin/owner role.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in runIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/workflows/"+in.WorkflowID+"/cancel", nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "retry_run",
		Description: "Retry a workflow execution as a new run. Requires admin/owner role. Returns the new workflow_id.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in runIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/workflows/"+in.WorkflowID+"/retry", nil)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "pause_run",
		Description: "Pause a running workflow execution so it stops activating new steps. Requires admin/owner role. " +
			"Unlike cancel_run this does not end the run: steps already in flight finish and keep their results, " +
			"the run just stops advancing past them until resume_run. Use it to hold a run while you investigate.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in pauseRunInput) (*sdk.CallToolResult, any, error) {
		body := map[string]any{}
		if in.Reason != "" {
			body["reason"] = in.Reason
		}
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/workflows/"+in.WorkflowID+"/pause", body)
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	sdk.AddTool(srv, &sdk.Tool{
		Name: "resume_run",
		Description: "Resume a paused workflow execution. Requires admin/owner role. Activates any steps whose inputs " +
			"were satisfied while it was paused. Only valid on a run that is PAUSED; a cancelled run cannot be resumed — retry_run it instead.",
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in runIDInput) (*sdk.CallToolResult, any, error) {
		out, err := s.call(ctx, auth, http.MethodPost, "/v1/workflows/"+in.WorkflowID+"/resume", map[string]any{})
		if err != nil {
			return fail(err)
		}
		return text(out)
	})

	addPrompts(srv)

	logger.S().Debugw("built per-request MCP server", "authenticated", auth != "")
	return srv
}

// userPrompt renders a single-turn prompt result.
func userPrompt(description, body string) *sdk.GetPromptResult {
	return &sdk.GetPromptResult{
		Description: description,
		Messages: []*sdk.PromptMessage{{
			Role:    "user",
			Content: &sdk.TextContent{Text: body},
		}},
	}
}

// promptArg reads a templating argument, falling back when the client omitted it.
func promptArg(req *sdk.GetPromptRequest, name, fallback string) string {
	if req == nil || req.Params == nil {
		return fallback
	}
	if v := strings.TrimSpace(req.Params.Arguments[name]); v != "" {
		return v
	}
	return fallback
}

// addPrompts registers the guided workflows an agent can start from. Tools say
// what one call does; these say how to run a whole task end to end, including
// the order of operations that keeps a user in control of writes.
func addPrompts(srv *sdk.Server) {
	srv.AddPrompt(&sdk.Prompt{
		Name:        "build_service",
		Title:       "Build a service",
		Description: "Compose a new service from the org's existing capabilities, dry-run it, and apply it only after the user approves.",
		Arguments: []*sdk.PromptArgument{
			{Name: "goal", Description: "What the service should do, in plain language.", Required: true},
			{Name: "trigger", Description: "How it should start: cron, webhook, slack, telegram, or manual.", Required: false},
		},
	}, func(_ context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
		goal := promptArg(req, "goal", "(ask the user what the service should do)")
		trigger := promptArg(req, "trigger", "(ask the user, or leave it manual for now)")
		return userPrompt("Build a Wolveflake service", `Build a Wolveflake service for this goal:

`+goal+`

How it should start: `+trigger+`

Work in this order:

1. Call list_processors and list_services. Compose from capabilities that already exist; only propose a new processor if nothing fits, and say so explicitly before creating one.
2. Sketch the DAG in plain language and show it to me: each step, its processor, and what it reads from which upstream step. Flag anywhere you had to guess.
3. Check the sketch against the composition rules: a step's output is read by step name exactly as its processor returned it (stepname.result.field for built-in integrations, stepname.field for a custom http processor that returns plain JSON); a step may only read its own direct inputs; use either inputs or dependencies, never both; steps cannot supply literals, so every constant must come from the trigger entrypoint or an earlier step.
4. Dry-run it with run_workflow_once and a realistic entrypoint. Real processors execute, so tell me what side effects that will have BEFORE calling it, and wait for my go-ahead if any step writes somewhere external.
5. Poll get_run until it settles, then show me the per-step outcome.
6. Only after I approve, call apply_service. If a trigger is needed, create it with apply_trigger or create_cron_trigger, leave it disabled, and let me enable it.

Do not call apply_service, apply_trigger, or any delete tool without my explicit approval.`), nil
	})

	srv.AddPrompt(&sdk.Prompt{
		Name:        "debug_run",
		Title:       "Debug a run",
		Description: "Diagnose a failed, stuck, or surprising workflow execution and propose a fix.",
		Arguments: []*sdk.PromptArgument{
			{Name: "workflow_id", Description: "The run (workflow execution) ID to investigate.", Required: true},
			{Name: "symptom", Description: "What looked wrong, if you know.", Required: false},
		},
	}, func(_ context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
		runID := promptArg(req, "workflow_id", "(ask the user for the run ID)")
		symptom := promptArg(req, "symptom", "not stated — establish it from the run state")
		return userPrompt("Debug a Wolveflake run", `Investigate Wolveflake run `+runID+`.

Reported symptom: `+symptom+`

Work in this order:

1. get_run for the step-level snapshot. Identify the first step that is not COMPLETED and treat that one as the fault, not the last step in the graph.
2. get_service for its definition and line the step states up against the DAG.
3. Match the state against the usual causes before guessing:
   - Step stuck in PENDING_INPUTS: an input never finished, or it is a fan-in behind a branch that was not selected. Only the selected arm's steps are ever created, so a shared fan-in downstream of several arms waits forever.
   - Step COMPLETED but downstream got nothing: an input_mappings path is wrong. The path must match what the upstream processor actually returned (built-in integrations wrap their output in "result"; a custom http processor returns its own shape), and a step may only read its own direct inputs.
   - Step FAILED: check on_failure. Unset means the whole run fails.
   - Step SKIPPED: a failure policy chose to continue without its output.
   - "branch X is not configured on a downstream dependency": the dependency names a branch the processor's configuration_values.routes does not declare. The fix usually belongs on the processor.
4. Tell me the single most likely cause, what evidence supports it, and what you would change.
5. If a fix needs verifying, dry-run the corrected definition with run_workflow_once rather than editing the saved service. Call apply_service only after I approve.

If the run is still live and you want it held while we look, ask me first, then use pause_run; resume_run puts it back. Do not cancel_run without my approval — that ends the run.`), nil
	})

	srv.AddPrompt(&sdk.Prompt{
		Name:        "add_ai_routing",
		Title:       "Add AI routing to a service",
		Description: "Insert an AI Router branch point into an existing service and wire each branch to its own arm.",
		Arguments: []*sdk.PromptArgument{
			{Name: "service_id", Description: "The saved service to add routing to.", Required: true},
			{Name: "decision", Description: "What the router should decide, and the outcomes you want.", Required: false},
		},
	}, func(_ context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
		svc := promptArg(req, "service_id", "(ask the user which service)")
		decision := promptArg(req, "decision", "(ask the user what the router should decide and which outcomes it should pick between)")
		return userPrompt("Add AI routing to a Wolveflake service", `Add an AI Router branch point to service `+svc+`.

The decision it should make: `+decision+`

Work in this order:

1. get_service to read the current definition, and list_processors to see whether a suitable ai_router processor already exists.
2. If one is needed, define it as an integration processor with integration "ai_router" and operation "route". Its branch catalog goes in configuration_values.routes as [{"name": ..., "description": ...}] — the catalog lives on the PROCESSOR, not on the step. Set default_route so a failed model call still resolves; it defaults to "continue". The api_key belongs in secret_configuration_values, referencing a managed secret — never inline the key.
3. Wire each branch: the router step is an ordinary step, and each target step declares dependencies: [{step_id: <router>, branches: ["NAME"]}]. A step uses either inputs or dependencies, never both.
4. Give every arm its own terminating step. Only the selected arm's steps are created, so one shared fan-in step downstream of several arms waits forever, and min_ready_inputs will not rescue it — quorum fan-in rejects branch-gated dependencies. List every arm's tail in result_step_ids.
5. Show me the updated definition and which branch leads where.
6. Dry-run with run_workflow_once on an entrypoint that should pick each branch, so we see the routing actually work. Then apply_service only after I approve.

Renaming or removing a branch on the processor breaks any service dependency still naming the old one, so call that out if it applies.`), nil
	})
}

// triggerIDOf returns the trigger ID from a trigger document, accepting both
// proto (trigger_id) and JSON-camel (triggerId) spellings so a document from
// get_trigger/list_triggers can be sent back unchanged.
func triggerIDOf(trigger map[string]any) string {
	for _, k := range []string{"trigger_id", "triggerId"} {
		if id, _ := trigger[k].(string); id != "" {
			return id
		}
	}
	return ""
}

// inlineWorkflowWithoutID returns cfg without its id. The run API reuses a
// stored service when an inline definition names an existing id, silently
// ignoring the definition sent; dropping the id makes it generate a fresh one,
// so an agent iterating on a draft always runs the draft it just sent.
func inlineWorkflowWithoutID(cfg map[string]any) map[string]any {
	if cfg == nil {
		return nil
	}
	out := make(map[string]any, len(cfg))
	for k, v := range cfg {
		if k != "id" {
			out[k] = v
		}
	}
	return out
}
