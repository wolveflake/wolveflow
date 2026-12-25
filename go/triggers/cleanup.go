// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/wolveflake/wolveflow/go/common/auth"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// CleanupStats summarizes the results of an orphan cleanup run.
//
// "Orphan" here means a trigger that points at a workflow_cfg_id whose
// configuration no longer exists. Triggers with empty workflow_cfg_id are
// intentionally unassigned (the user is composing them in the library) and
// are NOT cleaned up.
type CleanupStats struct {
	Scanned           int
	DeletedMissingCfg int
	Kept              int
	OrgErrors         int
}

// CleanupLogger is the minimal logging surface used by CleanupOrphanedTriggers.
// It matches the *zap.SugaredLogger shape so callers can pass logger.S() directly.
type CleanupLogger interface {
	Infow(msg string, kv ...interface{})
	Warnw(msg string, kv ...interface{})
	Errorw(msg string, kv ...interface{})
}

// CleanupConfigClient is the subset of services_pb.ConfigurationServiceClient
// that CleanupOrphanedTriggers needs. The full generated client implements it.
type CleanupConfigClient interface {
	ListTriggerConfigurations(ctx context.Context, in *services_pb.ListTriggerConfigurationsRequest, opts ...grpc.CallOption) (*services_pb.ListTriggerConfigurationsResponse, error)
	GetWorkflowConfiguration(ctx context.Context, in *services_pb.GetWorkflowConfigurationRequest, opts ...grpc.CallOption) (*services_pb.GetWorkflowConfigurationResponse, error)
	DeleteTriggerConfiguration(ctx context.Context, in *services_pb.DeleteTriggerConfigurationRequest, opts ...grpc.CallOption) (*services_pb.DeleteTriggerConfigurationResponse, error)
}

// CleanupOrphanedTriggers deletes triggers whose workflow_cfg_id is empty or
// whose referenced workflow configuration no longer exists.
//
// The persistence ConfigurationService is tenant-scoped (every RPC uses
// auth.MustGetTenant and filters by the caller's org), so this function cannot
// enumerate triggers across the entire cluster. The caller must supply every
// active org id in orgIDs. For each org, the function injects a synthetic
// tenant context (with admin role) and runs the scan against that org.
func CleanupOrphanedTriggers(
	ctx context.Context,
	client CleanupConfigClient,
	orgIDs []string,
	logger CleanupLogger,
) (CleanupStats, error) {
	var stats CleanupStats
	if len(orgIDs) == 0 {
		return stats, fmt.Errorf("at least one org id is required")
	}

	for _, orgID := range orgIDs {
		orgID = strings.TrimSpace(orgID)
		if orgID == "" {
			continue
		}
		orgStats, err := cleanupOrgOrphans(ctx, client, orgID, logger)
		stats.Scanned += orgStats.Scanned
		stats.DeletedMissingCfg += orgStats.DeletedMissingCfg
		stats.Kept += orgStats.Kept
		if err != nil {
			stats.OrgErrors++
			logger.Errorw("org cleanup failed", "org_id", orgID, "err", err)
		}
	}
	return stats, nil
}

func cleanupOrgOrphans(
	ctx context.Context,
	client CleanupConfigClient,
	orgID string,
	logger CleanupLogger,
) (CleanupStats, error) {
	ctx = withTenantMetadata(ctx, orgID, "cleanup-orphans-cli", auth.RoleAdmin)

	listResp, err := client.ListTriggerConfigurations(ctx, &services_pb.ListTriggerConfigurationsRequest{})
	if err != nil {
		return CleanupStats{}, fmt.Errorf("list triggers: %w", err)
	}

	var stats CleanupStats
	for _, trig := range listResp.GetTriggers() {
		stats.Scanned++
		triggerID := trig.GetTriggerId()
		workflowCfgID := trig.GetWorkflowCfgId()

		// Unassigned triggers (empty workflow_cfg_id) are intentional — the
		// user may be composing them in the library before attaching them to
		// a workflow. Leave them alone.
		if workflowCfgID == "" {
			stats.Kept++
			continue
		}

		_, err := client.GetWorkflowConfiguration(ctx, &services_pb.GetWorkflowConfigurationRequest{
			WorkflowCfgId: workflowCfgID,
		})
		if err == nil {
			stats.Kept++
			continue
		}
		if !isWorkflowConfigNotFound(err) {
			// Transient or unexpected error — be conservative and keep the trigger.
			logger.Warnw("skip trigger: workflow lookup failed",
				"trigger_id", triggerID,
				"org_id", orgID,
				"workflow_cfg_id", workflowCfgID,
				"err", err)
			stats.Kept++
			continue
		}
		reason := fmt.Sprintf("workflow %s not found", workflowCfgID)
		stats.DeletedMissingCfg++

		if _, err := client.DeleteTriggerConfiguration(ctx, &services_pb.DeleteTriggerConfigurationRequest{
			TriggerId: triggerID,
		}); err != nil {
			logger.Errorw("delete trigger failed",
				"trigger_id", triggerID, "org_id", orgID, "err", err)
			continue
		}

		logger.Infow("deleted orphan trigger",
			"trigger_id", triggerID,
			"org_id", orgID,
			"trigger_type", trig.GetType().String(),
			"reason", reason)
	}
	return stats, nil
}

func withTenantMetadata(ctx context.Context, orgID, userID, role string) context.Context {
	md := metadata.Pairs(
		auth.HeaderOrgID, orgID,
		auth.HeaderUserID, userID,
		auth.HeaderOrgRole, auth.NormalizeOrgRole(role),
	)
	return metadata.NewIncomingContext(ctx, md)
}

func isWorkflowConfigNotFound(err error) bool {
	if err == nil {
		return false
	}
	// The durable store returns a plain error of the form
	// "workflow configuration not found for id: %s" when the row is missing.
	return strings.Contains(err.Error(), "workflow configuration not found")
}
