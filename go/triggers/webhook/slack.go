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
	"strconv"
	"strings"
	"time"
)

const (
	// SlackSignatureHeader is the header containing the request signature.
	SlackSignatureHeader = "X-Slack-Signature"
	// SlackTimestampHeader is the header containing the request timestamp.
	SlackTimestampHeader = "X-Slack-Request-Timestamp"
	// SlackSignatureVersion is the current signature version.
	SlackSignatureVersion = "v0"
	// SlackTimestampMaxAge is the maximum age of a valid timestamp (5 minutes).
	SlackTimestampMaxAge = 5 * time.Minute
)

// SlackValidator validates Slack webhook requests using HMAC-SHA256 signatures.
type SlackValidator struct{}

// NewSlackValidator creates a new Slack webhook validator.
func NewSlackValidator() *SlackValidator {
	return &SlackValidator{}
}

// ValidateRequest validates the Slack request signature.
func (v *SlackValidator) ValidateRequest(r *http.Request, body []byte, secret string) error {
	// If no secret is configured, skip validation
	if secret == "" {
		return nil
	}

	signature := r.Header.Get(SlackSignatureHeader)
	timestamp := r.Header.Get(SlackTimestampHeader)

	if signature == "" || timestamp == "" {
		return fmt.Errorf("missing Slack signature headers")
	}

	// Verify timestamp is recent (prevent replay attacks)
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid timestamp: %w", err)
	}

	requestTime := time.Unix(ts, 0)
	if time.Since(requestTime) > SlackTimestampMaxAge {
		return fmt.Errorf("request timestamp too old")
	}

	// Build signature base string
	sigBaseString := fmt.Sprintf("%s:%s:%s", SlackSignatureVersion, timestamp, string(body))

	// Compute expected signature
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(sigBaseString))
	expectedSig := SlackSignatureVersion + "=" + hex.EncodeToString(mac.Sum(nil))

	// Compare signatures using constant-time comparison
	if !hmac.Equal([]byte(signature), []byte(expectedSig)) {
		return fmt.Errorf("signature mismatch")
	}

	return nil
}

// ParsePayload parses the Slack event payload.
func (v *SlackValidator) ParsePayload(body []byte) (map[string]interface{}, error) {
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}

	// Normalize Slack payload structure
	// Slack Events API wraps the actual event in an "event" field
	result := map[string]interface{}{
		"slack": payload,
	}

	// Extract commonly used fields for easier access
	if event, ok := payload["event"].(map[string]interface{}); ok {
		result["event"] = event
		if eventType, ok := event["type"].(string); ok {
			result["event_type"] = eventType
		}
		if user, ok := event["user"].(string); ok {
			result["user"] = user
		}
		if channel, ok := event["channel"].(string); ok {
			result["channel"] = channel
		}
		if text, ok := event["text"].(string); ok {
			result["text"] = text
		}
	}

	// Extract team info
	if teamID, ok := payload["team_id"].(string); ok {
		result["team_id"] = teamID
	}

	return result, nil
}

// ShouldProcess checks if this Slack event matches the configured event types.
func (v *SlackValidator) ShouldProcess(payload map[string]interface{}, eventTypes []string) bool {
	// If no event types configured, process all events
	if len(eventTypes) == 0 {
		return true
	}

	// Get the event type from the payload
	eventType, _ := payload["event_type"].(string)
	if eventType == "" {
		// Try to get from nested slack.event.type
		if slack, ok := payload["slack"].(map[string]interface{}); ok {
			if event, ok := slack["event"].(map[string]interface{}); ok {
				eventType, _ = event["type"].(string)
			}
		}
	}

	// Check if event type matches any configured type
	for _, allowed := range eventTypes {
		if strings.EqualFold(eventType, allowed) {
			return true
		}
	}

	return false
}

// HandleChallenge handles Slack URL verification challenges.
func (v *SlackValidator) HandleChallenge(body []byte) []byte {
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil
	}

	// Check for URL verification challenge
	if challengeType, ok := payload["type"].(string); ok && challengeType == "url_verification" {
		if challenge, ok := payload["challenge"].(string); ok {
			response := map[string]string{"challenge": challenge}
			responseBytes, _ := json.Marshal(response)
			return responseBytes
		}
	}

	return nil
}

// ShouldProcessWithFilters checks if the event should be processed with additional Slack-specific filters.
// This extends ShouldProcess with channel and bot user filtering.
func (v *SlackValidator) ShouldProcessWithFilters(
	payload map[string]interface{},
	eventTypes []string,
	channelIDs []string,
	botUserID string,
) bool {
	// First check event type filter
	if !v.ShouldProcess(payload, eventTypes) {
		return false
	}

	// Filter by channel IDs
	if len(channelIDs) > 0 {
		channel := v.extractChannel(payload)
		if channel != "" && !containsString(channelIDs, channel) {
			return false
		}
	}

	// Filter out bot's own messages
	if botUserID != "" {
		user := v.extractUser(payload)
		if user == botUserID {
			return false
		}
	}

	// Always filter out messages with bot_id or subtype "bot_message" to prevent
	// infinite loops where the bot's own replies trigger new workflow executions.
	if v.isBotMessage(payload) {
		return false
	}

	return true
}

// isBotMessage checks if the Slack event should be filtered out.
// Filters: bot messages (bot_id or subtype "bot_message"), message edits
// (subtype "message_changed" from link unfurling), and deletions.
func (v *SlackValidator) isBotMessage(payload map[string]interface{}) bool {
	event, _ := payload["event"].(map[string]interface{})
	if event == nil {
		if slack, ok := payload["slack"].(map[string]interface{}); ok {
			event, _ = slack["event"].(map[string]interface{})
		}
	}
	if event == nil {
		return false
	}

	if _, hasBotID := event["bot_id"]; hasBotID {
		return true
	}
	subtype, _ := event["subtype"].(string)
	if subtype == "bot_message" || subtype == "message_changed" || subtype == "message_deleted" {
		return true
	}

	return false
}

// extractChannel extracts the channel ID from the payload.
func (v *SlackValidator) extractChannel(payload map[string]interface{}) string {
	// Try top-level channel (from ParsePayload normalization)
	if channel, ok := payload["channel"].(string); ok {
		return channel
	}

	// Try nested slack.event.channel
	if slack, ok := payload["slack"].(map[string]interface{}); ok {
		if event, ok := slack["event"].(map[string]interface{}); ok {
			if channel, ok := event["channel"].(string); ok {
				return channel
			}
		}
	}

	return ""
}

// extractUser extracts the user ID from the payload.
func (v *SlackValidator) extractUser(payload map[string]interface{}) string {
	// Try top-level user (from ParsePayload normalization)
	if user, ok := payload["user"].(string); ok {
		return user
	}

	// Try nested slack.event.user
	if slack, ok := payload["slack"].(map[string]interface{}); ok {
		if event, ok := slack["event"].(map[string]interface{}); ok {
			if user, ok := event["user"].(string); ok {
				return user
			}
		}
	}

	return ""
}

// containsString checks if a slice contains a string.
func containsString(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}
