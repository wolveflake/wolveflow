// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import "net/http"

// SetTestHeaders writes the tenant + admin-role headers onto an HTTP
// request so handlers that call RequireMinOrgRole see a valid admin
// caller. Mirrors the defaults of TestContext. Use only in tests.
func SetTestHeaders(req *http.Request, orgID, userID string) {
	req.Header.Set(HeaderOrgID, orgID)
	req.Header.Set(HeaderUserID, userID)
	req.Header.Set(HeaderOrgRole, RoleAdmin)
}
