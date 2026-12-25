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
	// InstagramSignatureHeader is the header containing the HMAC-SHA256 signature.
	InstagramSignatureHeader = "X-Hub-Signature-256"
)

// InstagramValidator validates Instagram webhook requests using HMAC-SHA256.
// Instagram (via Facebook's Graph API) signs webhook payloads with the app secret.
type InstagramValidator struct{}

// NewInstagramValidator creates a new Instagram webhook validator.
func NewInstagramValidator() *InstagramValidator {
	return &InstagramValidator{}
}

// ValidateRequest validates the Instagram request signature.
func (v *InstagramValidator) ValidateRequest(r *http.Request, body []byte, secret string) error {
	if secret == "" {
		return nil
	}

	signature := r.Header.Get(InstagramSignatureHeader)
	if signature == "" {
		return fmt.Errorf("missing Instagram signature header")
	}

	// Signature format: "sha256=<hex>"
	if !strings.HasPrefix(signature, "sha256=") {
		return fmt.Errorf("invalid signature format")
	}
	sigHex := strings.TrimPrefix(signature, "sha256=")

	// Compute expected HMAC-SHA256
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expectedSig := hex.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(sigHex), []byte(expectedSig)) {
		return fmt.Errorf("signature mismatch")
	}

	return nil
}

// ParsePayload parses the Instagram webhook payload.
// Instagram sends events in the format:
//
//	{"object": "instagram", "entry": [{"id": "...", "time": ..., "messaging": [...]}]}
func (v *InstagramValidator) ParsePayload(body []byte) (map[string]interface{}, error) {
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}

	result := map[string]interface{}{
		"instagram": payload,
	}

	// Extract commonly used fields
	if object, ok := payload["object"].(string); ok {
		result["object_type"] = object
	}

	// Extract first entry's messaging events for convenience
	if entries, ok := payload["entry"].([]interface{}); ok && len(entries) > 0 {
		if entry, ok := entries[0].(map[string]interface{}); ok {
			result["entry"] = entry

			// Extract messaging events
			if messaging, ok := entry["messaging"].([]interface{}); ok && len(messaging) > 0 {
				result["messaging"] = messaging
				if msg, ok := messaging[0].(map[string]interface{}); ok {
					// Extract sender/recipient
					if sender, ok := msg["sender"].(map[string]interface{}); ok {
						if id, ok := sender["id"].(string); ok {
							result["sender_id"] = id
						}
					}
					if recipient, ok := msg["recipient"].(map[string]interface{}); ok {
						if id, ok := recipient["id"].(string); ok {
							result["recipient_id"] = id
						}
					}
					// Determine event type
					if _, ok := msg["message"]; ok {
						result["event_type"] = "messages"
					} else if _, ok := msg["postback"]; ok {
						result["event_type"] = "messaging_postbacks"
					} else if _, ok := msg["referral"]; ok {
						result["event_type"] = "messaging_referrals"
					}
				}
			}

			// Extract changes (for comments, mentions)
			if changes, ok := entry["changes"].([]interface{}); ok && len(changes) > 0 {
				result["changes"] = changes
				if change, ok := changes[0].(map[string]interface{}); ok {
					if field, ok := change["field"].(string); ok {
						result["event_type"] = field
					}
				}
			}
		}
	}

	return result, nil
}

// ShouldProcess checks if this Instagram event matches the configured event types.
func (v *InstagramValidator) ShouldProcess(payload map[string]interface{}, eventTypes []string) bool {
	if len(eventTypes) == 0 {
		return true
	}

	eventType, _ := payload["event_type"].(string)
	if eventType == "" {
		return true
	}

	for _, allowed := range eventTypes {
		if strings.EqualFold(eventType, allowed) {
			return true
		}
	}

	return false
}

// HandleChallenge handles Instagram webhook URL verification.
// Instagram sends GET with hub.mode=subscribe&hub.verify_token=<token>&hub.challenge=<challenge>.
// This is handled at the HTTP level; for POST bodies, we check for verification payloads.
func (v *InstagramValidator) HandleChallenge(body []byte) []byte {
	// Instagram verification is done via GET, not POST body.
	// POST payloads do not contain challenges.
	return nil
}
