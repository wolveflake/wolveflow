// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package state_engine

import "os"

// Disable safehttp's config-save URL check for tests — sub-workflow
// tests register inline configs with mock lambda URLs on loopback.
func init() {
	os.Setenv("SAFEHTTP_DISABLE_SAVE_CHECK", "1")
}
