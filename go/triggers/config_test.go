// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

func TestParseTriggersFromJSON_WrappedFormat(t *testing.T) {
	jsonStr := `{
		"triggers": [
			{
				"trigger_id": "webhook-1",
				"name": "Test Webhook",
				"type": "TRIGGER_TYPE_WEBHOOK",
				"status": "TRIGGER_STATUS_ENABLED",
				"webhook_config": {
					"url_path": "/webhooks/test"
				},
				"workflow_cfg_id": "test-workflow"
			},
			{
				"trigger_id": "slack-1",
				"name": "Test Slack",
				"type": "TRIGGER_TYPE_SLACK",
				"status": "TRIGGER_STATUS_ENABLED",
				"slack_config": {
					"url_path": "/slack/events",
					"signing_secret": {
						"text": "test-secret"
					}
				},
				"workflow_cfg_id": "slack-workflow"
			}
		]
	}`

	triggers, err := ParseTriggersFromJSON(jsonStr)
	require.NoError(t, err)
	require.Len(t, triggers, 2)

	// Check first trigger
	assert.Equal(t, "webhook-1", triggers[0].GetTriggerId())
	assert.Equal(t, "Test Webhook", triggers[0].GetName())
	assert.Equal(t, triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK, triggers[0].GetType())
	assert.Equal(t, triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED, triggers[0].GetStatus())
	assert.Equal(t, "/webhooks/test", triggers[0].GetWebhookConfig().GetUrlPath())
	assert.Equal(t, "test-workflow", triggers[0].GetWorkflowCfgId())

	// Check second trigger
	assert.Equal(t, "slack-1", triggers[1].GetTriggerId())
	assert.Equal(t, "Test Slack", triggers[1].GetName())
	assert.Equal(t, triggers_pb.TriggerType_TRIGGER_TYPE_SLACK, triggers[1].GetType())
	assert.Equal(t, "/slack/events", triggers[1].GetSlackConfig().GetUrlPath())
	assert.Equal(t, "test-secret", triggers[1].GetSlackConfig().GetSigningSecret().GetText())
}

func TestParseTriggersFromJSON_ArrayFormat(t *testing.T) {
	jsonStr := `[
		{
			"trigger_id": "cron-1",
			"name": "Daily Cron",
			"type": "TRIGGER_TYPE_CRON",
			"status": "TRIGGER_STATUS_ENABLED",
			"cron_config": {
				"cron_expression": "0 9 * * *",
				"timezone": "America/New_York"
			},
			"workflow_cfg_id": "daily-workflow"
		}
	]`

	triggers, err := ParseTriggersFromJSON(jsonStr)
	require.NoError(t, err)
	require.Len(t, triggers, 1)

	assert.Equal(t, "cron-1", triggers[0].GetTriggerId())
	assert.Equal(t, triggers_pb.TriggerType_TRIGGER_TYPE_CRON, triggers[0].GetType())
	assert.Equal(t, "0 9 * * *", triggers[0].GetCronConfig().GetCronExpression())
	assert.Equal(t, "America/New_York", triggers[0].GetCronConfig().GetTimezone())
}

func TestParseTriggersFromJSON_SingleTrigger(t *testing.T) {
	jsonStr := `{
		"trigger_id": "single-webhook",
		"name": "Single Webhook",
		"type": "TRIGGER_TYPE_WEBHOOK",
		"status": "TRIGGER_STATUS_DISABLED",
		"workflow_cfg_id": "single-workflow"
	}`

	triggers, err := ParseTriggersFromJSON(jsonStr)
	require.NoError(t, err)
	require.Len(t, triggers, 1)

	assert.Equal(t, "single-webhook", triggers[0].GetTriggerId())
	assert.Equal(t, triggers_pb.TriggerStatus_TRIGGER_STATUS_DISABLED, triggers[0].GetStatus())
}

func TestParseTriggersFromJSON_EmptyString(t *testing.T) {
	triggers, err := ParseTriggersFromJSON("")
	require.NoError(t, err)
	assert.Nil(t, triggers)
}

func TestParseTriggersFromJSON_InvalidJSON(t *testing.T) {
	triggers, err := ParseTriggersFromJSON("invalid json")
	assert.Error(t, err)
	assert.Nil(t, triggers)
}

func TestParseTriggersFromJSON_NumericEnums(t *testing.T) {
	// Test that numeric enum values also work
	jsonStr := `{
		"triggers": [
			{
				"trigger_id": "numeric-enum",
				"name": "Numeric Enum Test",
				"type": 2,
				"status": 1,
				"workflow_cfg_id": "test-workflow"
			}
		]
	}`

	triggers, err := ParseTriggersFromJSON(jsonStr)
	require.NoError(t, err)
	require.Len(t, triggers, 1)

	assert.Equal(t, triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK, triggers[0].GetType())
	assert.Equal(t, triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED, triggers[0].GetStatus())
}

func TestLoadTriggersFromFile(t *testing.T) {
	// Create a temporary file
	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "triggers.json")

	configContent := `{
		"triggers": [
			{
				"trigger_id": "file-webhook",
				"name": "File Webhook",
				"type": "TRIGGER_TYPE_WEBHOOK",
				"status": "TRIGGER_STATUS_ENABLED",
				"webhook_config": {
					"url_path": "/file/webhook"
				},
				"workflow_cfg_id": "file-workflow"
			}
		]
	}`

	err := os.WriteFile(configFile, []byte(configContent), 0644)
	require.NoError(t, err)

	triggers, err := LoadTriggersFromFile(configFile)
	require.NoError(t, err)
	require.Len(t, triggers, 1)

	assert.Equal(t, "file-webhook", triggers[0].GetTriggerId())
	assert.Equal(t, "/file/webhook", triggers[0].GetWebhookConfig().GetUrlPath())
}

func TestLoadTriggersFromFile_NotFound(t *testing.T) {
	triggers, err := LoadTriggersFromFile("/nonexistent/file.json")
	assert.Error(t, err)
	assert.Nil(t, triggers)
}

func TestLoadTriggersConfig_FilePreference(t *testing.T) {
	// Create a temporary file
	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "triggers.json")

	fileContent := `{
		"triggers": [
			{
				"trigger_id": "from-file",
				"name": "From File",
				"type": "TRIGGER_TYPE_WEBHOOK",
				"workflow_cfg_id": "file-workflow"
			}
		]
	}`

	jsonContent := `{
		"triggers": [
			{
				"trigger_id": "from-json",
				"name": "From JSON",
				"type": "TRIGGER_TYPE_WEBHOOK",
				"workflow_cfg_id": "json-workflow"
			}
		]
	}`

	err := os.WriteFile(configFile, []byte(fileContent), 0644)
	require.NoError(t, err)

	// File should take precedence
	triggers, err := LoadTriggersConfig(configFile, jsonContent)
	require.NoError(t, err)
	require.Len(t, triggers, 1)
	assert.Equal(t, "from-file", triggers[0].GetTriggerId())
}

func TestLoadTriggersConfig_JSONFallback(t *testing.T) {
	jsonContent := `{
		"triggers": [
			{
				"trigger_id": "from-json",
				"name": "From JSON",
				"type": "TRIGGER_TYPE_WEBHOOK",
				"workflow_cfg_id": "json-workflow"
			}
		]
	}`

	triggers, err := LoadTriggersConfig("", jsonContent)
	require.NoError(t, err)
	require.Len(t, triggers, 1)
	assert.Equal(t, "from-json", triggers[0].GetTriggerId())
}

func TestLoadTriggersConfig_BothEmpty(t *testing.T) {
	triggers, err := LoadTriggersConfig("", "")
	require.NoError(t, err)
	assert.Nil(t, triggers)
}

func TestParseTriggersFromJSON_WithEntrypointTemplate(t *testing.T) {
	jsonStr := `{
		"triggers": [
			{
				"trigger_id": "webhook-with-template",
				"name": "Webhook with Template",
				"type": "TRIGGER_TYPE_WEBHOOK",
				"status": "TRIGGER_STATUS_ENABLED",
				"workflow_cfg_id": "test-workflow",
				"entrypoint_template": {
					"static_data": {
						"source": "webhook"
					}
				}
			}
		]
	}`

	triggers, err := ParseTriggersFromJSON(jsonStr)
	require.NoError(t, err)
	require.Len(t, triggers, 1)

	template := triggers[0].GetEntrypointTemplate()
	require.NotNil(t, template)
	assert.Equal(t, "webhook", template.GetStaticData().AsMap()["source"])
}
