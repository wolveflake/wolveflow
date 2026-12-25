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
	// SnapchatSignatureHeader is the header containing the HMAC-SHA256 signature.
	SnapchatSignatureHeader = "X-Snap-Signature"
)

// SnapchatValidator validates Snapchat webhook requests using HMAC-SHA256.
type SnapchatValidator struct{}

// NewSnapchatValidator creates a new Snapchat webhook validator.
func NewSnapchatValidator() *SnapchatValidator {
	return &SnapchatValidator{}
}

// ValidateRequest validates the Snapchat request signature.
func (v *SnapchatValidator) ValidateRequest(r *http.Request, body []byte, secret string) error {
	if secret == "" {
		return nil
	}

	signature := r.Header.Get(SnapchatSignatureHeader)
	if signature == "" {
		return fmt.Errorf("missing Snapchat signature header")
	}

	// Compute expected HMAC-SHA256
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expectedSig := hex.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(signature), []byte(expectedSig)) {
		return fmt.Errorf("signature mismatch")
	}

	return nil
}

// ParsePayload parses the Snapchat webhook payload.
// Snapchat sends events like:
//
//	{"event_type": "conversion", "event_conversion_type": "WEB", "snap_app_id": "...", ...}
func (v *SnapchatValidator) ParsePayload(body []byte) (map[string]interface{}, error) {
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}

	result := map[string]interface{}{
		"snapchat": payload,
	}

	// Extract commonly used fields
	if eventType, ok := payload["event_type"].(string); ok {
		result["event_type"] = eventType
	}
	if snapAppID, ok := payload["snap_app_id"].(string); ok {
		result["snap_app_id"] = snapAppID
	}
	if pixelID, ok := payload["pixel_id"].(string); ok {
		result["pixel_id"] = pixelID
	}
	if requestID, ok := payload["request_id"].(string); ok {
		result["request_id"] = requestID
	}
	if description, ok := payload["description"].(string); ok {
		result["description"] = description
	}

	return result, nil
}

// ShouldProcess checks if this Snapchat event matches the configured event types.
func (v *SnapchatValidator) ShouldProcess(payload map[string]interface{}, eventTypes []string) bool {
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

// HandleChallenge returns nil — Snapchat does not use challenge-based verification.
func (v *SnapchatValidator) HandleChallenge(body []byte) []byte {
	return nil
}

// ShouldProcessWithFilters checks event with additional Snapchat-specific filters.
func (v *SnapchatValidator) ShouldProcessWithFilters(
	payload map[string]interface{},
	eventTypes []string,
	snapAppID string,
) bool {
	if !v.ShouldProcess(payload, eventTypes) {
		return false
	}

	// Filter by snap_app_id
	if snapAppID != "" {
		payloadAppID, _ := payload["snap_app_id"].(string)
		if payloadAppID != "" && payloadAppID != snapAppID {
			return false
		}
	}

	return true
}
