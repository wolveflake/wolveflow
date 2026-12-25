// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"net/http"
	"os"
	"time"

	"go.uber.org/zap"

	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/server"
	"github.com/wolveflake/wolveflow/go/lambdas/ai_router"
)

const (
	// Environment variable names for the AI router configuration.
	EnvAnthropicAPIKey = "ANTHROPIC_API_KEY"
	EnvAnthropicAPIURL = "ANTHROPIC_API_URL"
	EnvOpenAIAPIKey    = "OPENAI_API_KEY"
	EnvOpenAIAPIURL    = "OPENAI_API_URL"
	EnvRouterProvider  = "ROUTER_DEFAULT_PROVIDER"
	EnvRouterModel     = "ROUTER_DEFAULT_MODEL"
	EnvAnthropicModel  = "ANTHROPIC_DEFAULT_MODEL"
	EnvOpenAIModel     = "OPENAI_DEFAULT_MODEL"

	// DefaultTimeout for the routing decision call.
	DefaultTimeout = 30 * time.Second
)

// AIRouterServiceParams contains the parameters for creating an AIRouterService.
type AIRouterServiceParams struct {
	// Server is the composite server (gRPC + HTTP) to register routes on.
	Server *server.Server

	// Config provides base router configuration. If nil, it is read from
	// environment; per-request processor config overrides it.
	Config *ai_router.RouterConfig
}

// AIRouterService manages the AI router lambda service.
type AIRouterService struct {
	ctx       context.Context
	ctxCancel context.CancelFunc

	handlers *routerHandlers
	config   ai_router.RouterConfig
	log      *zap.SugaredLogger
}

// NewAIRouterService creates and registers the AI router service.
func NewAIRouterService(ctx context.Context, params AIRouterServiceParams) (*AIRouterService, error) {
	serviceCtx, cancel := context.WithCancel(ctx)

	config := buildConfig(params.Config)

	service := &AIRouterService{
		ctx:       serviceCtx,
		ctxCancel: cancel,
		handlers:  newRouterHandlers(config),
		config:    config,
		log:       logger.S(),
	}

	if params.Server != nil && params.Server.HTTPRouter != nil {
		params.Server.HTTPRouter.HandleFunc("/v1/ai_router/lambda", service.handlers.handleLambda).Methods("POST")
		params.Server.HTTPRouter.HandleFunc("/v1/ai_router/health", service.handlers.handleHealth).Methods("GET")
		service.log.Info("Registered AI router HTTP routes")
	}

	service.log.Info("AI router service initialized")
	return service, nil
}

// NewLambdaHandler returns the router's lambda endpoint, the handler served
// at /v1/ai_router/lambda, without registering any routes, so another process
// can serve it in-process. Base configuration comes from config and then the
// same environment variables NewAIRouterService reads.
func NewLambdaHandler(config *ai_router.RouterConfig) http.Handler {
	return http.HandlerFunc(newRouterHandlers(buildConfig(config)).handleLambda)
}

// buildConfig creates a base RouterConfig from params or environment variables.
func buildConfig(providedConfig *ai_router.RouterConfig) ai_router.RouterConfig {
	config := ai_router.RouterConfig{
		Timeout: DefaultTimeout,
	}
	if providedConfig != nil {
		config = *providedConfig
	}

	if apiKey := os.Getenv(EnvAnthropicAPIKey); apiKey != "" {
		config.AnthropicAPIKey = apiKey
	}
	if apiURL := os.Getenv(EnvAnthropicAPIURL); apiURL != "" {
		config.AnthropicAPIUrl = apiURL
	}
	if apiKey := os.Getenv(EnvOpenAIAPIKey); apiKey != "" {
		config.OpenAIAPIKey = apiKey
	}
	if apiURL := os.Getenv(EnvOpenAIAPIURL); apiURL != "" {
		config.OpenAIAPIUrl = apiURL
	}
	if provider := os.Getenv(EnvRouterProvider); provider != "" {
		config.Provider = provider
	} else if config.Provider == "" {
		if config.OpenAIAPIKey != "" && config.AnthropicAPIKey == "" {
			config.Provider = ai_router.ProviderOpenAI
		} else {
			config.Provider = ai_router.ProviderAnthropic
		}
	}
	if model := os.Getenv(EnvAnthropicModel); model != "" && config.Provider != ai_router.ProviderOpenAI {
		config.Model = model
	}
	if model := os.Getenv(EnvOpenAIModel); model != "" && config.Provider == ai_router.ProviderOpenAI {
		config.Model = model
	}
	// ROUTER_DEFAULT_MODEL wins over either provider-specific model.
	if model := os.Getenv(EnvRouterModel); model != "" {
		config.Model = model
	}
	if config.Model == "" {
		if config.Provider == ai_router.ProviderOpenAI {
			config.Model = ai_router.DefaultOpenAIModel
		} else {
			config.Model = ai_router.DefaultAnthropicModel
		}
	}

	return config
}

// Close shuts down the AI router service.
func (s *AIRouterService) Close() error {
	s.log.Info("Shutting down AI router service")
	s.ctxCancel()
	return nil
}
