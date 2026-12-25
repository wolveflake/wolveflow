// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import "context"

// Identity is a verified caller as established by an authentication provider
// (for example the hosted service's identity-provider middleware). Tenant and
// role checks in this package read it without depending on any provider.
type Identity struct {
	OrgID   string
	UserID  string
	OrgRole string
}

type identityKey struct{}

// ContextWithIdentity returns a copy of ctx carrying the verified identity.
// Only authentication middleware should call this: everything downstream
// trusts it.
func ContextWithIdentity(ctx context.Context, id *Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// IdentityFromContext returns the verified identity stored by
// ContextWithIdentity, if any.
func IdentityFromContext(ctx context.Context) (*Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(*Identity)
	return id, ok && id != nil
}
