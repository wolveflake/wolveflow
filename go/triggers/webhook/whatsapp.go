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
	// WhatsAppSignatureHeader is the header containing the HMAC-SHA256 signature.
	// WhatsApp Cloud API uses the same Meta webhook infrastructure as Instagram.
	WhatsAppSignatureHeader = "X-Hub-Signature-256"
)

// WhatsAppValidator validates WhatsApp Cloud API webhook requests using HMAC-SHA256.
// WhatsApp (via Meta's Graph API) signs webhook payloads with the app secret.
type WhatsAppValidator struct{}

// NewWhatsAppValidator creates a new WhatsApp webhook validator.
func NewWhatsAppValidator() *WhatsAppValidator {
	return &WhatsAppValidator{}
}

// ValidateRequest validates the WhatsApp request signature.
func (v *WhatsAppValidator) ValidateRequest(r *http.Request, body []byte, secret string) error {
	if secret == "" {
		return nil
	}

	signature := r.Header.Get(WhatsAppSignatureHeader)
	if signature == "" {
		return fmt.Errorf("missing WhatsApp signature header")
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

// ParsePayload parses the WhatsApp Cloud API webhook payload.
// WhatsApp sends events in the format:
//
//	{"object": "whatsapp_business_account", "entry": [{"id": "...", "changes": [{"value": {...}, "field": "messages"}]}]}
func (v *WhatsAppValidator) ParsePayload(body []byte) (map[string]interface{}, error) {
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}

	result := map[string]interface{}{
		"whatsapp": payload,
	}

	// Extract commonly used fields
	if object, ok := payload["object"].(string); ok {
		result["object_type"] = object
	}

	// Extract first entry's changes for convenience
	if entries, ok := payload["entry"].([]interface{}); ok && len(entries) > 0 {
		if entry, ok := entries[0].(map[string]interface{}); ok {
			result["entry"] = entry

			if changes, ok := entry["changes"].([]interface{}); ok && len(changes) > 0 {
				result["changes"] = changes
				if change, ok := changes[0].(map[string]interface{}); ok {
					// Extract the field name as event_type (e.g., "messages", "statuses")
					if field, ok := change["field"].(string); ok {
						result["event_type"] = field
					}

					// Extract the value object for convenience
					if value, ok := change["value"].(map[string]interface{}); ok {
						result["value"] = value

						// Extract phone number ID
						if metadata, ok := value["metadata"].(map[string]interface{}); ok {
							if phoneNumberID, ok := metadata["phone_number_id"].(string); ok {
								result["phone_number_id"] = phoneNumberID
							}
							if displayPhone, ok := metadata["display_phone_number"].(string); ok {
								result["display_phone_number"] = displayPhone
							}
						}

						// Extract sender from first message
						if messages, ok := value["messages"].([]interface{}); ok && len(messages) > 0 {
							if msg, ok := messages[0].(map[string]interface{}); ok {
								if from, ok := msg["from"].(string); ok {
									result["sender_id"] = from
								}
								if msgType, ok := msg["type"].(string); ok {
									result["message_type"] = msgType
								}
								// Extract text body for text messages
								if text, ok := msg["text"].(map[string]interface{}); ok {
									if body, ok := text["body"].(string); ok {
										result["text"] = body
									}
								}
							}
						}

						// Extract statuses
						if statuses, ok := value["statuses"].([]interface{}); ok && len(statuses) > 0 {
							result["statuses"] = statuses
							if st, ok := statuses[0].(map[string]interface{}); ok {
								if status, ok := st["status"].(string); ok {
									result["message_status"] = status
								}
								if recipientID, ok := st["recipient_id"].(string); ok {
									result["recipient_id"] = recipientID
								}
							}
						}
					}
				}
			}
		}
	}

	return result, nil
}

// ShouldProcess checks if this WhatsApp event matches the configured event types.
func (v *WhatsAppValidator) ShouldProcess(payload map[string]interface{}, eventTypes []string) bool {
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

// HandleChallenge returns nil — WhatsApp verification is done via GET requests,
// not POST bodies. GET verification is handled at the HTTP routing level.
func (v *WhatsAppValidator) HandleChallenge(body []byte) []byte {
	return nil
}
