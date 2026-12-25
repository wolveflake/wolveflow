// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/secret"
	"github.com/wolveflake/wolveflow/go/configs"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// triggerServer implements the TriggerServiceServer interface.
type triggerServer struct {
	triggers_pb.UnimplementedTriggerServiceServer
	service *TriggerService
	log     *zap.SugaredLogger
}

// newTriggerServer creates a new trigger server.
func newTriggerServer(service *TriggerService) *triggerServer {
	return &triggerServer{
		service: service,
		log:     service.log,
	}
}

// CreateTrigger creates a new trigger configuration.
func (s *triggerServer) CreateTrigger(ctx context.Context, req *triggers_pb.CreateTriggerRequest) (*triggers_pb.CreateTriggerResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	trigger := req.GetTrigger()
	if trigger == nil {
		return nil, fmt.Errorf("trigger is required")
	}

	if tenant, err := auth.MustGetTenant(ctx); err == nil {
		if trigger.GetOwner() == "" {
			trigger.Owner = tenant.GetUserId()
		}
	}

	// Generate trigger ID if not provided
	if trigger.GetTriggerId() == "" {
		id, err := s.generateID(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to generate trigger ID: %w", err)
		}
		trigger.TriggerId = id
	}

	// Set timestamps
	now := time.Now().UnixMilli()
	trigger.Ctime = now
	trigger.Mtime = now

	// Set default status if not specified
	if trigger.GetStatus() == triggers_pb.TriggerStatus_TRIGGER_STATUS_UNSPECIFIED {
		trigger.Status = triggers_pb.TriggerStatus_TRIGGER_STATUS_DISABLED
	}

	// Validate trigger configuration
	if err := s.validateTrigger(trigger); err != nil {
		return nil, err
	}
	if err := s.checkURLPathUniqueness(ctx, trigger); err != nil {
		return nil, err
	}
	if err := s.materializeTriggerSecrets(ctx, trigger); err != nil {
		return nil, err
	}

	// Store the trigger
	created, err := s.service.triggerStore.CreateTrigger(ctx, trigger)
	if err != nil {
		return nil, fmt.Errorf("failed to create trigger: %w", err)
	}

	// If enabled and cron type, schedule it
	if created.GetStatus() == triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED &&
		created.GetType() == triggers_pb.TriggerType_TRIGGER_TYPE_CRON &&
		s.service.cronScheduler != nil {
		if err := s.service.cronScheduler.AddTrigger(created); err != nil {
			s.log.Warnw("Failed to schedule cron trigger", "trigger_id", created.GetTriggerId(), "error", err)
		}
	}

	s.log.Infow("Created trigger", "trigger_id", created.GetTriggerId(), "name", created.GetName())

	return &triggers_pb.CreateTriggerResponse{Trigger: created}, nil
}

// GetTrigger retrieves a trigger by ID.
func (s *triggerServer) GetTrigger(ctx context.Context, req *triggers_pb.GetTriggerRequest) (*triggers_pb.GetTriggerResponse, error) {
	trigger, err := s.service.triggerStore.GetTrigger(ctx, req.GetTriggerId())
	if err != nil {
		return nil, err
	}

	resp := &triggers_pb.GetTriggerResponse{
		Trigger:     trigger,
		RuntimeInfo: s.buildRuntimeInfo(trigger),
	}

	return resp, nil
}

// UpdateTrigger updates an existing trigger configuration.
func (s *triggerServer) UpdateTrigger(ctx context.Context, req *triggers_pb.UpdateTriggerRequest) (*triggers_pb.UpdateTriggerResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	trigger := req.GetTrigger()
	if trigger == nil {
		return nil, fmt.Errorf("trigger is required")
	}

	// Update modification time
	trigger.Mtime = time.Now().UnixMilli()

	// Validate trigger configuration
	if err := s.validateTrigger(trigger); err != nil {
		return nil, err
	}
	if err := s.checkURLPathUniqueness(ctx, trigger); err != nil {
		return nil, err
	}
	if err := s.materializeTriggerSecrets(ctx, trigger); err != nil {
		return nil, err
	}

	// Update the trigger
	updated, err := s.service.triggerStore.UpdateTrigger(ctx, trigger)
	if err != nil {
		return nil, fmt.Errorf("failed to update trigger: %w", err)
	}

	// Update cron schedule if applicable
	if s.service.cronScheduler != nil && updated.GetType() == triggers_pb.TriggerType_TRIGGER_TYPE_CRON {
		if updated.GetStatus() == triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED {
			if err := s.service.cronScheduler.UpdateTrigger(updated); err != nil {
				s.log.Warnw("Failed to update cron trigger schedule", "trigger_id", updated.GetTriggerId(), "error", err)
			}
		} else {
			s.service.cronScheduler.RemoveTrigger(updated.GetTriggerId())
		}
	}

	s.log.Infow("Updated trigger", "trigger_id", updated.GetTriggerId())

	return &triggers_pb.UpdateTriggerResponse{Trigger: updated}, nil
}

// DeleteTrigger removes a trigger configuration.
func (s *triggerServer) DeleteTrigger(ctx context.Context, req *triggers_pb.DeleteTriggerRequest) (*triggers_pb.DeleteTriggerResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	triggerID := req.GetTriggerId()

	// Remove from cron scheduler if applicable
	if s.service.cronScheduler != nil {
		s.service.cronScheduler.RemoveTrigger(triggerID)
	}

	// Delete from store
	if err := s.service.triggerStore.DeleteTrigger(ctx, triggerID); err != nil {
		return nil, fmt.Errorf("failed to delete trigger: %w", err)
	}

	s.log.Infow("Deleted trigger", "trigger_id", triggerID)

	return &triggers_pb.DeleteTriggerResponse{}, nil
}

// ListTriggers returns all triggers matching the filter criteria.
func (s *triggerServer) ListTriggers(ctx context.Context, req *triggers_pb.ListTriggersRequest) (*triggers_pb.ListTriggersResponse, error) {
	filter := &TriggerFilter{
		Type:          req.GetType(),
		Status:        req.GetStatus(),
		WorkflowCfgID: req.GetWorkflowCfgId(),
		Tags:          req.GetTags(),
		PageSize:      int(req.GetPageSize()),
		PageToken:     req.GetPageToken(),
	}

	triggers, err := s.service.triggerStore.ListTriggers(ctx, filter)
	if err != nil {
		return nil, err
	}

	return &triggers_pb.ListTriggersResponse{
		Triggers:   triggers,
		TotalCount: int32(len(triggers)),
	}, nil
}

// EnableTrigger activates a trigger.
func (s *triggerServer) EnableTrigger(ctx context.Context, req *triggers_pb.EnableTriggerRequest) (*triggers_pb.EnableTriggerResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	trigger, err := s.service.triggerStore.GetTrigger(ctx, req.GetTriggerId())
	if err != nil {
		return nil, err
	}

	if !hasWorkflowReference(trigger) {
		return nil, fmt.Errorf("enabled trigger requires workflow_cfg_id or workflow_cfg")
	}

	trigger.Status = triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED
	trigger.Mtime = time.Now().UnixMilli()
	if err := s.validateTrigger(trigger); err != nil {
		return nil, err
	}

	updated, err := s.service.triggerStore.UpdateTrigger(ctx, trigger)
	if err != nil {
		return nil, fmt.Errorf("failed to enable trigger: %w", err)
	}

	// Schedule cron trigger if applicable
	if s.service.cronScheduler != nil && updated.GetType() == triggers_pb.TriggerType_TRIGGER_TYPE_CRON {
		if err := s.service.cronScheduler.AddTrigger(updated); err != nil {
			s.log.Warnw("Failed to schedule cron trigger", "trigger_id", updated.GetTriggerId(), "error", err)
		}
	}

	s.log.Infow("Enabled trigger", "trigger_id", updated.GetTriggerId())

	return &triggers_pb.EnableTriggerResponse{Trigger: updated}, nil
}

// DisableTrigger deactivates a trigger.
func (s *triggerServer) DisableTrigger(ctx context.Context, req *triggers_pb.DisableTriggerRequest) (*triggers_pb.DisableTriggerResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	trigger, err := s.service.triggerStore.GetTrigger(ctx, req.GetTriggerId())
	if err != nil {
		return nil, err
	}

	trigger.Status = triggers_pb.TriggerStatus_TRIGGER_STATUS_DISABLED
	trigger.Mtime = time.Now().UnixMilli()

	updated, err := s.service.triggerStore.UpdateTrigger(ctx, trigger)
	if err != nil {
		return nil, fmt.Errorf("failed to disable trigger: %w", err)
	}

	// Remove from cron scheduler if applicable
	if s.service.cronScheduler != nil {
		s.service.cronScheduler.RemoveTrigger(updated.GetTriggerId())
	}

	s.log.Infow("Disabled trigger", "trigger_id", updated.GetTriggerId())

	return &triggers_pb.DisableTriggerResponse{Trigger: updated}, nil
}

// ListTriggerExecutions returns the execution history for a trigger.
func (s *triggerServer) ListTriggerExecutions(ctx context.Context, req *triggers_pb.ListTriggerExecutionsRequest) (*triggers_pb.ListTriggerExecutionsResponse, error) {
	filter := &ExecutionFilter{
		StartTime: req.GetStartTime(),
		EndTime:   req.GetEndTime(),
		Status:    req.GetStatus(),
		PageSize:  int(req.GetPageSize()),
		PageToken: req.GetPageToken(),
	}

	executions, err := s.service.triggerStore.ListExecutions(ctx, req.GetTriggerId(), filter)
	if err != nil {
		return nil, err
	}

	return &triggers_pb.ListTriggerExecutionsResponse{
		Executions: executions,
		TotalCount: int32(len(executions)),
	}, nil
}

// InvokeWebhook processes an incoming webhook.
func (s *triggerServer) InvokeWebhook(ctx context.Context, req *triggers_pb.InvokeWebhookRequest) (*triggers_pb.InvokeWebhookResponse, error) {
	trigger, err := s.service.triggerStore.GetTrigger(ctx, req.GetTriggerId())
	if err != nil {
		return nil, fmt.Errorf("trigger not found: %w", err)
	}

	if trigger.GetStatus() != triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED {
		return nil, fmt.Errorf("trigger is not enabled")
	}

	switch trigger.GetType() {
	case triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
		triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM,
		triggers_pb.TriggerType_TRIGGER_TYPE_INSTAGRAM,
		triggers_pb.TriggerType_TRIGGER_TYPE_SNAPCHAT,
		triggers_pb.TriggerType_TRIGGER_TYPE_WHATSAPP:
		// OK — webhook-based trigger
	default:
		return nil, fmt.Errorf("trigger is not a webhook trigger")
	}

	// Convert payload to map
	var payload map[string]interface{}
	if req.GetPayload() != nil {
		payload = req.GetPayload().AsMap()
	}

	// Execute the trigger
	execution, err := s.service.executor.Execute(ctx, trigger, payload)
	if err != nil {
		return &triggers_pb.InvokeWebhookResponse{Execution: execution}, err
	}

	return &triggers_pb.InvokeWebhookResponse{Execution: execution}, nil
}

// ManualTrigger executes a trigger manually.
func (s *triggerServer) ManualTrigger(ctx context.Context, req *triggers_pb.ManualTriggerRequest) (*triggers_pb.ManualTriggerResponse, error) {
	trigger, err := s.service.triggerStore.GetTrigger(ctx, req.GetTriggerId())
	if err != nil {
		return nil, fmt.Errorf("trigger not found: %w", err)
	}

	// Build payload
	var payload map[string]interface{}
	if req.GetEntrypointOverride() != nil {
		payload = req.GetEntrypointOverride().AsMap()
	} else {
		payload = map[string]interface{}{
			"trigger_type": "manual",
			"trigger_id":   trigger.GetTriggerId(),
			"trigger_name": trigger.GetName(),
		}
	}

	// Execute the trigger
	execution, err := s.service.executor.Execute(ctx, trigger, payload)
	if err != nil {
		return &triggers_pb.ManualTriggerResponse{Execution: execution}, err
	}

	return &triggers_pb.ManualTriggerResponse{Execution: execution}, nil
}

// Helper methods

func (s *triggerServer) generateID(ctx context.Context) (string, error) {
	if s.service.idGeneratorStore != nil {
		resp, err := s.service.idGeneratorStore.Next(ctx, &services_pb.NextIdRequest{})
		if err != nil {
			return "", err
		}
		return resp.GetId(), nil
	}
	return fmt.Sprintf("trigger-%d", time.Now().UnixNano()), nil
}

func (s *triggerServer) materializeTriggerSecrets(ctx context.Context, trigger *triggers_pb.Trigger) error {
	if err := s.materializeTriggerConfigSecrets(ctx, trigger); err != nil {
		return err
	}
	return s.materializeTriggerWorkflowSecrets(ctx, trigger)
}

// materializeTriggerWorkflowSecrets stores plaintext secrets of processors
// defined inline in the trigger's inline workflow, so the saved trigger never
// carries a secret value. They are kept under the trigger's managed secret,
// keyed by step path and field.
func (s *triggerServer) materializeTriggerWorkflowSecrets(ctx context.Context, trigger *triggers_pb.Trigger) error {
	wf := trigger.GetWorkflowCfg()
	if wf == nil {
		return nil
	}
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return err
	}
	return configs.WalkInlineProcessors(wf, func(path []string, p *model_pb.Processor) error {
		for field, sv := range p.GetSecretConfigurationValues() {
			key := strings.Join(append(append([]string(nil), path...), field), "-")
			ref, err := s.materializeSecretValue(ctx, tenant.GetOrgId(), trigger.GetTriggerId(), key, sv)
			if err != nil {
				return err
			}
			p.SecretConfigurationValues[field] = ref
		}
		return nil
	})
}

func (s *triggerServer) materializeTriggerConfigSecrets(ctx context.Context, trigger *triggers_pb.Trigger) error {
	if trigger == nil {
		return nil
	}

	tenant, err := auth.MustGetTenant(ctx)
	if err != nil {
		return err
	}

	switch trigger.GetType() {
	case triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK:
		cfg := trigger.GetWebhookConfig()
		if cfg == nil {
			return nil
		}
		secretValue, err := s.materializeSecretValue(ctx, tenant.GetOrgId(), trigger.GetTriggerId(), "webhook_secret", cfg.GetSecret())
		if err != nil {
			return err
		}
		cfg.Secret = secretValue
	case triggers_pb.TriggerType_TRIGGER_TYPE_SLACK:
		cfg := trigger.GetSlackConfig()
		if cfg == nil {
			return nil
		}
		secretValue, err := s.materializeSecretValue(ctx, tenant.GetOrgId(), trigger.GetTriggerId(), "slack_signing_secret", cfg.GetSigningSecret())
		if err != nil {
			return err
		}
		cfg.SigningSecret = secretValue
	case triggers_pb.TriggerType_TRIGGER_TYPE_WHATSAPP:
		cfg := trigger.GetWhatsappConfig()
		if cfg == nil {
			return nil
		}
		secretValue, err := s.materializeSecretValue(ctx, tenant.GetOrgId(), trigger.GetTriggerId(), "whatsapp_app_secret", cfg.GetAppSecret())
		if err != nil {
			return err
		}
		cfg.AppSecret = secretValue
	case triggers_pb.TriggerType_TRIGGER_TYPE_INSTAGRAM:
		cfg := trigger.GetInstagramConfig()
		if cfg == nil {
			return nil
		}
		secretValue, err := s.materializeSecretValue(ctx, tenant.GetOrgId(), trigger.GetTriggerId(), "instagram_app_secret", cfg.GetAppSecret())
		if err != nil {
			return err
		}
		cfg.AppSecret = secretValue
	case triggers_pb.TriggerType_TRIGGER_TYPE_SNAPCHAT:
		cfg := trigger.GetSnapchatConfig()
		if cfg == nil {
			return nil
		}
		secretValue, err := s.materializeSecretValue(ctx, tenant.GetOrgId(), trigger.GetTriggerId(), "snapchat_signing_secret", cfg.GetSigningSecret())
		if err != nil {
			return err
		}
		cfg.SigningSecret = secretValue
	case triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM:
		cfg := trigger.GetTelegramConfig()
		if cfg == nil {
			return nil
		}
		secretValue, err := s.materializeSecretValue(ctx, tenant.GetOrgId(), trigger.GetTriggerId(), "telegram_secret_token", cfg.GetSecretToken())
		if err != nil {
			return err
		}
		cfg.SecretToken = secretValue
	}

	return nil
}

func (s *triggerServer) materializeSecretValue(ctx context.Context, orgID, triggerID, key string, sv *common_pb.SecretValue) (*common_pb.SecretValue, error) {
	if sv == nil {
		return nil, nil
	}

	src, ok := sv.GetSource().(*common_pb.SecretValue_Text)
	if !ok {
		return sv, nil
	}
	if s.service.secretStore == nil {
		return nil, fmt.Errorf("secret service client is required for plaintext trigger secrets")
	}

	secretName := secret.BuildManagedSecretName("wf", "trigger", triggerID)
	secretKey := secret.NormalizeSecretKey(key)
	upsertResp, err := s.service.secretStore.UpsertSecret(ctx, &services_pb.UpsertSecretRequest{
		Name:  secretName,
		Key:   secretKey,
		Value: src.Text,
	})
	if err != nil {
		return nil, fmt.Errorf("persist trigger secret %q: %w", key, err)
	}
	if upsertResp.GetRef() == nil {
		return nil, fmt.Errorf("persist trigger secret %q: empty ref response", key)
	}

	return &common_pb.SecretValue{
		Source: &common_pb.SecretValue_K8SSecretRef{
			K8SSecretRef: upsertResp.GetRef(),
		},
	}, nil
}

// checkURLPathUniqueness verifies that the trigger's custom URL path is not already
// used by another trigger in the same org.
func (s *triggerServer) checkURLPathUniqueness(ctx context.Context, trigger *triggers_pb.Trigger) error {
	customPath := GetCustomURLPath(trigger)
	if customPath == "" {
		return nil
	}

	existing, err := s.service.triggerStore.ListTriggers(ctx, &TriggerFilter{})
	if err != nil {
		return fmt.Errorf("failed to check URL path uniqueness: %w", err)
	}

	for _, t := range existing {
		if t.GetTriggerId() == trigger.GetTriggerId() {
			continue // skip self (for updates)
		}
		if GetCustomURLPath(t) == customPath {
			return fmt.Errorf("url path %q is already used by trigger %q", customPath, t.GetTriggerId())
		}
	}
	return nil
}

func (s *triggerServer) validateTrigger(trigger *triggers_pb.Trigger) error {
	if trigger.GetName() == "" {
		return fmt.Errorf("trigger name is required")
	}

	if trigger.GetType() == triggers_pb.TriggerType_TRIGGER_TYPE_UNSPECIFIED {
		return fmt.Errorf("trigger type is required")
	}

	// Validate type-specific config
	switch trigger.GetType() {
	case triggers_pb.TriggerType_TRIGGER_TYPE_CRON:
		if trigger.GetCronConfig() == nil {
			return fmt.Errorf("cron_config is required for cron triggers")
		}
		if trigger.GetCronConfig().GetCronExpression() == "" {
			return fmt.Errorf("cron_expression is required")
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK:
		cfg := trigger.GetWebhookConfig()
		if cfg == nil {
			return fmt.Errorf("webhook_config is required for webhook triggers")
		}
		if err := requireSecretValue("webhook", cfg.GetSecret()); err != nil {
			return err
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_SLACK:
		if trigger.GetSlackConfig() == nil {
			return fmt.Errorf("slack_config is required for slack triggers")
		}
		if err := requireSecretValue("Slack signing", trigger.GetSlackConfig().GetSigningSecret()); err != nil {
			return err
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_INSTAGRAM:
		if trigger.GetInstagramConfig() == nil {
			return fmt.Errorf("instagram_config is required for instagram triggers")
		}
		if err := requireSecretValue("Instagram app", trigger.GetInstagramConfig().GetAppSecret()); err != nil {
			return err
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_SNAPCHAT:
		if trigger.GetSnapchatConfig() == nil {
			return fmt.Errorf("snapchat_config is required for snapchat triggers")
		}
		if err := requireSecretValue("Snapchat signing", trigger.GetSnapchatConfig().GetSigningSecret()); err != nil {
			return err
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM:
		if trigger.GetTelegramConfig() == nil {
			return fmt.Errorf("telegram_config is required for telegram triggers")
		}
		if err := requireSecretValue("Telegram secret token", trigger.GetTelegramConfig().GetSecretToken()); err != nil {
			return err
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_WHATSAPP:
		if trigger.GetWhatsappConfig() == nil {
			return fmt.Errorf("whatsapp_config is required for whatsapp triggers")
		}
		if err := requireSecretValue("WhatsApp app", trigger.GetWhatsappConfig().GetAppSecret()); err != nil {
			return err
		}
	}

	// Webhook-type triggers must have a url_path set.
	switch trigger.GetType() {
	case triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
		triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM,
		triggers_pb.TriggerType_TRIGGER_TYPE_INSTAGRAM,
		triggers_pb.TriggerType_TRIGGER_TYPE_SNAPCHAT,
		triggers_pb.TriggerType_TRIGGER_TYPE_WHATSAPP:
		if GetCustomURLPath(trigger) == "" {
			generated := generateURLPathFromName(trigger.GetName())
			if generated != "" {
				SetCustomURLPath(trigger, generated)
			}
		}
	}

	if trigger.GetStatus() == triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED && !hasWorkflowReference(trigger) {
		return fmt.Errorf("enabled trigger requires workflow_cfg_id or workflow_cfg")
	}

	return nil
}

func hasWorkflowReference(trigger *triggers_pb.Trigger) bool {
	return trigger.GetWorkflowCfgId() != "" || trigger.GetWorkflowCfg() != nil
}

func requireSecretValue(name string, sv *common_pb.SecretValue) error {
	if sv == nil {
		return fmt.Errorf("%s secret is required", name)
	}
	if err := secret.ValidateSecretValue(sv); err != nil {
		return fmt.Errorf("invalid %s secret configuration: %w", name, err)
	}
	return nil
}

// buildRuntimeInfo constructs type-specific runtime information for a trigger.
func (s *triggerServer) buildRuntimeInfo(trigger *triggers_pb.Trigger) *triggers_pb.TriggerRuntimeInfo {
	switch trigger.GetType() {
	case triggers_pb.TriggerType_TRIGGER_TYPE_CRON:
		return s.buildCronRuntimeInfo(trigger)
	case triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK:
		return &triggers_pb.TriggerRuntimeInfo{
			Info: &triggers_pb.TriggerRuntimeInfo_Webhook{
				Webhook: &triggers_pb.WebhookRuntimeInfo{
					WebhookUrl: s.buildWebhookURL(trigger),
				},
			},
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_SLACK:
		return &triggers_pb.TriggerRuntimeInfo{
			Info: &triggers_pb.TriggerRuntimeInfo_Slack{
				Slack: &triggers_pb.SlackRuntimeInfo{
					WebhookUrl: s.buildWebhookURL(trigger),
				},
			},
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM,
		triggers_pb.TriggerType_TRIGGER_TYPE_INSTAGRAM,
		triggers_pb.TriggerType_TRIGGER_TYPE_SNAPCHAT,
		triggers_pb.TriggerType_TRIGGER_TYPE_WHATSAPP:
		return &triggers_pb.TriggerRuntimeInfo{
			Info: &triggers_pb.TriggerRuntimeInfo_Webhook{
				Webhook: &triggers_pb.WebhookRuntimeInfo{
					WebhookUrl: s.buildWebhookURL(trigger),
				},
			},
		}
	default:
		return nil
	}
}

// buildCronRuntimeInfo constructs runtime information for cron triggers.
func (s *triggerServer) buildCronRuntimeInfo(trigger *triggers_pb.Trigger) *triggers_pb.TriggerRuntimeInfo {
	info := &triggers_pb.CronRuntimeInfo{}

	// Get next fire time from scheduler if available
	if s.service.cronScheduler != nil {
		if nextTime, ok := s.service.cronScheduler.GetNextRunTime(trigger.GetTriggerId()); ok {
			info.NextFireTime = nextTime.UnixMilli()
		}
	}

	// TODO: Get last fire time from execution history if needed

	return &triggers_pb.TriggerRuntimeInfo{
		Info: &triggers_pb.TriggerRuntimeInfo_Cron{
			Cron: info,
		},
	}
}

// buildWebhookURL constructs the webhook URL for a trigger.
func (s *triggerServer) buildWebhookURL(trigger *triggers_pb.Trigger) string {
	// Get custom URL path from config if available
	urlPath := s.getURLPathFromTrigger(trigger)

	// Use external base URL if configured (for production)
	if s.service.externalBaseURL != "" {
		return s.service.externalBaseURL + urlPath
	}

	// Fall back to HTTP address (for local development)
	if s.service.httpAddr != "" {
		return "http://" + s.service.httpAddr + urlPath
	}

	// Return just the path if no address is available
	return urlPath
}

// GetCustomURLPath extracts the user-entered custom URL path from the trigger config.
// Returns "" if no custom path is set.
func GetCustomURLPath(trigger *triggers_pb.Trigger) string {
	switch trigger.GetType() {
	case triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK:
		if cfg := trigger.GetWebhookConfig(); cfg != nil {
			return cfg.GetUrlPath()
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_SLACK:
		if cfg := trigger.GetSlackConfig(); cfg != nil {
			return cfg.GetUrlPath()
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM:
		if cfg := trigger.GetTelegramConfig(); cfg != nil {
			return cfg.GetUrlPath()
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_INSTAGRAM:
		if cfg := trigger.GetInstagramConfig(); cfg != nil {
			return cfg.GetUrlPath()
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_SNAPCHAT:
		if cfg := trigger.GetSnapchatConfig(); cfg != nil {
			return cfg.GetUrlPath()
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_WHATSAPP:
		if cfg := trigger.GetWhatsappConfig(); cfg != nil {
			return cfg.GetUrlPath()
		}
	}
	return ""
}

// getURLPathFromTrigger returns the routable URL path for the trigger.
// Custom paths are namespaced by org: /v1/hooks/{org_id}{custom_path}.
// Returns empty string if no custom path or org_id is set.
func (s *triggerServer) getURLPathFromTrigger(trigger *triggers_pb.Trigger) string {
	orgID := trigger.GetTenant().GetOrgId()
	if orgID == "" {
		return ""
	}
	// Prefer custom url_path if set
	if customPath := GetCustomURLPath(trigger); customPath != "" {
		return fmt.Sprintf("/v1/hooks/%s%s", orgID, customPath)
	}
	// Default: /v1/hooks/{org_id}/{trigger_id}
	return fmt.Sprintf("/v1/hooks/%s/%s", orgID, trigger.GetTriggerId())
}

// SetCustomURLPath sets the custom URL path on the trigger's type-specific config.
func SetCustomURLPath(trigger *triggers_pb.Trigger, urlPath string) {
	switch trigger.GetType() {
	case triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK:
		cfg := trigger.GetWebhookConfig()
		if cfg == nil {
			trigger.Config = &triggers_pb.Trigger_WebhookConfig{
				WebhookConfig: &triggers_pb.WebhookTriggerConfig{UrlPath: urlPath},
			}
		} else {
			cfg.UrlPath = urlPath
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_SLACK:
		cfg := trigger.GetSlackConfig()
		if cfg == nil {
			trigger.Config = &triggers_pb.Trigger_SlackConfig{
				SlackConfig: &triggers_pb.SlackTriggerConfig{UrlPath: urlPath},
			}
		} else {
			cfg.UrlPath = urlPath
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM:
		cfg := trigger.GetTelegramConfig()
		if cfg == nil {
			trigger.Config = &triggers_pb.Trigger_TelegramConfig{
				TelegramConfig: &triggers_pb.TelegramTriggerConfig{UrlPath: urlPath},
			}
		} else {
			cfg.UrlPath = urlPath
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_INSTAGRAM:
		cfg := trigger.GetInstagramConfig()
		if cfg == nil {
			trigger.Config = &triggers_pb.Trigger_InstagramConfig{
				InstagramConfig: &triggers_pb.InstagramTriggerConfig{UrlPath: urlPath},
			}
		} else {
			cfg.UrlPath = urlPath
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_SNAPCHAT:
		cfg := trigger.GetSnapchatConfig()
		if cfg == nil {
			trigger.Config = &triggers_pb.Trigger_SnapchatConfig{
				SnapchatConfig: &triggers_pb.SnapchatTriggerConfig{UrlPath: urlPath},
			}
		} else {
			cfg.UrlPath = urlPath
		}
	case triggers_pb.TriggerType_TRIGGER_TYPE_WHATSAPP:
		cfg := trigger.GetWhatsappConfig()
		if cfg == nil {
			trigger.Config = &triggers_pb.Trigger_WhatsappConfig{
				WhatsappConfig: &triggers_pb.WhatsAppTriggerConfig{UrlPath: urlPath},
			}
		} else {
			cfg.UrlPath = urlPath
		}
	}
}

// generateURLPathFromName creates a URL-safe slug from a trigger name.
func generateURLPathFromName(name string) string {
	slug := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			return r
		}
		if r >= 'A' && r <= 'Z' {
			return r + 32 // lowercase
		}
		return '-'
	}, name)
	slug = strings.Trim(slug, "-")
	if slug == "" {
		return ""
	}
	return "/" + slug
}
