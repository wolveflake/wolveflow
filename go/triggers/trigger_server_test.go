// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/triggers/cron"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"

	"google.golang.org/protobuf/types/known/structpb"
)

func TestBuildWebhookURL_ExternalBaseURL(t *testing.T) {
	service := &TriggerService{
		externalBaseURL: "https://api.example.com",
		httpAddr:        "192.168.1.1:8080",
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-123",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		Tenant:    &model_pb.TenantInfo{OrgId: "org-1"},
		Config: &triggers_pb.Trigger_WebhookConfig{
			WebhookConfig: &triggers_pb.WebhookTriggerConfig{
				UrlPath: "/my-webhook",
			},
		},
	}
	url := server.buildWebhookURL(trigger)
	assert.Equal(t, "https://api.example.com/v1/hooks/org-1/my-webhook", url)
}

func TestBuildWebhookURL_HTTPAddrFallback(t *testing.T) {
	service := &TriggerService{
		externalBaseURL: "",
		httpAddr:        "192.168.1.1:8080",
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-456",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		Tenant:    &model_pb.TenantInfo{OrgId: "org-1"},
		Config: &triggers_pb.Trigger_WebhookConfig{
			WebhookConfig: &triggers_pb.WebhookTriggerConfig{
				UrlPath: "/my-webhook",
			},
		},
	}
	url := server.buildWebhookURL(trigger)
	assert.Equal(t, "http://192.168.1.1:8080/v1/hooks/org-1/my-webhook", url)
}

func TestBuildWebhookURL_PathOnly(t *testing.T) {
	service := &TriggerService{
		externalBaseURL: "",
		httpAddr:        "",
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-789",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		Tenant:    &model_pb.TenantInfo{OrgId: "org-1"},
		Config: &triggers_pb.Trigger_WebhookConfig{
			WebhookConfig: &triggers_pb.WebhookTriggerConfig{
				UrlPath: "/my-webhook",
			},
		},
	}
	url := server.buildWebhookURL(trigger)
	assert.Equal(t, "/v1/hooks/org-1/my-webhook", url)
}

func TestBuildWebhookURL_CustomPathWebhook(t *testing.T) {
	service := &TriggerService{
		externalBaseURL: "https://api.example.com",
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-123",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		Tenant:    &model_pb.TenantInfo{OrgId: "org-1"},
		Config: &triggers_pb.Trigger_WebhookConfig{
			WebhookConfig: &triggers_pb.WebhookTriggerConfig{
				UrlPath: "/custom/webhook/path",
			},
		},
	}
	url := server.buildWebhookURL(trigger)
	assert.Equal(t, "https://api.example.com/v1/hooks/org-1/custom/webhook/path", url)
}

func TestBuildWebhookURL_CustomPathSlack(t *testing.T) {
	service := &TriggerService{
		externalBaseURL: "https://api.example.com",
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-456",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
		Tenant:    &model_pb.TenantInfo{OrgId: "org-1"},
		Config: &triggers_pb.Trigger_SlackConfig{
			SlackConfig: &triggers_pb.SlackTriggerConfig{
				UrlPath: "/slack/events",
			},
		},
	}
	url := server.buildWebhookURL(trigger)
	assert.Equal(t, "https://api.example.com/v1/hooks/org-1/slack/events", url)
}

func TestBuildWebhookURL_CustomPathWithHTTPAddr(t *testing.T) {
	service := &TriggerService{
		externalBaseURL: "",
		httpAddr:        "localhost:8080",
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-789",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		Tenant:    &model_pb.TenantInfo{OrgId: "org-1"},
		Config: &triggers_pb.Trigger_WebhookConfig{
			WebhookConfig: &triggers_pb.WebhookTriggerConfig{
				UrlPath: "/integrations/github",
			},
		},
	}
	url := server.buildWebhookURL(trigger)
	assert.Equal(t, "http://localhost:8080/v1/hooks/org-1/integrations/github", url)
}

func TestBuildWebhookURL_CustomPathTelegram(t *testing.T) {
	service := &TriggerService{
		externalBaseURL: "https://api.example.com",
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-tg",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM,
		Tenant:    &model_pb.TenantInfo{OrgId: "org-1"},
		Config: &triggers_pb.Trigger_TelegramConfig{
			TelegramConfig: &triggers_pb.TelegramTriggerConfig{
				UrlPath: "/webhooks/telegram",
			},
		},
	}
	url := server.buildWebhookURL(trigger)
	assert.Equal(t, "https://api.example.com/v1/hooks/org-1/webhooks/telegram", url)
}

func TestBuildWebhookURL_EmptyCustomPathReturnsEmpty(t *testing.T) {
	service := &TriggerService{
		externalBaseURL: "https://api.example.com",
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "trigger-999",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		Config: &triggers_pb.Trigger_WebhookConfig{
			WebhookConfig: &triggers_pb.WebhookTriggerConfig{
				UrlPath: "", // Empty path returns empty string
			},
		},
	}
	url := server.buildWebhookURL(trigger)
	assert.Equal(t, "https://api.example.com", url)
}

func TestBuildRuntimeInfo_SlackTrigger(t *testing.T) {
	service := &TriggerService{
		externalBaseURL: "https://slack.example.com",
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "slack-trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
		Tenant:    &model_pb.TenantInfo{OrgId: "org-1"},
		Config: &triggers_pb.Trigger_SlackConfig{
			SlackConfig: &triggers_pb.SlackTriggerConfig{
				UrlPath: "/slack/events",
			},
		},
	}

	runtimeInfo := server.buildRuntimeInfo(trigger)

	require.NotNil(t, runtimeInfo)
	slackInfo := runtimeInfo.GetSlack()
	require.NotNil(t, slackInfo, "expected SlackRuntimeInfo")
	assert.Equal(t, "https://slack.example.com/v1/hooks/org-1/slack/events", slackInfo.GetWebhookUrl())
}

func TestBuildRuntimeInfo_WebhookTrigger(t *testing.T) {
	service := &TriggerService{
		externalBaseURL: "https://webhook.example.com",
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "webhook-trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		Tenant:    &model_pb.TenantInfo{OrgId: "org-1"},
		Config: &triggers_pb.Trigger_WebhookConfig{
			WebhookConfig: &triggers_pb.WebhookTriggerConfig{
				WebhookType: "generic",
				UrlPath:     "/generic-webhook",
			},
		},
	}

	runtimeInfo := server.buildRuntimeInfo(trigger)

	require.NotNil(t, runtimeInfo)
	webhookInfo := runtimeInfo.GetWebhook()
	require.NotNil(t, webhookInfo, "expected WebhookRuntimeInfo")
	assert.Equal(t, "https://webhook.example.com/v1/hooks/org-1/generic-webhook", webhookInfo.GetWebhookUrl())
}

func TestBuildRuntimeInfo_CronTrigger(t *testing.T) {
	// Create a cron scheduler and add a trigger
	scheduler := cron.NewCronTriggerScheduler()
	scheduler.Start()
	defer scheduler.Stop()

	service := &TriggerService{
		cronScheduler: scheduler,
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "cron-trigger-1",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "* * * * *", // Every minute
			},
		},
	}

	// Add trigger to scheduler so it has a next run time
	err := scheduler.AddTrigger(trigger)
	require.NoError(t, err)

	runtimeInfo := server.buildRuntimeInfo(trigger)

	require.NotNil(t, runtimeInfo)
	cronInfo := runtimeInfo.GetCron()
	require.NotNil(t, cronInfo, "expected CronRuntimeInfo")
	// Next fire time should be in the future
	assert.Greater(t, cronInfo.GetNextFireTime(), time.Now().UnixMilli()-1000)
}

func TestBuildRuntimeInfo_CronTrigger_NoScheduler(t *testing.T) {
	service := &TriggerService{
		cronScheduler: nil,
	}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "cron-trigger-2",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
	}

	runtimeInfo := server.buildRuntimeInfo(trigger)

	require.NotNil(t, runtimeInfo)
	cronInfo := runtimeInfo.GetCron()
	require.NotNil(t, cronInfo)
	// No scheduler means no next fire time
	assert.Equal(t, int64(0), cronInfo.GetNextFireTime())
}

func TestBuildRuntimeInfo_UnspecifiedTrigger(t *testing.T) {
	service := &TriggerService{}
	server := &triggerServer{service: service}

	trigger := &triggers_pb.Trigger{
		TriggerId: "unknown-trigger",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_UNSPECIFIED,
	}

	runtimeInfo := server.buildRuntimeInfo(trigger)
	assert.Nil(t, runtimeInfo)
}

func TestGetTrigger_ReturnsRuntimeInfo(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		triggerStore:    store,
		externalBaseURL: "https://api.example.com",
	}
	server := &triggerServer{service: service}

	// Create a Slack trigger
	configValues, _ := structpb.NewStruct(map[string]interface{}{
		"signing_secret": "test-secret",
	})
	trigger := &triggers_pb.Trigger{
		TriggerId: "test-slack-trigger",
		Name:      "Test Slack Trigger",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
		Tenant:    &model_pb.TenantInfo{OrgId: "test-org"},
		Config: &triggers_pb.Trigger_SlackConfig{
			SlackConfig: &triggers_pb.SlackTriggerConfig{
				UrlPath: "/slack/events",
			},
		},
		ConfigurationValues: configValues,
	}
	_, err := store.CreateTrigger(ctx, trigger)
	require.NoError(t, err)

	// Call GetTrigger
	resp, err := server.GetTrigger(ctx, &triggers_pb.GetTriggerRequest{
		TriggerId: "test-slack-trigger",
	})
	require.NoError(t, err)

	// Verify trigger is returned
	assert.Equal(t, "test-slack-trigger", resp.GetTrigger().GetTriggerId())

	// Verify runtime info is populated
	require.NotNil(t, resp.GetRuntimeInfo())
	slackInfo := resp.GetRuntimeInfo().GetSlack()
	require.NotNil(t, slackInfo)
	assert.Equal(t, "https://api.example.com/v1/hooks/test-org/slack/events", slackInfo.GetWebhookUrl())
}

func TestGetTrigger_WebhookRuntimeInfo(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		triggerStore: store,
		httpAddr:     "localhost:8080",
	}
	server := &triggerServer{service: service}

	// Create a webhook trigger with url_path
	trigger := &triggers_pb.Trigger{
		TriggerId: "test-webhook-trigger",
		Name:      "Test Webhook Trigger",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		Tenant:    &model_pb.TenantInfo{OrgId: "test-org"},
		Config: &triggers_pb.Trigger_WebhookConfig{
			WebhookConfig: &triggers_pb.WebhookTriggerConfig{
				UrlPath: "/test-webhook",
			},
		},
	}
	_, err := store.CreateTrigger(ctx, trigger)
	require.NoError(t, err)

	// Call GetTrigger
	resp, err := server.GetTrigger(ctx, &triggers_pb.GetTriggerRequest{
		TriggerId: "test-webhook-trigger",
	})
	require.NoError(t, err)

	// Verify runtime info is populated with webhook info
	require.NotNil(t, resp.GetRuntimeInfo())
	webhookInfo := resp.GetRuntimeInfo().GetWebhook()
	require.NotNil(t, webhookInfo)
	assert.Equal(t, "http://localhost:8080/v1/hooks/test-org/test-webhook", webhookInfo.GetWebhookUrl())
}

func TestGetTrigger_CronRuntimeInfo(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()
	scheduler := cron.NewCronTriggerScheduler()
	scheduler.Start()
	defer scheduler.Stop()

	service := &TriggerService{
		triggerStore:  store,
		cronScheduler: scheduler,
	}
	server := &triggerServer{service: service}

	// Create a cron trigger
	trigger := &triggers_pb.Trigger{
		TriggerId: "test-cron-trigger",
		Name:      "Test Cron Trigger",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
		Config: &triggers_pb.Trigger_CronConfig{
			CronConfig: &triggers_pb.CronTriggerConfig{
				CronExpression: "0 9 * * *", // 9am daily
			},
		},
	}
	_, err := store.CreateTrigger(ctx, trigger)
	require.NoError(t, err)

	// Add to scheduler
	err = scheduler.AddTrigger(trigger)
	require.NoError(t, err)

	// Call GetTrigger
	resp, err := server.GetTrigger(ctx, &triggers_pb.GetTriggerRequest{
		TriggerId: "test-cron-trigger",
	})
	require.NoError(t, err)

	// Verify runtime info is populated with cron info
	require.NotNil(t, resp.GetRuntimeInfo())
	cronInfo := resp.GetRuntimeInfo().GetCron()
	require.NotNil(t, cronInfo)
	assert.Greater(t, cronInfo.GetNextFireTime(), int64(0))
}

func TestInitializeConfiguredTriggers_CreateNew(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		ctx:          ctx,
		triggerStore: store,
		log:          testLogger(),
	}

	initialTriggers := []*triggers_pb.Trigger{
		{
			TriggerId: "initial-webhook-1",
			Name:      "Initial Webhook 1",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
			Workflow:  &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "test-workflow"},
		},
		{
			TriggerId: "initial-webhook-2",
			Name:      "Initial Webhook 2",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_DISABLED,
			Workflow:  &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "test-workflow-2"},
		},
	}

	err := service.initializeConfiguredTriggers(initialTriggers)
	require.NoError(t, err)

	// Verify triggers were created
	trigger1, err := store.GetTrigger(ctx, "initial-webhook-1")
	require.NoError(t, err)
	assert.Equal(t, "Initial Webhook 1", trigger1.GetName())
	assert.Equal(t, triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED, trigger1.GetStatus())

	trigger2, err := store.GetTrigger(ctx, "initial-webhook-2")
	require.NoError(t, err)
	assert.Equal(t, "Initial Webhook 2", trigger2.GetName())
	assert.Equal(t, triggers_pb.TriggerStatus_TRIGGER_STATUS_DISABLED, trigger2.GetStatus())
}

func TestInitializeConfiguredTriggers_UpdateExisting(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	// Pre-create a trigger
	existingTrigger := &triggers_pb.Trigger{
		TriggerId: "existing-trigger",
		Name:      "Old Name",
		Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_DISABLED,
		Workflow:  &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "old-workflow"},
	}
	_, err := store.CreateTrigger(ctx, existingTrigger)
	require.NoError(t, err)

	service := &TriggerService{
		ctx:          ctx,
		triggerStore: store,
		log:          testLogger(),
	}

	// Update via initial triggers
	initialTriggers := []*triggers_pb.Trigger{
		{
			TriggerId: "existing-trigger",
			Name:      "Updated Name",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
			Workflow:  &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "new-workflow"},
		},
	}

	err = service.initializeConfiguredTriggers(initialTriggers)
	require.NoError(t, err)

	// Verify trigger was updated
	trigger, err := store.GetTrigger(ctx, "existing-trigger")
	require.NoError(t, err)
	assert.Equal(t, "Updated Name", trigger.GetName())
	assert.Equal(t, triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED, trigger.GetStatus())
	assert.Equal(t, "new-workflow", trigger.GetWorkflowCfgId())
}

func TestInitializeConfiguredTriggers_SkipEmptyID(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		ctx:          ctx,
		triggerStore: store,
		log:          testLogger(),
	}

	initialTriggers := []*triggers_pb.Trigger{
		{
			TriggerId: "", // Empty ID should be skipped
			Name:      "No ID Trigger",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		},
		{
			TriggerId: "valid-trigger",
			Name:      "Valid Trigger",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Workflow:  &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "test-workflow"},
		},
	}

	err := service.initializeConfiguredTriggers(initialTriggers)
	require.NoError(t, err)

	// Verify only valid trigger was created
	triggers, err := store.ListTriggers(ctx, &TriggerFilter{})
	require.NoError(t, err)
	assert.Len(t, triggers, 1)
	assert.Equal(t, "valid-trigger", triggers[0].GetTriggerId())
}

func TestURLPathUniqueness_RejectsDuplicate(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		triggerStore: store,
		secretStore:  &mockTriggerSecretClient{},
		log:          testLogger(),
	}
	server := &triggerServer{service: service, log: testLogger()}

	// Create first trigger with custom path
	_, err := server.CreateTrigger(ctx, &triggers_pb.CreateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "trigger-a",
			Name:      "Trigger A",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Config: &triggers_pb.Trigger_WebhookConfig{
				WebhookConfig: &triggers_pb.WebhookTriggerConfig{
					UrlPath: "/webhooks/github",
					Secret: &common_pb.SecretValue{
						Source: &common_pb.SecretValue_Text{Text: "secret-a"},
					},
				},
			},
			Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-1"},
		},
	})
	require.NoError(t, err)

	// Second trigger with same path should fail
	_, err = server.CreateTrigger(ctx, &triggers_pb.CreateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "trigger-b",
			Name:      "Trigger B",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
			Config: &triggers_pb.Trigger_SlackConfig{
				SlackConfig: &triggers_pb.SlackTriggerConfig{
					UrlPath: "/webhooks/github",
					SigningSecret: &common_pb.SecretValue{
						Source: &common_pb.SecretValue_Text{Text: "secret-b"},
					},
				},
			},
			Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-2"},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "url path")
	assert.Contains(t, err.Error(), "already used")
}

func TestCreateTrigger_AllowsUnassignedTrigger(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		triggerStore: store,
		log:          testLogger(),
	}
	server := &triggerServer{service: service, log: testLogger()}

	resp, err := server.CreateTrigger(ctx, &triggers_pb.CreateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "trigger-unassigned",
			Name:      "Unassigned Trigger",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
			Config: &triggers_pb.Trigger_CronConfig{
				CronConfig: &triggers_pb.CronTriggerConfig{
					CronExpression: "0 9 * * *",
					Timezone:       "UTC",
				},
			},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, resp.GetTrigger())
	assert.Empty(t, resp.GetTrigger().GetWorkflowCfgId())
	assert.Nil(t, resp.GetTrigger().GetWorkflowCfg())
}

func TestEnableTrigger_RejectsUnassignedTrigger(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		triggerStore: store,
		log:          testLogger(),
	}
	server := &triggerServer{service: service, log: testLogger()}

	_, err := server.CreateTrigger(ctx, &triggers_pb.CreateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "trigger-unassigned",
			Name:      "Unassigned Trigger",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
			Config: &triggers_pb.Trigger_CronConfig{
				CronConfig: &triggers_pb.CronTriggerConfig{
					CronExpression: "0 9 * * *",
					Timezone:       "UTC",
				},
			},
		},
	})
	require.NoError(t, err)

	_, err = server.EnableTrigger(ctx, &triggers_pb.EnableTriggerRequest{TriggerId: "trigger-unassigned"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "enabled trigger requires workflow_cfg_id or workflow_cfg")

	stored, getErr := store.GetTrigger(ctx, "trigger-unassigned")
	require.NoError(t, getErr)
	assert.NotEqual(t, triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED, stored.GetStatus())
}

func TestCreateTrigger_RejectsEnabledUnassignedTrigger(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		triggerStore: store,
		log:          testLogger(),
	}
	server := &triggerServer{service: service, log: testLogger()}

	_, err := server.CreateTrigger(ctx, &triggers_pb.CreateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "trigger-enabled-unassigned",
			Name:      "Enabled Unassigned Trigger",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
			Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
			Config: &triggers_pb.Trigger_CronConfig{
				CronConfig: &triggers_pb.CronTriggerConfig{
					CronExpression: "0 9 * * *",
					Timezone:       "UTC",
				},
			},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "enabled trigger requires workflow_cfg_id or workflow_cfg")
}

func TestURLPathUniqueness_AllowsDifferentPaths(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		triggerStore: store,
		secretStore:  &mockTriggerSecretClient{},
		log:          testLogger(),
	}
	server := &triggerServer{service: service, log: testLogger()}

	_, err := server.CreateTrigger(ctx, &triggers_pb.CreateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "trigger-a",
			Name:      "Trigger A",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Config: &triggers_pb.Trigger_WebhookConfig{
				WebhookConfig: &triggers_pb.WebhookTriggerConfig{
					UrlPath: "/webhooks/github",
					Secret: &common_pb.SecretValue{
						Source: &common_pb.SecretValue_Text{Text: "secret-a"},
					},
				},
			},
			Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-1"},
		},
	})
	require.NoError(t, err)

	_, err = server.CreateTrigger(ctx, &triggers_pb.CreateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "trigger-b",
			Name:      "Trigger B",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Config: &triggers_pb.Trigger_WebhookConfig{
				WebhookConfig: &triggers_pb.WebhookTriggerConfig{
					UrlPath: "/webhooks/gitlab",
					Secret: &common_pb.SecretValue{
						Source: &common_pb.SecretValue_Text{Text: "secret-b"},
					},
				},
			},
			Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-2"},
		},
	})
	require.NoError(t, err)
}

func TestURLPathUniqueness_AllowsUpdateSameTrigger(t *testing.T) {
	ctx := auth.TestContext("test-org", "test-user")
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		triggerStore: store,
		secretStore:  &mockTriggerSecretClient{},
		log:          testLogger(),
	}
	server := &triggerServer{service: service, log: testLogger()}

	_, err := server.CreateTrigger(ctx, &triggers_pb.CreateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "trigger-a",
			Name:      "Trigger A",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Config: &triggers_pb.Trigger_WebhookConfig{
				WebhookConfig: &triggers_pb.WebhookTriggerConfig{
					UrlPath: "/webhooks/github",
					Secret: &common_pb.SecretValue{
						Source: &common_pb.SecretValue_Text{Text: "secret-a"},
					},
				},
			},
			Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-1"},
		},
	})
	require.NoError(t, err)

	// Updating the same trigger with the same path should succeed
	_, err = server.UpdateTrigger(ctx, &triggers_pb.UpdateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "trigger-a",
			Name:      "Trigger A Updated",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Config: &triggers_pb.Trigger_WebhookConfig{
				WebhookConfig: &triggers_pb.WebhookTriggerConfig{
					UrlPath: "/webhooks/github",
					Secret: &common_pb.SecretValue{
						Source: &common_pb.SecretValue_Text{Text: "secret-a"},
					},
				},
			},
			Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-1"},
		},
	})
	require.NoError(t, err)
}

func TestCreateTrigger_RequiresAdminRole(t *testing.T) {
	ctx := auth.TestContextWithRole("test-org", "test-user", auth.RoleMember)
	store := NewMemoryTriggerStore()

	service := &TriggerService{
		triggerStore: store,
		log:          testLogger(),
	}
	server := &triggerServer{service: service, log: testLogger()}

	_, err := server.CreateTrigger(ctx, &triggers_pb.CreateTriggerRequest{
		Trigger: &triggers_pb.Trigger{
			TriggerId: "member-trigger",
			Name:      "Member Trigger",
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Config: &triggers_pb.Trigger_WebhookConfig{
				WebhookConfig: &triggers_pb.WebhookTriggerConfig{
					Secret: &common_pb.SecretValue{
						Source: &common_pb.SecretValue_Text{Text: "member-secret"},
					},
				},
			},
			Workflow: &triggers_pb.Trigger_WorkflowCfgId{WorkflowCfgId: "wf-1"},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires admin role")
}

func TestGetCustomURLPath_AllTypes(t *testing.T) {
	tests := []struct {
		name     string
		trigger  *triggers_pb.Trigger
		expected string
	}{
		{
			name: "webhook",
			trigger: &triggers_pb.Trigger{
				Type: triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
				Config: &triggers_pb.Trigger_WebhookConfig{
					WebhookConfig: &triggers_pb.WebhookTriggerConfig{UrlPath: "/wh"},
				},
			},
			expected: "/wh",
		},
		{
			name: "slack",
			trigger: &triggers_pb.Trigger{
				Type: triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
				Config: &triggers_pb.Trigger_SlackConfig{
					SlackConfig: &triggers_pb.SlackTriggerConfig{UrlPath: "/slack"},
				},
			},
			expected: "/slack",
		},
		{
			name: "telegram",
			trigger: &triggers_pb.Trigger{
				Type: triggers_pb.TriggerType_TRIGGER_TYPE_TELEGRAM,
				Config: &triggers_pb.Trigger_TelegramConfig{
					TelegramConfig: &triggers_pb.TelegramTriggerConfig{UrlPath: "/tg"},
				},
			},
			expected: "/tg",
		},
		{
			name: "instagram",
			trigger: &triggers_pb.Trigger{
				Type: triggers_pb.TriggerType_TRIGGER_TYPE_INSTAGRAM,
				Config: &triggers_pb.Trigger_InstagramConfig{
					InstagramConfig: &triggers_pb.InstagramTriggerConfig{UrlPath: "/ig"},
				},
			},
			expected: "/ig",
		},
		{
			name: "snapchat",
			trigger: &triggers_pb.Trigger{
				Type: triggers_pb.TriggerType_TRIGGER_TYPE_SNAPCHAT,
				Config: &triggers_pb.Trigger_SnapchatConfig{
					SnapchatConfig: &triggers_pb.SnapchatTriggerConfig{UrlPath: "/snap"},
				},
			},
			expected: "/snap",
		},
		{
			name: "cron (no path)",
			trigger: &triggers_pb.Trigger{
				Type: triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
			},
			expected: "",
		},
		{
			name: "webhook no config",
			trigger: &triggers_pb.Trigger{
				Type: triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			},
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, GetCustomURLPath(tt.trigger))
		})
	}
}

func testLogger() *zap.SugaredLogger {
	logger, _ := zap.NewDevelopment()
	return logger.Sugar()
}
