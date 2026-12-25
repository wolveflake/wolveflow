// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Package integrations is the single source of truth for everything Wolveflow
// knows about each third-party integration we support: which lambda hosts it,
// what operations it exposes, what config + secret fields the user must set on
// the Processor, and how (if at all) its access_token gets refreshed.
//
// Integrations outside this package register themselves with Register; downstream code (processor
// router, lazy refresh layer, frontend "Add Integration Processor" form) all
// read from this registry instead of hard-coding integration names.
package integrations

import (
	"fmt"
	"strings"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

// Definition is the static description of an integration.
type Definition struct {
	// Name is the registry key (matches Processor.IntegrationProcessor.integration).
	Name string

	// DisplayName is the human-readable label used in UI.
	DisplayName string

	// LambdaTarget is the cluster-internal URL of the connector lambda's
	// /v1/<name>/lambda endpoint. Resolved by the processor router.
	LambdaTarget string

	// Operations is the set of operation names the connector accepts.
	// Used for validation and the UI's operation dropdown. The connector
	// itself does the dispatch on operation; the registry just enumerates
	// what's valid.
	Operations []string

	// ConfigSchema declares non-secret config fields the user must/may
	// populate on the Processor's configuration_values. e.g. ig_user_id
	// for instagram_poster.
	ConfigSchema map[string]*model_pb.FieldSchema

	// SecretSchema declares secret config fields (access_token, optional
	// refresh creds). The frontend renders these as masked inputs.
	SecretSchema map[string]*model_pb.FieldSchema

	// RefreshStrategy controls the lazy-refresh layer's behavior:
	//   NONE              — token never refreshes (Telegram bot, OpenAI API key)
	//   OAUTH2_REFRESH    — standard grant_type=refresh_token (Dropbox, Slack, Snapchat)
	//   CUSTOM_LONG_LIVED — provider-specific endpoint (Instagram /refresh_access_token)
	RefreshStrategy model_pb.RefreshStrategy

	// AccessTokenSecretKey is the key under secret_configuration_values that
	// holds the bearer token. Almost always "access_token", but Telegram bots
	// use "bot_token" and OpenAI uses "api_key".
	AccessTokenSecretKey string

	// Refresher renews the access token when RefreshStrategy is not NONE.
	// Nil means the token is never refreshed automatically.
	Refresher Refresher
}

// FieldStr is a small helper for declaring a string FieldSchema in the
// registry literals below.
func FieldStr(required bool, description string) *model_pb.FieldSchema {
	return &model_pb.FieldSchema{
		Type:        "string",
		Required:    required,
		Description: description,
	}
}

// FieldSecret is a small helper for declaring a "secret"-typed FieldSchema.
// The frontend renders type=="secret" fields with masked input + the
// "How to get this token" helper link.
func FieldSecret(required bool, description string) *model_pb.FieldSchema {
	return &model_pb.FieldSchema{
		Type:        "secret",
		Required:    required,
		Description: description,
	}
}

// registry holds all known integrations keyed by Name.
// registry holds the integrations this build supports. The open-source
// runtime ships only ai_router, which it serves in-process; other builds add
// their connectors with Register at init.
var registry = map[string]*Definition{
	"ai_router": {
		Name:                 "ai_router",
		DisplayName:          "AI Router (Agentic Routing)",
		LambdaTarget:         "http://ai-router:9080/v1/ai_router/lambda",
		Operations:           []string{"route"},
		AccessTokenSecretKey: "api_key",
		ConfigSchema: map[string]*model_pb.FieldSchema{
			"provider":    FieldStr(false, "AI provider: openai, anthropic, or mock (deterministic word matching against route descriptions; no API key, for tests and demos). Existing configurations without this field use anthropic."),
			"model":       FieldStr(false, "Provider-specific model for the routing decision. Defaults to gpt-4.1-mini for OpenAI or claude-haiku-4-5 for Anthropic."),
			"instruction": FieldStr(false, "General routing policy applied to every branch decision."),
			"routes": {
				Type:        "array",
				Required:    true,
				Description: "Named branches: [{\"name\": \"faq\", \"description\": \"when to pick this\"}]. Workflow steps expose these as connectable handles.",
			},
			"default_route": FieldStr(false, "Branch name selected if the model call fails or returns an invalid choice. Defaults to \"continue\"."),
		},
		SecretSchema: map[string]*model_pb.FieldSchema{
			"api_key": FieldSecret(true, "API key for the selected provider. Use an OpenAI key for openai or an Anthropic key for anthropic; mock needs none."),
		},
		RefreshStrategy: model_pb.RefreshStrategy_REFRESH_STRATEGY_NONE,
	},
}

// Register adds an integration to the registry. Call it from an init
// function, before any processor is resolved: the registry is not locked.
// It panics on an empty or duplicate name, which is a programming error.
func Register(def *Definition) {
	if def == nil || def.Name == "" {
		panic("integrations: Register needs a named definition")
	}
	if registry[def.Name] != nil {
		panic(fmt.Sprintf("integrations: %q registered twice", def.Name))
	}
	registry[def.Name] = def
}

// Get returns the Definition for the named integration, or nil if unknown.
func Get(name string) *Definition {
	return registry[name]
}

// SetLambdaTargets overrides LambdaTarget for the named integrations, for
// runtimes where connector lambdas are not reachable at their cluster-internal
// addresses (for example a local single-process runtime). Unknown names or
// empty URLs are rejected and nothing is changed. It must be called during
// startup, before any processor is resolved.
func SetLambdaTargets(targets map[string]string) error {
	for name, url := range targets {
		if registry[name] == nil {
			return fmt.Errorf("unknown integration %q", name)
		}
		if strings.TrimSpace(url) == "" {
			return fmt.Errorf("integration %q: empty lambda URL", name)
		}
	}
	for name, url := range targets {
		def := *registry[name]
		def.LambdaTarget = strings.TrimSpace(url)
		registry[name] = &def
	}
	return nil
}

// All returns the registry, keyed by integration name. Callers MUST NOT
// mutate the returned map or its values.
func All() map[string]*Definition {
	return registry
}

// Names returns the set of registered integration names. Useful for
// dropdowns / validation.
func Names() []string {
	out := make([]string, 0, len(registry))
	for name := range registry {
		out = append(out, name)
	}
	return out
}
