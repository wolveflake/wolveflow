// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package secret

import (
	"crypto/sha1"
	"encoding/hex"
	"strings"
	"unicode"
)

const (
	maxK8sNameLength = 63
	maxK8sKeyLength  = 253
)

// BuildManagedSecretName creates a deterministic DNS-1123 label-compliant name.
func BuildManagedSecretName(parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := sanitizeK8sNamePart(p); s != "" {
			cleaned = append(cleaned, s)
		}
	}
	if len(cleaned) == 0 {
		cleaned = []string{"wolveflow", "secret"}
	}

	name := strings.Join(cleaned, "-")
	if len(name) <= maxK8sNameLength {
		return name
	}

	sum := shortHash(name)
	prefix := strings.Trim(name[:maxK8sNameLength-len(sum)-1], "-")
	if prefix == "" {
		prefix = "wolveflow"
	}
	return prefix + "-" + sum
}

// NormalizeSecretKey converts a free-form field name into a Kubernetes secret data key.
func NormalizeSecretKey(raw string) string {
	var b strings.Builder
	raw = strings.TrimSpace(raw)
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('_')
	}
	key := strings.Trim(b.String(), "._-")
	if key == "" {
		key = "value"
	}
	if len(key) <= maxK8sKeyLength {
		return key
	}
	sum := shortHash(key)
	return key[:maxK8sKeyLength-len(sum)-1] + "_" + sum
}

func sanitizeK8sNamePart(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return ""
	}

	var b strings.Builder
	lastDash := false
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}

	out := strings.Trim(b.String(), "-")
	if out == "" {
		return ""
	}
	return out
}

func shortHash(v string) string {
	sum := sha1.Sum([]byte(v))
	return hex.EncodeToString(sum[:])[:8]
}
