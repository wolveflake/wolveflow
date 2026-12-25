// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package model_memory

import "os"

// Disable safehttp's config-save URL check for tests — they insert
// workflow configs with URLs pointing at loopback / private addresses
// for in-process mock lambdas.
func init() {
	os.Setenv("SAFEHTTP_DISABLE_SAVE_CHECK", "1")
}
