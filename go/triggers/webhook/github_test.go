// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	common_pb "github.com/wolveflake/wolveflow/proto/common"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

func githubRequest(body, secret, event string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/v1/webhooks/trigger-gh", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(GitHubEventHeader, event)
	req.Header.Set(GitHubDeliveryHeader, "delivery-123")
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(body))
		req.Header.Set(GitHubSignatureHeader, "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	return req
}

func githubHandler(eventTypes ...string) (*WebhookHandler, *mockTriggerExecutor) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"trigger-gh": {
				TriggerId: "trigger-gh",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_WebhookConfig{
					WebhookConfig: &triggers_pb.WebhookTriggerConfig{
						WebhookType: "github",
						EventTypes:  eventTypes,
						Secret: &common_pb.SecretValue{
							Source: &common_pb.SecretValue_Text{Text: "gh-secret"},
						},
					},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	return NewWebhookHandler(getter, executor, nil), executor
}

func TestGitHubValidator_Signature(t *testing.T) {
	v := NewGitHubValidator()
	body := `{"action":"opened"}`

	assert.NoError(t, v.ValidateRequest(githubRequest(body, "gh-secret", "issues"), []byte(body), "gh-secret"))
	assert.Error(t, v.ValidateRequest(githubRequest(body, "wrong", "issues"), []byte(body), "gh-secret"), "wrong secret")
	assert.Error(t, v.ValidateRequest(githubRequest(body, "", "issues"), []byte(body), "gh-secret"), "missing header")

	bad := githubRequest(body, "gh-secret", "issues")
	bad.Header.Set(GitHubSignatureHeader, "sha1=abcdef")
	assert.Error(t, v.ValidateRequest(bad, []byte(body), "gh-secret"), "wrong scheme")
}

func TestGitHubValidator_ShouldProcess(t *testing.T) {
	v := NewGitHubValidator()
	payload := map[string]interface{}{"action": "opened"}
	req := githubRequest(`{}`, "", "issues")
	assert.Equal(t, "issues", AnnotateGitHubPayload(payload, req))
	assert.Equal(t, "issues", payload["github_event"])
	assert.Equal(t, "issues.opened", payload["event_type"])
	assert.Equal(t, "delivery-123", payload["github_delivery"])

	assert.True(t, v.ShouldProcess(payload, nil), "no filter")
	assert.True(t, v.ShouldProcess(payload, []string{"issues.opened"}), "event.action")
	assert.True(t, v.ShouldProcess(payload, []string{"issues"}), "bare event")
	assert.True(t, v.ShouldProcess(payload, []string{"Issues.Opened"}), "case-insensitive")
	assert.False(t, v.ShouldProcess(payload, []string{"issues.closed", "pull_request"}), "other events")
}

func TestWebhookHandler_GitHub_EventAnnotatedAndExecuted(t *testing.T) {
	handler, executor := githubHandler("issues.opened")
	body := `{"action":"opened","issue":{"number":7,"title":"Login broken"},"repository":{"full_name":"acme/app"}}`
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, githubRequest(body, "gh-secret", "issues"), "trigger-gh")

	assert.Equal(t, http.StatusOK, w.Code)
	if assert.Len(t, executor.executions, 1) {
		assert.Equal(t, "trigger-gh", executor.executions[0].GetTriggerId())
	}
}

func TestWebhookHandler_GitHub_FilteredEventNotExecuted(t *testing.T) {
	handler, executor := githubHandler("issues.opened")
	body := `{"action":"closed","issue":{"number":7}}`
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, githubRequest(body, "gh-secret", "issues"), "trigger-gh")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "filtered")
	assert.Len(t, executor.executions, 0)
}

func TestWebhookHandler_GitHub_PingAcknowledgedWithoutRun(t *testing.T) {
	handler, executor := githubHandler()
	body := `{"zen":"Keep it logically awesome.","hook_id":1}`
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, githubRequest(body, "gh-secret", "ping"), "trigger-gh")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "pong")
	assert.Len(t, executor.executions, 0)
}

func TestWebhookHandler_GitHub_BadSignatureRejected(t *testing.T) {
	handler, executor := githubHandler()
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, githubRequest(`{"action":"opened"}`, "not-the-secret", "issues"), "trigger-gh")

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Len(t, executor.executions, 0)
}
