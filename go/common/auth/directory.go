// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"errors"
	"sync"
)

// OrgMember is one person in an organization, reduced to what a team picker
// needs: the id to store, and enough to recognize them by.
type OrgMember struct {
	// Identity-provider subject. This is the value written to team_membership;
	// nothing else identifies a user to the permission system.
	UserID     string
	Email      string
	FirstName  string
	LastName   string
	ImageURL   string
	OrgRole    string
	Identifier string
}

// MemberDirectory lists the people in an organization. It is a directory read,
// never an authorization decision. Implementations live with their identity
// provider and register through SetMemberDirectory.
type MemberDirectory interface {
	// ListOrgMembers searches an organization's people by query, or resolves
	// the given userIDs when non-empty. limit bounds the result.
	ListOrgMembers(ctx context.Context, orgID, query string, limit int, userIDs []string) ([]OrgMember, error)
	// ListAllOrgMembers returns the organization's entire roster.
	ListAllOrgMembers(ctx context.Context, orgID string) ([]OrgMember, error)
}

var (
	directoryMu sync.RWMutex
	directory   MemberDirectory
)

// SetMemberDirectory registers the organization directory. Passing nil
// disables member listing.
func SetMemberDirectory(d MemberDirectory) {
	directoryMu.Lock()
	defer directoryMu.Unlock()
	directory = d
}

func memberDirectory() MemberDirectory {
	directoryMu.RLock()
	defer directoryMu.RUnlock()
	return directory
}

// OrgMembershipsEnabled reports whether an organization directory is
// configured. When it is not (local development, tests) member listing is
// unavailable and callers fall back to entering a user id directly.
func OrgMembershipsEnabled() bool {
	return memberDirectory() != nil
}

// ListOrgMembers searches an organization's people through the registered
// directory. With no directory it returns an empty result rather than an
// error: an unconfigured directory is a degraded picker, not a failure.
func ListOrgMembers(ctx context.Context, orgID, query string, limit int, userIDs []string) ([]OrgMember, error) {
	if orgID == "" {
		return nil, errors.New("org id is required")
	}
	d := memberDirectory()
	if d == nil {
		return nil, nil
	}
	return d.ListOrgMembers(ctx, orgID, query, limit, userIDs)
}

// ListAllOrgMembers pages through an organization's entire roster through the
// registered directory, or returns nothing when none is configured.
func ListAllOrgMembers(ctx context.Context, orgID string) ([]OrgMember, error) {
	if orgID == "" {
		return nil, errors.New("org id is required")
	}
	d := memberDirectory()
	if d == nil {
		return nil, nil
	}
	return d.ListAllOrgMembers(ctx, orgID)
}
