// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	common_pb "github.com/wolveflake/wolveflow/proto/common"
	triggers_pb "github.com/wolveflake/wolveflow/proto/triggers"
)

// mockTriggerGetter implements TriggerGetter for testing.
type mockTriggerGetter struct {
	triggers map[string]*triggers_pb.Trigger
}

func (m *mockTriggerGetter) GetTrigger(ctx context.Context, triggerID string) (*triggers_pb.Trigger, error) {
	trigger, ok := m.triggers[triggerID]
	if !ok {
		return nil, ErrTriggerNotFound
	}
	return trigger, nil
}

var ErrTriggerNotFound = &triggerNotFoundError{}

type triggerNotFoundError struct{}

func (e *triggerNotFoundError) Error() string { return "trigger not found" }

// mockTriggerExecutor implements TriggerExecutor for testing.
type mockTriggerExecutor struct {
	executions []*triggers_pb.TriggerExecution
}

func (m *mockTriggerExecutor) Execute(trigger *triggers_pb.Trigger, payload map[string]interface{}) (*triggers_pb.TriggerExecution, error) {
	exec := &triggers_pb.TriggerExecution{
		ExecutionId: "exec-1",
		TriggerId:   trigger.GetTriggerId(),
		WorkflowId:  "workflow-1",
		Status:      triggers_pb.TriggerExecution_EXECUTION_STATUS_SUCCESS,
	}
	m.executions = append(m.executions, exec)
	return exec, nil
}

func TestWebhookHandler_Success(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"trigger-1": {
				TriggerId: "trigger-1",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_WebhookConfig{
					WebhookConfig: &triggers_pb.WebhookTriggerConfig{
						WebhookType: "generic",
						Secret: &common_pb.SecretValue{
							Source: &common_pb.SecretValue_Text{Text: "test-secret"},
						},
					},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	req := signedGenericRequest(`{"foo": "bar"}`, "test-secret")
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Len(t, executor.executions, 1)
}

func TestWebhookHandler_TriggerNotFound(t *testing.T) {
	getter := &mockTriggerGetter{triggers: map[string]*triggers_pb.Trigger{}}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	req := httptest.NewRequest("POST", "/webhook/nonexistent", strings.NewReader(`{}`))
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "nonexistent")

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestWebhookHandler_TriggerDisabled(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"trigger-1": {
				TriggerId: "trigger-1",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_DISABLED,
				Config: &triggers_pb.Trigger_WebhookConfig{
					WebhookConfig: &triggers_pb.WebhookTriggerConfig{
						Secret: &common_pb.SecretValue{
							Source: &common_pb.SecretValue_Text{Text: "disabled-secret"},
						},
					},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	req := signedGenericRequest(`{}`, "disabled-secret")
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestWebhookHandler_NotWebhookTrigger(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"trigger-1": {
				TriggerId: "trigger-1",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_CRON,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	req := httptest.NewRequest("POST", "/webhook/trigger-1", strings.NewReader(`{}`))
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestWebhookHandler_InvalidJSON(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"trigger-1": {
				TriggerId: "trigger-1",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_WebhookConfig{
					WebhookConfig: &triggers_pb.WebhookTriggerConfig{
						Secret: &common_pb.SecretValue{
							Source: &common_pb.SecretValue_Text{Text: "json-secret"},
						},
					},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	req := signedGenericRequest(`not json`, "json-secret")
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestWebhookHandler_EmptyBody(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"trigger-1": {
				TriggerId: "trigger-1",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_WebhookConfig{
					WebhookConfig: &triggers_pb.WebhookTriggerConfig{
						Secret: &common_pb.SecretValue{
							Source: &common_pb.SecretValue_Text{Text: "empty-secret"},
						},
					},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	req := signedGenericRequest(``, "empty-secret")
	w := httptest.NewRecorder()

	handler.HandleWebhook(w, req, "trigger-1")

	// Empty body should be accepted for generic webhooks
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestGenericValidator_ParsePayload(t *testing.T) {
	v := &GenericValidator{}

	payload, err := v.ParsePayload([]byte(`{"key": "value"}`))
	require.NoError(t, err)
	assert.Equal(t, "value", payload["key"])
}

func TestGenericValidator_ParsePayloadEmpty(t *testing.T) {
	v := &GenericValidator{}

	payload, err := v.ParsePayload([]byte(``))
	require.NoError(t, err)
	assert.Empty(t, payload)
}

func TestGenericValidator_ParsePayloadInvalid(t *testing.T) {
	v := &GenericValidator{}

	_, err := v.ParsePayload([]byte(`not json`))
	assert.Error(t, err)
}

func TestGenericValidator_AlwaysProcesses(t *testing.T) {
	v := &GenericValidator{}

	assert.True(t, v.ShouldProcess(nil, nil))
	assert.True(t, v.ShouldProcess(nil, []string{"event"}))
}

type expectSecretValidator struct {
	expected string
}

func (v *expectSecretValidator) ValidateRequest(_ *http.Request, _ []byte, secret string) error {
	if secret != v.expected {
		return assert.AnError
	}
	return nil
}

func (v *expectSecretValidator) ParsePayload(_ []byte) (map[string]interface{}, error) {
	return map[string]interface{}{}, nil
}

func (v *expectSecretValidator) ShouldProcess(_ map[string]interface{}, _ []string) bool {
	return true
}

func (v *expectSecretValidator) HandleChallenge(_ []byte) []byte {
	return nil
}

func TestWebhookHandler_UsesWebhookConfigSecretValue(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"trigger-1": {
				TriggerId: "trigger-1",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_WebhookConfig{
					WebhookConfig: &triggers_pb.WebhookTriggerConfig{
						WebhookType: "expect-secret",
						Secret: &common_pb.SecretValue{
							Source: &common_pb.SecretValue_Text{Text: "cfg-secret"},
						},
					},
				},
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)
	handler.RegisterValidator("expect-secret", &expectSecretValidator{expected: "cfg-secret"})

	req := httptest.NewRequest("POST", "/webhook/trigger-1", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Len(t, executor.executions, 1)
}

func TestWebhookHandler_UsesLegacyConfigurationValueSecretObject(t *testing.T) {
	getter := &mockTriggerGetter{
		triggers: map[string]*triggers_pb.Trigger{
			"trigger-1": {
				TriggerId: "trigger-1",
				Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
				Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
				Config: &triggers_pb.Trigger_WebhookConfig{
					WebhookConfig: &triggers_pb.WebhookTriggerConfig{
						WebhookType: "expect-secret",
					},
				},
				ConfigurationValues: mustStruct(t, map[string]interface{}{
					"secret": map[string]interface{}{
						"text": "legacy-inline-secret",
					},
				}),
			},
		},
	}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)
	handler.RegisterValidator("expect-secret", &expectSecretValidator{expected: "legacy-inline-secret"})

	req := httptest.NewRequest("POST", "/webhook/trigger-1", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Len(t, executor.executions, 1)
}

func TestGenericValidator_HMAC_Valid(t *testing.T) {
	v := &GenericValidator{}
	body := []byte(`{"event":"test"}`)
	secret := "my-secret"

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest("POST", "/", strings.NewReader(string(body)))
	req.Header.Set(GenericSignatureHeader, sig)

	err := v.ValidateRequest(req, body, secret)
	assert.NoError(t, err)
}

func TestGenericValidator_HMAC_ValidWithPrefix(t *testing.T) {
	v := &GenericValidator{}
	body := []byte(`{"event":"test"}`)
	secret := "my-secret"

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest("POST", "/", strings.NewReader(string(body)))
	req.Header.Set(GenericSignatureHeader, sig)

	err := v.ValidateRequest(req, body, secret)
	assert.NoError(t, err)
}

func TestGenericValidator_HMAC_Invalid(t *testing.T) {
	v := &GenericValidator{}
	body := []byte(`{"event":"test"}`)

	req := httptest.NewRequest("POST", "/", strings.NewReader(string(body)))
	req.Header.Set(GenericSignatureHeader, "badsignature")

	err := v.ValidateRequest(req, body, "my-secret")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "mismatch")
}

func TestGenericValidator_HMAC_MissingHeader(t *testing.T) {
	v := &GenericValidator{}
	body := []byte(`{"event":"test"}`)

	req := httptest.NewRequest("POST", "/", strings.NewReader(string(body)))

	err := v.ValidateRequest(req, body, "my-secret")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "missing")
}

func TestGenericValidator_HMAC_NoSecret(t *testing.T) {
	v := &GenericValidator{}
	body := []byte(`{"event":"test"}`)

	req := httptest.NewRequest("POST", "/", strings.NewReader(string(body)))

	err := v.ValidateRequest(req, body, "")
	assert.NoError(t, err) // No secret = skip validation
}

func TestWebhook_BodySizeLimit(t *testing.T) {
	getter := &mockTriggerGetter{triggers: map[string]*triggers_pb.Trigger{
		"trigger-1": {
			TriggerId: "trigger-1",
			Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		},
	}}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	// Create a body larger than MaxWebhookBodySize
	bigBody := strings.Repeat("x", MaxWebhookBodySize+100)
	req := httptest.NewRequest("POST", "/webhook/trigger-1", strings.NewReader(bigBody))
	w := httptest.NewRecorder()
	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
}

type mockRateLimiter struct {
	allowed bool
}

func (m *mockRateLimiter) Allow(_ context.Context, _, _ string, _ int32) (bool, error) {
	return m.allowed, nil
}

func TestWebhook_RateLimit_Denied(t *testing.T) {
	getter := &mockTriggerGetter{triggers: map[string]*triggers_pb.Trigger{
		"trigger-1": {
			TriggerId: "trigger-1",
			Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		},
	}}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil, &mockRateLimiter{allowed: false})

	req := httptest.NewRequest("POST", "/webhook/trigger-1", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusTooManyRequests, w.Code)
	assert.Len(t, executor.executions, 0)
}

func TestWebhook_RateLimit_Allowed(t *testing.T) {
	getter := &mockTriggerGetter{triggers: map[string]*triggers_pb.Trigger{
		"trigger-1": {
			TriggerId: "trigger-1",
			Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
			Config: &triggers_pb.Trigger_WebhookConfig{
				WebhookConfig: &triggers_pb.WebhookTriggerConfig{
					Secret: &common_pb.SecretValue{
						Source: &common_pb.SecretValue_Text{Text: "ratelimit-secret"},
					},
				},
			},
		},
	}}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil, &mockRateLimiter{allowed: true})

	req := signedGenericRequest(`{}`, "ratelimit-secret")
	w := httptest.NewRecorder()
	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestWebhookHandler_RejectsTriggerWithoutSecret(t *testing.T) {
	getter := &mockTriggerGetter{triggers: map[string]*triggers_pb.Trigger{
		"trigger-1": {
			TriggerId: "trigger-1",
			Status:    triggers_pb.TriggerStatus_TRIGGER_STATUS_ENABLED,
			Type:      triggers_pb.TriggerType_TRIGGER_TYPE_WEBHOOK,
		},
	}}
	executor := &mockTriggerExecutor{}
	handler := NewWebhookHandler(getter, executor, nil)

	req := httptest.NewRequest("POST", "/webhook/trigger-1", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	handler.HandleWebhook(w, req, "trigger-1")

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Len(t, executor.executions, 0)
}

func mustStruct(t *testing.T, v map[string]interface{}) *structpb.Struct {
	t.Helper()
	s, err := structpb.NewStruct(v)
	require.NoError(t, err)
	return s
}

func signedGenericRequest(body, secret string) *http.Request {
	req := httptest.NewRequest("POST", "/", strings.NewReader(body))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	req.Header.Set(GenericSignatureHeader, hex.EncodeToString(mac.Sum(nil)))
	return req
}
