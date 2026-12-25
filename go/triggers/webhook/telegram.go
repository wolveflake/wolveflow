// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const (
	// TelegramSecretTokenHeader is the header Telegram uses for webhook authentication.
	// Set via the secret_token parameter in the setWebhook API call.
	TelegramSecretTokenHeader = "X-Telegram-Bot-Api-Secret-Token"
)

// TelegramValidator validates Telegram webhook requests.
// Telegram authenticates webhooks via a secret token sent in the
// X-Telegram-Bot-Api-Secret-Token header (simple string comparison).
type TelegramValidator struct{}

// NewTelegramValidator creates a new Telegram webhook validator.
func NewTelegramValidator() *TelegramValidator {
	return &TelegramValidator{}
}

// ValidateRequest validates the Telegram request by comparing the secret token header.
func (v *TelegramValidator) ValidateRequest(r *http.Request, body []byte, secret string) error {
	if secret == "" {
		return nil
	}

	token := r.Header.Get(TelegramSecretTokenHeader)
	if token == "" {
		return fmt.Errorf("missing Telegram secret token header")
	}

	if token != secret {
		return fmt.Errorf("secret token mismatch")
	}

	return nil
}

// ParsePayload parses the Telegram Update payload.
// Telegram sends updates in the format:
//
//	{"update_id": 123, "message": {"message_id": 1, "chat": {...}, "text": "..."}}
func (v *TelegramValidator) ParsePayload(body []byte) (map[string]interface{}, error) {
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}

	result := map[string]interface{}{
		"telegram": payload,
	}

	// Determine the update type and extract commonly used fields.
	// Telegram updates contain exactly one of: message, edited_message,
	// channel_post, callback_query, inline_query, etc.
	if msg, ok := payload["message"].(map[string]interface{}); ok {
		result["event_type"] = "message"
		v.extractMessageFields(result, msg)
	} else if msg, ok := payload["edited_message"].(map[string]interface{}); ok {
		result["event_type"] = "edited_message"
		v.extractMessageFields(result, msg)
	} else if msg, ok := payload["channel_post"].(map[string]interface{}); ok {
		result["event_type"] = "channel_post"
		v.extractMessageFields(result, msg)
	} else if cbq, ok := payload["callback_query"].(map[string]interface{}); ok {
		result["event_type"] = "callback_query"
		if data, ok := cbq["data"].(string); ok {
			result["callback_data"] = data
		}
		if from, ok := cbq["from"].(map[string]interface{}); ok {
			if id, ok := from["id"].(float64); ok {
				result["user_id"] = int64(id)
			}
		}
	} else if iq, ok := payload["inline_query"].(map[string]interface{}); ok {
		result["event_type"] = "inline_query"
		if query, ok := iq["query"].(string); ok {
			result["query"] = query
		}
	}

	if updateID, ok := payload["update_id"].(float64); ok {
		result["update_id"] = int64(updateID)
	}

	return result, nil
}

// extractMessageFields extracts common fields from a Telegram message object.
func (v *TelegramValidator) extractMessageFields(result map[string]interface{}, msg map[string]interface{}) {
	if text, ok := msg["text"].(string); ok {
		result["text"] = text
	}
	if chat, ok := msg["chat"].(map[string]interface{}); ok {
		if id, ok := chat["id"].(float64); ok {
			result["chat_id"] = int64(id)
		}
		if chatType, ok := chat["type"].(string); ok {
			result["chat_type"] = chatType
		}
	}
	if from, ok := msg["from"].(map[string]interface{}); ok {
		if id, ok := from["id"].(float64); ok {
			result["user_id"] = int64(id)
		}
		if username, ok := from["username"].(string); ok {
			result["username"] = username
		}
	}
}

// ShouldProcess checks if this Telegram update matches the configured event types.
func (v *TelegramValidator) ShouldProcess(payload map[string]interface{}, eventTypes []string) bool {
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

// HandleChallenge returns nil — Telegram does not use challenge-based verification.
func (v *TelegramValidator) HandleChallenge(body []byte) []byte {
	return nil
}

// ShouldProcessWithFilters checks event with additional Telegram-specific filters.
func (v *TelegramValidator) ShouldProcessWithFilters(
	payload map[string]interface{},
	eventTypes []string,
	botUserID string,
) bool {
	if !v.ShouldProcess(payload, eventTypes) {
		return false
	}

	// Filter out bot's own messages
	if botUserID != "" {
		if userID, ok := payload["user_id"].(int64); ok {
			if fmt.Sprintf("%d", userID) == botUserID {
				return false
			}
		}
	}

	return true
}
