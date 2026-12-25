// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package workflow_api

import "os"

// Disable safehttp's config-save URL check for tests — they trigger
// workflows whose inline configs reference localhost lambda URLs.
func init() {
	os.Setenv("SAFEHTTP_DISABLE_SAVE_CHECK", "1")
}
