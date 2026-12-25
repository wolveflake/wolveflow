// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package ratelimit

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wolveflake/wolveflow/go/common/auth"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

func newTestConfig() *services_pb.RateLimitConfig {
	return &services_pb.RateLimitConfig{
		DefaultTier: "free",
		Tiers: map[string]*services_pb.TierRateLimits{
			"free": {
				Resources: map[string]*services_pb.ResourceRateLimit{
					"workflow_triggers": {MaxTokens: 10, RefillPerSecond: 1},
				},
				Quotas: map[string]*services_pb.ResourceQuota{
					"workflow_configs": {MaxCount: 5},
				},
			},
			"pro": {
				Resources: map[string]*services_pb.ResourceRateLimit{
					"workflow_triggers": {MaxTokens: 100, RefillPerSecond: 10},
				},
				Quotas: map[string]*services_pb.ResourceQuota{
					"workflow_configs": {MaxCount: 50},
				},
			},
		},
		OrgTiers: map[string]string{
			"org_pro": "pro",
		},
	}
}

func newTestService(t *testing.T) *RateLimitService {
	t.Helper()
	svc, err := NewRateLimitService(RateLimitServiceParams{
		Config: newTestConfig(),
	})
	require.NoError(t, err)
	return svc
}

func TestAllow_BasicAllow(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	resp, err := svc.Allow(ctx, &services_pb.AllowRequest{
		OrgId:    "org1",
		Resource: "workflow_triggers",
	})
	require.NoError(t, err)
	assert.True(t, resp.Allowed)
	assert.InDelta(t, 9, resp.Remaining, 0.5)
}

func TestAllow_ExhaustBucket(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	// Exhaust all 10 tokens
	for i := 0; i < 10; i++ {
		resp, err := svc.Allow(ctx, &services_pb.AllowRequest{
			OrgId:    "org1",
			Resource: "workflow_triggers",
		})
		require.NoError(t, err)
		assert.True(t, resp.Allowed)
	}

	// 11th request should be denied
	resp, err := svc.Allow(ctx, &services_pb.AllowRequest{
		OrgId:    "org1",
		Resource: "workflow_triggers",
	})
	require.NoError(t, err)
	assert.False(t, resp.Allowed)
	assert.Greater(t, resp.RetryAfterSeconds, float64(0))
}

func TestAllow_ProTierHasHigherLimits(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org_pro", "test-user")

	// Pro org should have 100 tokens
	resp, err := svc.Allow(ctx, &services_pb.AllowRequest{
		OrgId:    "org_pro",
		Resource: "workflow_triggers",
		Tokens:   50,
	})
	require.NoError(t, err)
	assert.True(t, resp.Allowed)
	assert.InDelta(t, 50, resp.Remaining, 0.5)
}

func TestAllow_UnknownResourceFailsOpen(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	resp, err := svc.Allow(ctx, &services_pb.AllowRequest{
		OrgId:    "org1",
		Resource: "unknown_resource",
	})
	require.NoError(t, err)
	assert.True(t, resp.Allowed)
}

func TestAllow_ValidationErrors(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	_, err := svc.Allow(ctx, &services_pb.AllowRequest{Resource: "workflow_triggers"})
	assert.NoError(t, err)

	_, err = svc.Allow(ctx, &services_pb.AllowRequest{OrgId: "org1"})
	assert.Error(t, err)
}

func TestGetUsage(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	// Consume some tokens first
	_, err := svc.Allow(ctx, &services_pb.AllowRequest{
		OrgId:    "org1",
		Resource: "workflow_triggers",
		Tokens:   3,
	})
	require.NoError(t, err)

	resp, err := svc.GetUsage(ctx, &services_pb.GetUsageRequest{OrgId: "org1"})
	require.NoError(t, err)

	assert.Contains(t, resp.Resources, "workflow_triggers")

	wfTriggers := resp.Resources["workflow_triggers"]
	assert.InDelta(t, 7, wfTriggers.Remaining, 1)
	assert.Equal(t, float64(10), wfTriggers.MaxTokens)
	assert.Equal(t, float64(1), wfTriggers.RefillPerSecond)

	// Quotas should be included
	assert.Contains(t, resp.Quotas, "workflow_configs")
	assert.Equal(t, int64(5), resp.Quotas["workflow_configs"].MaxCount)
}

func TestGetUsage_UnknownOrg(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("unknown_org", "test-user")

	resp, err := svc.GetUsage(ctx, &services_pb.GetUsageRequest{OrgId: "unknown_org"})
	require.NoError(t, err)
	// Unknown org uses free tier, should have resources
	assert.NotEmpty(t, resp.Resources)
}

func TestGetUsage_UsesAuthenticatedOrgInsteadOfRequestedOrg(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	resp, err := svc.GetUsage(ctx, &services_pb.GetUsageRequest{OrgId: "org_pro"})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "does not match authenticated organization")
}

func TestGetUsage_RequiresAdminRole(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContextWithRole("org1", "test-user", auth.RoleMember)

	resp, err := svc.GetUsage(ctx, &services_pb.GetUsageRequest{OrgId: "org1"})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "requires admin role")
}

func TestAllow_RejectsSpoofedOrgID(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	resp, err := svc.Allow(ctx, &services_pb.AllowRequest{
		OrgId:    "org_pro",
		Resource: "workflow_triggers",
	})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "does not match authenticated organization")
}

func TestAllow_RequiresTenantContext(t *testing.T) {
	svc := newTestService(t)

	resp, err := svc.Allow(context.Background(), &services_pb.AllowRequest{
		OrgId:    "org1",
		Resource: "workflow_triggers",
	})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "tenant context is required")
}

func TestCheckQuota_WithinLimit(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	resp, err := svc.CheckQuota(ctx, &services_pb.CheckQuotaRequest{
		OrgId:        "org1",
		Resource:     "workflow_configs",
		CurrentCount: 3,
	})
	require.NoError(t, err)
	assert.True(t, resp.Allowed)
	assert.Equal(t, int64(5), resp.MaxCount)
	assert.Equal(t, int64(3), resp.CurrentCount)
}

func TestCheckQuota_AtLimit(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	resp, err := svc.CheckQuota(ctx, &services_pb.CheckQuotaRequest{
		OrgId:        "org1",
		Resource:     "workflow_configs",
		CurrentCount: 5,
	})
	require.NoError(t, err)
	assert.False(t, resp.Allowed)
	assert.Equal(t, int64(5), resp.MaxCount)
}

func TestCheckQuota_ProTierHigherLimit(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org_pro", "test-user")

	resp, err := svc.CheckQuota(ctx, &services_pb.CheckQuotaRequest{
		OrgId:        "org_pro",
		Resource:     "workflow_configs",
		CurrentCount: 10,
	})
	require.NoError(t, err)
	assert.True(t, resp.Allowed)
	assert.Equal(t, int64(50), resp.MaxCount)
}

func TestCheckQuota_UnknownResourceFailsOpen(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	resp, err := svc.CheckQuota(ctx, &services_pb.CheckQuotaRequest{
		OrgId:        "org1",
		Resource:     "unknown_resource",
		CurrentCount: 999,
	})
	require.NoError(t, err)
	assert.True(t, resp.Allowed)
}

func TestCheckQuota_ValidationErrors(t *testing.T) {
	svc := newTestService(t)
	ctx := auth.TestContext("org1", "test-user")

	_, err := svc.CheckQuota(ctx, &services_pb.CheckQuotaRequest{Resource: "workflow_configs", CurrentCount: 1})
	assert.NoError(t, err)

	_, err = svc.CheckQuota(ctx, &services_pb.CheckQuotaRequest{OrgId: "org1", CurrentCount: 1})
	assert.Error(t, err)
}

func TestCheckQuota_RequiresTenantContext(t *testing.T) {
	svc := newTestService(t)

	resp, err := svc.CheckQuota(context.Background(), &services_pb.CheckQuotaRequest{
		OrgId:        "org1",
		Resource:     "workflow_configs",
		CurrentCount: 1,
	})
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "tenant context is required")
}

func TestLoadConfig_EmptyReturnsEmptyConfig(t *testing.T) {
	cfg, err := loadConfig("", "")
	require.NoError(t, err)
	assert.NotNil(t, cfg)
}

func TestLoadConfig_JSON(t *testing.T) {
	json := `{"defaultTier":"free","tiers":{"free":{"resources":{"test":{"maxTokens":10,"refillPerSecond":1}}}}}`
	cfg, err := loadConfig("", json)
	require.NoError(t, err)
	assert.Equal(t, "free", cfg.DefaultTier)
	assert.Contains(t, cfg.Tiers, "free")
}

func TestNilConfig_FailsOpen(t *testing.T) {
	svc, err := NewRateLimitService(RateLimitServiceParams{})
	require.NoError(t, err)

	ctx := auth.TestContext("org1", "test-user")
	resp, err := svc.Allow(ctx, &services_pb.AllowRequest{
		OrgId:    "org1",
		Resource: "workflow_triggers",
	})
	require.NoError(t, err)
	assert.True(t, resp.Allowed)
}
