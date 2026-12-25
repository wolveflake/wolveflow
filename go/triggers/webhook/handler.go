// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"go.uber.org/zap"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/secret"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// TriggerGetter retrieves triggers by ID.
type TriggerGetter interface {
	GetTrigger(ctx context.Context, triggerID string) (*triggers_pb.Trigger, error)
}

// TriggerExecutor executes triggers with a payload.
type TriggerExecutor interface {
	Execute(trigger *triggers_pb.Trigger, payload map[string]interface{}) (*triggers_pb.TriggerExecution, error)
}

// SecretResolver resolves secret values from typed and legacy formats.
type SecretResolver interface {
	ResolveSecret(ctx context.Context, sv *common_pb.SecretValue) (string, error)
	ResolveSecretFromValue(ctx context.Context, v *structpb.Value) (string, error)
}

const (
	// MaxWebhookBodySize is the maximum size of a webhook request body (1 MB).
	MaxWebhookBodySize = 1 << 20
)

// RateLimiter checks whether an operation is allowed under rate limits.
type RateLimiter interface {
	Allow(ctx context.Context, orgID, resource string, tokens int32) (allowed bool, err error)
}

// WebhookHandler handles incoming webhook requests.
type WebhookHandler struct {
	triggerGetter   TriggerGetter
	triggerExecutor TriggerExecutor
	validators      map[string]WebhookValidator
	secretResolver  SecretResolver
	rateLimiter     RateLimiter
	log             *zap.SugaredLogger
}

// WebhookValidator validates and parses webhook requests.
type WebhookValidator interface {
	// ValidateRequest validates the webhook signature/authenticity.
	ValidateRequest(r *http.Request, body []byte, secret string) error
	// ParsePayload extracts the payload from the webhook body.
	ParsePayload(body []byte) (map[string]interface{}, error)
	// ShouldProcess checks if this event should trigger the workflow.
	ShouldProcess(payload map[string]interface{}, eventTypes []string) bool
	// HandleChallenge handles URL verification challenges (e.g., Slack).
	// Returns response bytes if handled, nil otherwise.
	HandleChallenge(body []byte) []byte
}

// NewWebhookHandler creates a new webhook handler.
func NewWebhookHandler(triggerGetter TriggerGetter, triggerExecutor TriggerExecutor, secretResolver SecretResolver, rateLimiter ...RateLimiter) *WebhookHandler {
	if secretResolver == nil {
		secretResolver = &localSecretResolver{resolver: secret.NewResolver(secret.ResolverOptions{})}
	}

	h := &WebhookHandler{
		triggerGetter:   triggerGetter,
		triggerExecutor: triggerExecutor,
		validators:      make(map[string]WebhookValidator),
		secretResolver:  secretResolver,
		log:             logger.S(),
	}
	if len(rateLimiter) > 0 && rateLimiter[0] != nil {
		h.rateLimiter = rateLimiter[0]
	}

	// Register built-in validators
	h.validators["generic"] = &GenericValidator{}
	h.validators["slack"] = NewSlackValidator()
	h.validators["instagram"] = NewInstagramValidator()
	h.validators["snapchat"] = NewSnapchatValidator()
	h.validators["telegram"] = NewTelegramValidator()
	h.validators["whatsapp"] = NewWhatsAppValidator()
	h.validators["github"] = NewGitHubValidator()

	return h
}

// RegisterValidator registers a custom webhook validator.
func (h *WebhookHandler) RegisterValidator(webhookType string, validator WebhookValidator) {
	h.validators[webhookType] = validator
}

// HandleWebhook processes an incoming webhook request.
func (h *WebhookHandler) HandleWebhook(w http.ResponseWriter, r *http.Request, triggerID string) {
	// Read body with size limit
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxWebhookBodySize+1))
	if err != nil {
		h.log.Errorw("Failed to read webhook body", "trigger_id", triggerID, "error", err)
		http.Error(w, "Failed to read body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()
	if len(body) > MaxWebhookBodySize {
		h.log.Warnw("Webhook body too large", "trigger_id", triggerID, "size", len(body))
		http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
		return
	}

	// Get trigger
	trigger, err := h.triggerGetter.GetTrigger(r.Context(), triggerID)
	if err != nil {
		h.log.Warnw("Webhook trigger not found", "trigger_id", triggerID, "error", err)
		http.Error(w, "Trigger not found", http.StatusNotFound)
		return
	}

	// Note: trigger status check is deferred until after challenge handling,
	// so URL verification works for disabled triggers (chicken-and-egg: Slack
	// requires verification before saving, but trigger may not be enabled yet).

	// Rate limit via the ratelimit service (org-scoped, tier-based)
	if h.rateLimiter != nil {
		orgID := trigger.GetTenant().GetOrgId()
		allowed, rlErr := h.rateLimiter.Allow(r.Context(), orgID, "webhook_requests", 1)
		if rlErr != nil {
			h.log.Warnw("Rate limit check failed, allowing request", "trigger_id", triggerID, "error", rlErr)
		} else if !allowed {
			h.log.Warnw("Webhook rate limited", "trigger_id", triggerID, "org_id", orgID)
			http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
			return
		}
	}

	// Check trigger type - accept WEBHOOK, SLACK, INSTAGRAM, and SNAPCHAT
	if trigger.GetType() != triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK &&
		trigger.GetType() != triggers_pb.TriggerType_TRIGGER_TYPE_SLACK &&
		trigger.GetType() != triggers_pb.TriggerType_TRIGGER_TYPE_INSTAGRAM &&
		trigger.GetType() != triggers_pb.TriggerType_TRIGGER_TYPE_SNAPCHAT &&
		trigger.GetType() != triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM &&
		trigger.GetType() != triggers_pb.TriggerType_TRIGGER_TYPE_WHATSAPP {
		h.log.Warnw("Webhook received for non-webhook trigger", "trigger_id", triggerID)
		http.Error(w, "Not a webhook trigger", http.StatusBadRequest)
		return
	}

	// Determine webhook type and config based on trigger type
	var webhookType string
	var secret string
	var eventTypes []string
	var channelIDs []string
	var botUserID string

	if trigger.GetType() == triggers_pb.TriggerType_TRIGGER_TYPE_SLACK {
		webhookType = "slack"
		cfg := trigger.GetSlackConfig()
		if cfg != nil {
			eventTypes = cfg.GetEventTypes()
			channelIDs = cfg.GetChannelIds()
			botUserID = cfg.GetBotUserId()

			if cfg.GetSigningSecret() != nil {
				secret, err = h.secretResolver.ResolveSecret(r.Context(), cfg.GetSigningSecret())
				if err != nil {
					h.log.Warnw("Failed to resolve Slack signing secret",
						"trigger_id", triggerID,
						"error", err)
					http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
					return
				}
			}
		}

		// Backward-compatible fallback for existing configs using configuration_values.
		if secret == "" {
			var resolveErr error
			secret, resolveErr = h.resolveLegacySecret(r.Context(), trigger, "signing_secret")
			if resolveErr != nil {
				h.log.Warnw("Failed to resolve legacy Slack signing secret",
					"trigger_id", triggerID,
					"error", resolveErr)
				http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
				return
			}
		}
	} else if trigger.GetType() == triggers_pb.TriggerType_TRIGGER_TYPE_INSTAGRAM {
		webhookType = "instagram"
		cfg := trigger.GetInstagramConfig()
		if cfg != nil {
			eventTypes = cfg.GetEventTypes()

			if cfg.GetAppSecret() != nil {
				secret, err = h.secretResolver.ResolveSecret(r.Context(), cfg.GetAppSecret())
				if err != nil {
					h.log.Warnw("Failed to resolve Instagram app secret",
						"trigger_id", triggerID,
						"error", err)
					http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
					return
				}
			}
		}

		if secret == "" {
			var resolveErr error
			secret, resolveErr = h.resolveLegacySecret(r.Context(), trigger, "app_secret")
			if resolveErr != nil {
				h.log.Warnw("Failed to resolve legacy Instagram app secret",
					"trigger_id", triggerID,
					"error", resolveErr)
				http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
				return
			}
		}
	} else if trigger.GetType() == triggers_pb.TriggerType_TRIGGER_TYPE_SNAPCHAT {
		webhookType = "snapchat"
		cfg := trigger.GetSnapchatConfig()
		if cfg != nil {
			eventTypes = cfg.GetEventTypes()

			if cfg.GetSigningSecret() != nil {
				secret, err = h.secretResolver.ResolveSecret(r.Context(), cfg.GetSigningSecret())
				if err != nil {
					h.log.Warnw("Failed to resolve Snapchat signing secret",
						"trigger_id", triggerID,
						"error", err)
					http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
					return
				}
			}
		}

		if secret == "" {
			var resolveErr error
			secret, resolveErr = h.resolveLegacySecret(r.Context(), trigger, "signing_secret")
			if resolveErr != nil {
				h.log.Warnw("Failed to resolve legacy Snapchat signing secret",
					"trigger_id", triggerID,
					"error", resolveErr)
				http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
				return
			}
		}
	} else if trigger.GetType() == triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM {
		webhookType = "telegram"
		cfg := trigger.GetTelegramConfig()
		if cfg != nil {
			eventTypes = cfg.GetEventTypes()

			if cfg.GetSecretToken() != nil {
				secret, err = h.secretResolver.ResolveSecret(r.Context(), cfg.GetSecretToken())
				if err != nil {
					h.log.Warnw("Failed to resolve Telegram secret token",
						"trigger_id", triggerID,
						"error", err)
					http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
					return
				}
			}
		}

		if secret == "" {
			var resolveErr error
			secret, resolveErr = h.resolveLegacySecret(r.Context(), trigger, "secret_token")
			if resolveErr != nil {
				h.log.Warnw("Failed to resolve legacy Telegram secret token",
					"trigger_id", triggerID,
					"error", resolveErr)
				http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
				return
			}
		}
	} else if trigger.GetType() == triggers_pb.TriggerType_TRIGGER_TYPE_WHATSAPP {
		webhookType = "whatsapp"
		cfg := trigger.GetWhatsappConfig()
		if cfg != nil {
			eventTypes = cfg.GetEventTypes()

			if cfg.GetAppSecret() != nil {
				secret, err = h.secretResolver.ResolveSecret(r.Context(), cfg.GetAppSecret())
				if err != nil {
					h.log.Warnw("Failed to resolve WhatsApp app secret",
						"trigger_id", triggerID,
						"error", err)
					http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
					return
				}
			}
		}

		if secret == "" {
			var resolveErr error
			secret, resolveErr = h.resolveLegacySecret(r.Context(), trigger, "app_secret")
			if resolveErr != nil {
				h.log.Warnw("Failed to resolve legacy WhatsApp app secret",
					"trigger_id", triggerID,
					"error", resolveErr)
				http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
				return
			}
		}
	} else {
		webhookType = "generic"
		webhookConfig := trigger.GetWebhookConfig()
		if webhookConfig != nil {
			if webhookConfig.GetWebhookType() != "" {
				webhookType = webhookConfig.GetWebhookType()
			}
			eventTypes = webhookConfig.GetEventTypes()

			if webhookConfig.GetSecret() != nil {
				secret, err = h.secretResolver.ResolveSecret(r.Context(), webhookConfig.GetSecret())
				if err != nil {
					h.log.Warnw("Failed to resolve webhook secret",
						"trigger_id", triggerID,
						"error", err)
					http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
					return
				}
			}
		}

		// Backward-compatible fallback for existing configs using configuration_values.
		if secret == "" {
			var resolveErr error
			secret, resolveErr = h.resolveLegacySecret(r.Context(), trigger, "secret")
			if resolveErr != nil {
				h.log.Warnw("Failed to resolve legacy webhook secret",
					"trigger_id", triggerID,
					"error", resolveErr)
				http.Error(w, "Invalid trigger secret configuration", http.StatusBadRequest)
				return
			}
		}
	}

	// Get validator
	validator, ok := h.validators[webhookType]
	if !ok {
		validator = h.validators["generic"]
	}

	// Handle challenge (URL verification)
	if challenge := validator.HandleChallenge(body); challenge != nil {
		h.log.Infow("Handled webhook challenge", "trigger_id", triggerID, "type", webhookType)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(challenge)
		return
	}

	if secret == "" {
		h.log.Warnw("Rejecting webhook request because the trigger has no configured secret",
			"trigger_id", triggerID,
			"type", webhookType)
		http.Error(w, "Trigger secret is required", http.StatusForbidden)
		return
	}

	// Check trigger status (deferred from earlier to allow challenge verification for disabled triggers)
	if trigger.GetStatus() != triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED {
		h.log.Warnw("Webhook received for disabled trigger", "trigger_id", triggerID)
		http.Error(w, "Trigger is disabled", http.StatusForbidden)
		return
	}

	// Validate request
	if err := validator.ValidateRequest(r, body, secret); err != nil {
		h.log.Warnw("Webhook validation failed",
			"trigger_id", triggerID,
			"type", webhookType,
			"error", err)
		http.Error(w, "Validation failed", http.StatusUnauthorized)
		return
	}

	// Parse payload
	payload, err := validator.ParsePayload(body)
	if err != nil {
		h.log.Errorw("Failed to parse webhook payload",
			"trigger_id", triggerID,
			"type", webhookType,
			"error", err)
		http.Error(w, "Invalid payload", http.StatusBadRequest)
		return
	}

	// GitHub keeps the event name in a header; surface it on the payload and
	// acknowledge the "ping" delivery GitHub sends when a webhook is created.
	if webhookType == "github" {
		if event := AnnotateGitHubPayload(payload, r); event == "ping" {
			h.log.Infow("Acknowledged GitHub ping", "trigger_id", triggerID)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"status": "pong"}`))
			return
		}
	}

	// Check event filter (and additional Slack filters for TRIGGER_TYPE_SLACK)
	if trigger.GetType() == triggers_pb.TriggerType_TRIGGER_TYPE_SLACK {
		slackValidator, isSlack := validator.(*SlackValidator)
		if isSlack && !slackValidator.ShouldProcessWithFilters(payload, eventTypes, channelIDs, botUserID) {
			h.log.Infow("Webhook event filtered out",
				"trigger_id", triggerID,
				"type", webhookType)
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"status": "filtered"}`))
			return
		}
	} else if !validator.ShouldProcess(payload, eventTypes) {
		h.log.Infow("Webhook event filtered out",
			"trigger_id", triggerID,
			"type", webhookType)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"status": "filtered"}`))
		return
	}

	// Execute trigger
	h.log.Infow("Processing webhook",
		"trigger_id", triggerID,
		"type", webhookType)

	execution, err := h.triggerExecutor.Execute(trigger, payload)
	if err != nil {
		h.log.Errorw("Webhook execution failed",
			"trigger_id", triggerID,
			"execution_id", execution.GetExecutionId(),
			"error", err)
		http.Error(w, fmt.Sprintf("Execution failed: %v", err), http.StatusInternalServerError)
		return
	}

	// Return success response
	response := map[string]interface{}{
		"status":       "success",
		"execution_id": execution.GetExecutionId(),
		"workflow_id":  execution.GetWorkflowId(),
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(response)
}

// GenericValidator validates generic webhook requests using HMAC-SHA256 when a secret is configured.
type GenericValidator struct{}

const (
	// GenericSignatureHeader is the header for HMAC-SHA256 signature on generic webhooks.
	GenericSignatureHeader = "X-Webhook-Signature"
)

// ValidateRequest validates the request using HMAC-SHA256 if a secret is configured.
func (v *GenericValidator) ValidateRequest(r *http.Request, body []byte, secret string) error {
	if secret == "" {
		return nil
	}

	signature := r.Header.Get(GenericSignatureHeader)
	if signature == "" {
		return fmt.Errorf("missing %s header", GenericSignatureHeader)
	}

	// Support "sha256=<hex>" prefix format (like GitHub) or raw hex
	sigHex := signature
	if strings.HasPrefix(signature, "sha256=") {
		sigHex = strings.TrimPrefix(signature, "sha256=")
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expectedSig := hex.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(sigHex), []byte(expectedSig)) {
		return fmt.Errorf("signature mismatch")
	}

	return nil
}

// ParsePayload parses JSON body.
func (v *GenericValidator) ParsePayload(body []byte) (map[string]interface{}, error) {
	var payload map[string]interface{}
	if len(body) == 0 {
		return map[string]interface{}{}, nil
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	return payload, nil
}

// ShouldProcess always returns true for generic webhooks.
func (v *GenericValidator) ShouldProcess(payload map[string]interface{}, eventTypes []string) bool {
	return true
}

// HandleChallenge returns nil (no challenge handling for generic webhooks).
func (v *GenericValidator) HandleChallenge(body []byte) []byte {
	return nil
}

func (h *WebhookHandler) resolveLegacySecret(ctx context.Context, trigger *triggers_pb.Trigger, field string) (string, error) {
	cv := trigger.GetConfigurationValues()
	if cv == nil {
		return "", nil
	}

	v, ok := cv.GetFields()[field]
	if !ok {
		return "", nil
	}

	return h.secretResolver.ResolveSecretFromValue(ctx, v)
}

type localSecretResolver struct {
	resolver *secret.Resolver
}

func (r *localSecretResolver) ResolveSecret(ctx context.Context, sv *common_pb.SecretValue) (string, error) {
	return r.resolver.ResolveSecret(ctx, sv)
}

func (r *localSecretResolver) ResolveSecretFromValue(ctx context.Context, v *structpb.Value) (string, error) {
	return r.resolver.ResolveSecretFromValue(ctx, v)
}
