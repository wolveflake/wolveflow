// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeDirectory struct {
	members []OrgMember
	gotOrg  string
	gotIDs  []string
}

func (f *fakeDirectory) ListOrgMembers(_ context.Context, orgID, _ string, _ int, userIDs []string) ([]OrgMember, error) {
	f.gotOrg, f.gotIDs = orgID, userIDs
	return f.members, nil
}

func (f *fakeDirectory) ListAllOrgMembers(_ context.Context, orgID string) ([]OrgMember, error) {
	f.gotOrg = orgID
	return f.members, nil
}

func TestMemberDirectoryUnconfigured(t *testing.T) {
	SetMemberDirectory(nil)

	assert.False(t, OrgMembershipsEnabled())
	members, err := ListOrgMembers(context.Background(), "org_1", "", 10, nil)
	require.NoError(t, err)
	assert.Empty(t, members)
	members, err = ListAllOrgMembers(context.Background(), "org_1")
	require.NoError(t, err)
	assert.Empty(t, members)
}

func TestMemberDirectoryRequiresOrgID(t *testing.T) {
	SetMemberDirectory(nil)

	_, err := ListOrgMembers(context.Background(), "", "", 10, nil)
	assert.Error(t, err)
	_, err = ListAllOrgMembers(context.Background(), "")
	assert.Error(t, err)
}

func TestMemberDirectoryDelegates(t *testing.T) {
	dir := &fakeDirectory{members: []OrgMember{{UserID: "user_1", Email: "a@example.com"}}}
	SetMemberDirectory(dir)
	t.Cleanup(func() { SetMemberDirectory(nil) })

	assert.True(t, OrgMembershipsEnabled())
	members, err := ListOrgMembers(context.Background(), "org_1", "a", 10, []string{"user_1"})
	require.NoError(t, err)
	assert.Equal(t, dir.members, members)
	assert.Equal(t, "org_1", dir.gotOrg)
	assert.Equal(t, []string{"user_1"}, dir.gotIDs)

	members, err = ListAllOrgMembers(context.Background(), "org_2")
	require.NoError(t, err)
	assert.Equal(t, dir.members, members)
	assert.Equal(t, "org_2", dir.gotOrg)
}
