// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const (
	// GitHubSignatureHeader carries GitHub's HMAC-SHA256 signature ("sha256=<hex>").
	GitHubSignatureHeader = "X-Hub-Signature-256"
	// GitHubEventHeader names the event ("issues", "pull_request", "ping", ...).
	// GitHub puts the event name in a header, not in the JSON body.
	GitHubEventHeader = "X-GitHub-Event"
	// GitHubDeliveryHeader is GitHub's unique delivery id.
	GitHubDeliveryHeader = "X-GitHub-Delivery"

	// githubEventField and friends are the keys the handler adds to the payload
	// so workflows and event filters can see header-only information.
	githubEventField     = "github_event"
	githubDeliveryField  = "github_delivery"
	githubEventTypeField = "event_type"
)

// GitHubValidator validates GitHub webhook deliveries (webhook_type: "github").
// The webhook secret configured in GitHub must match the trigger's secret.
type GitHubValidator struct{}

// NewGitHubValidator creates a new GitHub webhook validator.
func NewGitHubValidator() *GitHubValidator {
	return &GitHubValidator{}
}

// ValidateRequest checks X-Hub-Signature-256 against the raw body.
func (v *GitHubValidator) ValidateRequest(r *http.Request, body []byte, secret string) error {
	if secret == "" {
		return nil
	}
	signature := r.Header.Get(GitHubSignatureHeader)
	if signature == "" {
		return fmt.Errorf("missing %s header", GitHubSignatureHeader)
	}
	if !strings.HasPrefix(signature, "sha256=") {
		return fmt.Errorf("invalid signature format")
	}
	got, err := hex.DecodeString(strings.TrimPrefix(signature, "sha256="))
	if err != nil {
		return fmt.Errorf("invalid signature encoding")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return fmt.Errorf("signature mismatch")
	}
	return nil
}

// ParsePayload parses the JSON body. Configure the GitHub webhook with
// content type application/json (the default form encoding is not supported).
func (v *GitHubValidator) ParsePayload(body []byte) (map[string]interface{}, error) {
	payload := map[string]interface{}{}
	if len(body) == 0 {
		return payload, nil
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid JSON payload: %w", err)
	}
	return payload, nil
}

// ShouldProcess matches configured event types against either the bare
// event name ("issues") or event plus action ("issues.opened"). Both are
// populated on the payload by AnnotateGitHubPayload before this is called.
func (v *GitHubValidator) ShouldProcess(payload map[string]interface{}, eventTypes []string) bool {
	if len(eventTypes) == 0 {
		return true
	}
	event, _ := payload[githubEventField].(string)
	eventType, _ := payload[githubEventTypeField].(string)
	for _, allowed := range eventTypes {
		if strings.EqualFold(allowed, event) || strings.EqualFold(allowed, eventType) {
			return true
		}
	}
	return false
}

// HandleChallenge: GitHub has no URL challenge. Its "ping" delivery is
// handled by the webhook handler after signature validation.
func (v *GitHubValidator) HandleChallenge(body []byte) []byte {
	return nil
}

// AnnotateGitHubPayload copies header-only delivery metadata into the payload:
// github_event, github_delivery, and event_type ("<event>.<action>" when the
// body carries an action, else "<event>"). Returns the event name.
func AnnotateGitHubPayload(payload map[string]interface{}, r *http.Request) string {
	event := strings.TrimSpace(r.Header.Get(GitHubEventHeader))
	if event == "" {
		return ""
	}
	payload[githubEventField] = event
	if delivery := r.Header.Get(GitHubDeliveryHeader); delivery != "" {
		payload[githubDeliveryField] = delivery
	}
	eventType := event
	if action, ok := payload["action"].(string); ok && action != "" {
		eventType = event + "." + action
	}
	payload[githubEventTypeField] = eventType
	return event
}
