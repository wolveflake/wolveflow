// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	common_pb "github.com/wolveflake/wolveflow/proto/common"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

func signedSlackRequest(body, secret string) *http.Request {
	req := httptest.NewRequest("POST", "/webhook/slack-trigger", strings.NewReader(body))
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	sigBaseString := fmt.Sprintf("v0:%s:%s", timestamp, body)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(sigBaseString))
	req.Header.Set(SlackSignatureHeader, "v0="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set(SlackTimestampHeader, timestamp)
	return req
}

func TestSlackValidator_ValidateRequest_Success(t *testing.T) {
	v := NewSlackValidator()
	secret := "test-secret"
	body := []byte(`{"type": "event_callback"}`)
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)

	// Compute expected signature
	sigBaseString := fmt.Sprintf("v0:%s:%s", timestamp, string(body))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(sigBaseString))
	signature := "v0=" + hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest("POST", "/webhook", nil)
	req.Header.Set(SlackSignatureHeader, signature)
	req.Header.Set(SlackTimestampHeader, timestamp)

	err := v.ValidateRequest(req, body, secret)
	assert.NoError(t, err)
}

func TestSlackValidator_ValidateRequest_NoSecret(t *testing.T) {
	v := NewSlackValidator()
	body := []byte(`{}`)

	req := httptest.NewRequest("POST", "/webhook", nil)

	// No secret configured - should skip validation
	err := v.ValidateRequest(req, body, "")
	assert.NoError(t, err)
}

func TestSlackValidator_ValidateRequest_MissingHeaders(t *testing.T) {
	v := NewSlackValidator()
	body := []byte(`{}`)
	secret := "test-secret"

	req := httptest.NewRequest("POST", "/webhook", nil)

	err := v.ValidateRequest(req, body, secret)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "missing Slack signature headers")
}

func TestSlackValidator_ValidateRequest_OldTimestamp(t *testing.T) {
	v := NewSlackValidator()
	secret := "test-secret"
	body := []byte(`{}`)
	// Timestamp from 10 minutes ago
	timestamp := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)

	sigBaseString := fmt.Sprintf("v0:%s:%s", timestamp, string(body))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(sigBaseString))
	signature := "v0=" + hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest("POST", "/webhook", nil)
	req.Header.Set(SlackSignatureHeader, signature)
	req.Header.Set(SlackTimestampHeader, timestamp)

	err := v.ValidateRequest(req, body, secret)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "timestamp too old")
}

func TestSlackValidator_ValidateRequest_InvalidSignature(t *testing.T) {
	v := NewSlackValidator()
	secret := "test-secret"
	body := []byte(`{}`)
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)

	req := httptest.NewRequest("POST", "/webhook", nil)
	req.Header.Set(SlackSignatureHeader, "v0=invalidsignature")
	req.Header.Set(SlackTimestampHeader, timestamp)

	err := v.ValidateRequest(req, body, secret)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "signature mismatch")
}

func TestSlackValidator_ParsePayload(t *testing.T) {
	v := NewSlackValidator()

	body := []byte(`{
		"type": "event_callback",
		"team_id": "T123",
		"event": {
			"type": "app_mention",
			"user": "U456",
			"channel": "C789",
			"text": "Hello bot"
		}
	}`)

	payload, err := v.ParsePayload(body)
	require.NoError(t, err)

	// Check normalized fields
	assert.Equal(t, "app_mention", payload["event_type"])
	assert.Equal(t, "U456", payload["user"])
	assert.Equal(t, "C789", payload["channel"])
	assert.Equal(t, "Hello bot", payload["text"])
	assert.Equal(t, "T123", payload["team_id"])

	// Check full slack payload is preserved
	assert.NotNil(t, payload["slack"])
}

func TestSlackValidator_ShouldProcess(t *testing.T) {
	v := NewSlackValidator()

	tests := []struct {
		name       string
		payload    map[string]interface{}
		eventTypes []string
		expected   bool
	}{
		{
			name:       "no filter",
			payload:    map[string]interface{}{"event_type": "app_mention"},
			eventTypes: nil,
			expected:   true,
		},
		{
			name:       "empty filter",
			payload:    map[string]interface{}{"event_type": "app_mention"},
			eventTypes: []string{},
			expected:   true,
		},
		{
			name:       "matching event",
			payload:    map[string]interface{}{"event_type": "app_mention"},
			eventTypes: []string{"app_mention"},
			expected:   true,
		},
		{
			name:       "non-matching event",
			payload:    map[string]interface{}{"event_type": "message"},
			eventTypes: []string{"app_mention"},
			expected:   false,
		},
		{
			name:       "case insensitive",
			payload:    map[string]interface{}{"event_type": "APP_MENTION"},
			eventTypes: []string{"app_mention"},
			expected:   true,
		},
		{
			name:       "multiple allowed types",
			payload:    map[string]interface{}{"event_type": "message"},
			eventTypes: []string{"app_mention", "message"},
			expected:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := v.ShouldProcess(tt.payload, tt.eventTypes)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestSlackValidator_HandleChallenge(t *testing.T) {
	v := NewSlackValidator()

	// URL verification challenge
	body := []byte(`{
		"type": "url_verification",
		"challenge": "abc123"
	}`)

	response := v.HandleChallenge(body)
	require.NotNil(t, response)
	assert.Contains(t, string(response), "abc123")
}

func TestSlackValidator_HandleChallenge_NotChallenge(t *testing.T) {
	v := NewSlackValidator()

	// Normal event (not a challenge)
	body := []byte(`{
		"type": "event_callback",
		"event": {"type": "app_mention"}
	}`)

	response := v.HandleChallenge(body)
	assert.Nil(t, response)
}

func TestSlackValidator_HandleChallenge_InvalidJSON(t *testing.T) {
	v := NewSlackValidator()

	body := []byte(`not json`)

	response := v.HandleChallenge(body)
	assert.Nil(t, response)
}

func TestSlackValidator_ShouldProcessWithFilters(t *testing.T) {
	v := NewSlackValidator()

	tests := []struct {
		name       string
		payload    map[string]interface{}
		eventTypes []string
		channelIDs []string
		botUserID  string
		expected   bool
	}{
		{
			name:       "no filters",
			payload:    map[string]interface{}{"event_type": "app_mention", "channel": "C123", "user": "U456"},
			eventTypes: nil,
			channelIDs: nil,
			botUserID:  "",
			expected:   true,
		},
		{
			name:       "matching channel",
			payload:    map[string]interface{}{"event_type": "app_mention", "channel": "C123", "user": "U456"},
			eventTypes: []string{"app_mention"},
			channelIDs: []string{"C123", "C789"},
			botUserID:  "",
			expected:   true,
		},
		{
			name:       "non-matching channel",
			payload:    map[string]interface{}{"event_type": "app_mention", "channel": "C999", "user": "U456"},
			eventTypes: []string{"app_mention"},
			channelIDs: []string{"C123", "C789"},
			botUserID:  "",
			expected:   false,
		},
		{
			name:       "filter out bot user",
			payload:    map[string]interface{}{"event_type": "app_mention", "channel": "C123", "user": "UBOT"},
			eventTypes: []string{"app_mention"},
			channelIDs: nil,
			botUserID:  "UBOT",
			expected:   false,
		},
		{
			name:       "allow non-bot user",
			payload:    map[string]interface{}{"event_type": "app_mention", "channel": "C123", "user": "U456"},
			eventTypes: []string{"app_mention"},
			channelIDs: nil,
			botUserID:  "UBOT",
			expected:   true,
		},
		{
			name:       "event type filtered first",
			payload:    map[string]interface{}{"event_type": "message", "channel": "C123", "user": "U456"},
			eventTypes: []string{"app_mention"},
			channelIDs: []string{"C123"},
			botUserID:  "",
			expected:   false,
		},
		{
			name:       "all filters pass",
			payload:    map[string]interface{}{"event_type": "app_mention", "channel": "C123", "user": "U456"},
			eventTypes: []string{"app_mention"},
			channelIDs: []string{"C123"},
			botUserID:  "UBOT",
			expected:   true,
		},
		{
			name: "nested payload - matching channel",
			payload: map[string]interface{}{
				"slack": map[string]interface{}{
					"event": map[string]interface{}{
						"type":    "app_mention",
						"channel": "C123",
						"user":    "U456",
					},
				},
			},
			eventTypes: nil,
			channelIDs: []string{"C123"},
			botUserID:  "",
			expected:   true,
		},
		{
			name: "nested payload - filter out bot",
			payload: map[string]interface{}{
				"slack": map[string]interface{}{
					"event": map[string]interface{}{
						"type":    "app_mention",
						"channel": "C123",
						"user":    "UBOT",
					},
				},
			},
			eventTypes: nil,
			channelIDs: nil,
			botUserID:  "UBOT",
			expected:   false,
		},
		{
			name: "filter out message with bot_id",
			payload: map[string]interface{}{
				"event_type": "message",
				"channel":    "C123",
				"event": map[string]interface{}{
					"type":    "message",
					"channel": "C123",
					"bot_id":  "B12345",
					"text":    "bot response",
				},
			},
			eventTypes: nil,
			channelIDs: nil,
			botUserID:  "",
			expected:   false,
		},
		{
			name: "filter out bot_message subtype",
			payload: map[string]interface{}{
				"event_type": "message",
				"channel":    "C123",
				"event": map[string]interface{}{
					"type":    "message",
					"subtype": "bot_message",
					"channel": "C123",
					"text":    "bot response",
				},
			},
			eventTypes: nil,
			channelIDs: nil,
			botUserID:  "",
			expected:   false,
		},
		{
			name: "allow normal user message without bot_id",
			payload: map[string]interface{}{
				"event_type": "message",
				"channel":    "C123",
				"user":       "U456",
				"event": map[string]interface{}{
					"type":    "message",
					"channel": "C123",
					"user":    "U456",
					"text":    "hello",
				},
			},
			eventTypes: nil,
			channelIDs: nil,
			botUserID:  "",
			expected:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := v.ShouldProcessWithFilters(tt.payload, tt.eventTypes, tt.channelIDs, tt.botUserID)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestWebhookHandler_SlackChallenge(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"trigger-1": {
				TriggerId: "trigger-1",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_WebhookConfig{
					WebhookConfig: &triggers_pb.WebhookTriggerConfig{
						WebhookType: "slack",
					},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	body := `{"type": "url_verification", "challenge": "test-challenge"}`
	req := httptest.NewRequest("POST", "/webhook/trigger-1", strings.NewReader(body))
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "test-challenge")
	// No execution should have happened
	assert.Empty(t, executor.executions)
}

func TestWebhookHandler_SlackTriggerType(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"slack-trigger": {
				TriggerId: "slack-trigger",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_SlackConfig{
					SlackConfig: &triggers_pb.SlackTriggerConfig{
						SigningSecret: &common_pb.SecretValue{
							Source: &common_pb.SecretValue_Text{Text: "slack-test-secret"},
						},
						EventTypes: []string{"app_mention"},
						ChannelIds: []string{"C123"},
						BotUserId:  "UBOT",
					},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	// Test: Event passes all filters
	body := `{
		"type": "event_callback",
		"event": {
			"type": "app_mention",
			"channel": "C123",
			"user": "U456",
			"text": "Hello"
		}
	}`
	req := signedSlackRequest(body, "slack-test-secret")
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "slack-trigger")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Len(t, executor.executions, 1)
}

func TestWebhookHandler_SlackTriggerType_ChannelFilter(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"slack-trigger": {
				TriggerId: "slack-trigger",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_SlackConfig{
					SlackConfig: &triggers_pb.SlackTriggerConfig{
						SigningSecret: &common_pb.SecretValue{
							Source: &common_pb.SecretValue_Text{Text: "slack-test-secret"},
						},
						ChannelIds: []string{"C123"},
					},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	// Event from wrong channel should be filtered
	body := `{
		"type": "event_callback",
		"event": {
			"type": "app_mention",
			"channel": "C999",
			"user": "U456"
		}
	}`
	req := signedSlackRequest(body, "slack-test-secret")
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "slack-trigger")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "filtered")
	assert.Empty(t, executor.executions)
}

func TestWebhookHandler_SlackTriggerType_BotFilter(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"slack-trigger": {
				TriggerId: "slack-trigger",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_SlackConfig{
					SlackConfig: &triggers_pb.SlackTriggerConfig{
						SigningSecret: &common_pb.SecretValue{
							Source: &common_pb.SecretValue_Text{Text: "slack-test-secret"},
						},
						BotUserId: "UBOT",
					},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	// Event from bot should be filtered
	body := `{
		"type": "event_callback",
		"event": {
			"type": "app_mention",
			"channel": "C123",
			"user": "UBOT"
		}
	}`
	req := signedSlackRequest(body, "slack-test-secret")
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "slack-trigger")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "filtered")
	assert.Empty(t, executor.executions)
}

func TestWebhookHandler_SlackTriggerType_Challenge(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"slack-trigger": {
				TriggerId: "slack-trigger",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_SLACK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_SlackConfig{
					SlackConfig: &triggers_pb.SlackTriggerConfig{},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	// URL verification challenge
	body := `{"type": "url_verification", "challenge": "slack-challenge-123"}`
	req := httptest.NewRequest("POST", "/webhook/slack-trigger", strings.NewReader(body))
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "slack-trigger")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "slack-challenge-123")
	assert.Empty(t, executor.executions)
}
