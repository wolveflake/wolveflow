// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package wolveflow_memory

import "os"

// Disable safehttp's config-save URL check for tests in this package —
// they store workflow configs whose lambda URLs point at httptest
// servers on loopback / link-local / private addresses that production
// would correctly reject. Runtime dial-time protection still applies
// where tests don't override HTTPClient.
func init() {
	os.Setenv("SAFEHTTP_DISABLE_SAVE_CHECK", "1")
}
