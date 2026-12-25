// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package configs

import (
	"context"
	"fmt"
	"log"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"github.com/wolveflake/wolveflow/go/common/metrics"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// NewWorkflowResolved builds a Workflow from a proto, resolving any step that
// references a processor by id and enforcing cross-team permissions on it.
//
// The workflow proto is left untouched. Earlier this package inlined resolved
// processors back into the proto, and callers such as the frontend then
// persisted that mutated proto — which put the owning team's materialized
// secrets into the calling team's stored configuration, and froze the processor
// definition at the moment the service was saved. Resolving into the in-memory
// Workflow instead keeps the stored configuration a reference: no secrets, and
// every execution picks up the processor's current definition.
//
// This is the single enforcement point for cross-team permissions. Every
// execution path funnels through here — frontend, processor_router,
// state_engine, the delayed and memory event processors, and
// the durable store — and the workflow is rebuilt per step during execution,
// so a revoked grant is caught on the next step rather than only at authoring
// time.
func NewWorkflowResolved(ctx context.Context, wfProto *model_pb.Workflow, configStore services_pb.ConfigurationServiceClient) (*Workflow, error) {
	if configStore == nil {
		// Without a configuration store there is nothing to resolve against.
		// Inline workflows still build; referencing steps report a clear error.
		return NewWorkflow(wfProto)
	}

	return NewWorkflowWithResolver(wfProto, func(processorID string) (*model_pb.Processor, error) {
		procResp, err := configStore.GetProcessor(ctx, &services_pb.GetProcessorRequest{
			ProcessorId: processorID,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to resolve processor_id %q: %w", processorID, err)
		}

		proc := procResp.GetProcessor()
		if proc == nil {
			return nil, fmt.Errorf("processor %q not found", processorID)
		}

		if err := CheckProcessorAccess(ctx, wfProto, proc, configStore); err != nil {
			return nil, err
		}
		return proc, nil
	})
}

// ReferencedProcessorIds returns the distinct processor ids a workflow calls by
// reference, in step order.
//
// Steps carrying an inline processor are skipped: they are not shared
// capabilities, so they neither need a grant nor belong in the dependency
// index.
func ReferencedProcessorIds(wf *model_pb.Workflow) []string {
	seen := make(map[string]struct{})
	ids := make([]string, 0, len(wf.GetSteps()))
	for _, step := range wf.GetSteps() {
		ref, ok := step.GetProcessorRef().(*model_pb.Step_ProcessorId)
		if !ok || ref.ProcessorId == "" {
			continue
		}
		if _, dup := seen[ref.ProcessorId]; dup {
			continue
		}
		seen[ref.ProcessorId] = struct{}{}
		ids = append(ids, ref.ProcessorId)
	}
	return ids
}

// CheckWorkflowAccess reports every processor the workflow references that its
// team may not call.
//
// This is the deploy-time counterpart to CheckProcessorAccess. Enforcement at
// execution time is per step, which means a service can ship, run for an hour,
// and die on step 7 for a grant that was missing before it ever started. This
// answers the same question at save time and names every gap at once, rather
// than making the author discover them one failed run apart.
//
// It reports missing access, not infrastructure failure: a read error is
// returned as an error so a save is never rejected on the strength of a
// question that could not be asked.
func CheckWorkflowAccess(ctx context.Context, wf *model_pb.Workflow, configStore services_pb.ConfigurationServiceClient) ([]string, error) {
	if configStore == nil {
		return nil, nil
	}

	var denied []string
	for _, processorID := range ReferencedProcessorIds(wf) {
		procResp, err := configStore.GetProcessor(ctx, &services_pb.GetProcessorRequest{
			ProcessorId: processorID,
		})
		if err != nil {
			// A processor that cannot be read is a separate problem, reported
			// where the workflow is built. Admission stays silent about it
			// rather than reporting it as a permission failure.
			continue
		}
		proc := procResp.GetProcessor()
		if proc == nil {
			continue
		}

		// recordDenials is false: admission asks the same question at save
		// time, and counting those answers would make a service that was fixed
		// before it ever ran look like it is failing in production.
		err = checkProcessorAccess(ctx, wf, proc, configStore, false)
		if err == nil {
			continue
		}
		if status.Code(err) != codes.PermissionDenied {
			return nil, err
		}
		denied = append(denied, processorID)
	}
	return denied, nil
}

// CheckProcessorAccess reports whether a service may invoke a processor.
//
// A service may call any processor in a domain its team owns. Anything else
// requires a processor_grant naming the calling service's team; absence of a
// grant is denial.
//
// Neither read is cached, so a revocation — of a grant, or of the team's
// ownership of the domain — takes effect on the calling workflow's next step.
// That is deliberate: a cached allow would keep authorizing calls on every
// replica that had already loaded it. The cost is one keyed single-partition
// read for the domain, plus a second for grants only when the team does not own
// the domain. Both are small next to the state writes a durable step already
// performs.
//
// This function is the single seam for that policy. Adding a TTL cache, or
// changing denial from terminal failure to something else, happens here and
// nowhere else.
func CheckProcessorAccess(ctx context.Context, wf *model_pb.Workflow, proc *model_pb.Processor, configStore services_pb.ConfigurationServiceClient) error {
	return checkProcessorAccess(ctx, wf, proc, configStore, true)
}

// checkProcessorAccess is CheckProcessorAccess with control over whether a
// denial is counted. Only real execution counts; deploy-time admission asks the
// same question without recording an answer.
func checkProcessorAccess(ctx context.Context, wf *model_pb.Workflow, proc *model_pb.Processor, configStore services_pb.ConfigurationServiceClient, recordDenial bool) error {
	if configStore == nil || proc == nil {
		return nil
	}

	caller := WorkflowTeam(wf)
	domainID := ProcessorDomain(proc)

	// Fast path: the default domain is owned by the default team, so services
	// and processors that predate teams never need a lookup.
	if domainID == DefaultDomain && caller == DefaultTeam {
		return nil
	}

	domainResp, err := configStore.GetDomain(ctx, &services_pb.GetDomainRequest{DomainId: domainID})
	if err != nil {
		return fmt.Errorf("failed to read domain %q for processor %q: %w", domainID, proc.GetId(), err)
	}
	owner := DomainOwner(domainResp.GetDomain())

	// The owning team reaches every processor in its domain without a grant.
	if owner == caller {
		return nil
	}

	resp, err := configStore.ListProcessorGrants(ctx, &services_pb.ListProcessorGrantsRequest{
		ProcessorId: proc.GetId(),
	})
	if err != nil {
		// A failed grant read is not a denial. It is returned as-is so the
		// caller can distinguish infrastructure failure from a real permission
		// decision; both fail the step, but only one is worth retrying.
		return fmt.Errorf("failed to read grants for processor %q: %w", proc.GetId(), err)
	}

	for _, grant := range resp.GetGrants() {
		if NormalizeTeam(grant.GetCallerTeam()) == caller {
			return nil
		}
	}

	// Counted here rather than at the call sites because this is the only place
	// a denial is decided. A denied step dies with no other trace, so without
	// this a revocation that breaks a service stays invisible until someone
	// reports it.
	metrics.RecordProcessorAccessDenied(proc.GetId(), domainID, caller, owner)
	if recordDenial {
		recordDenialCount(ctx, proc.GetId(), caller, configStore)
	}

	return status.Errorf(codes.PermissionDenied,
		"team %q is not granted access to processor %q in domain %q, owned by team %q. %s",
		caller, proc.GetId(), domainID, owner, grantContact(ctx, owner, configStore))
}

// recordDenialCount persists the denial so the console can show which teams are
// being blocked, and how often.
//
// Synchronous but cheap — one counter increment on a step that is already
// failing. Deliberately not a goroutine: the pathological case here is a broken
// service retrying in a tight loop, and spawning a goroutine per denial would
// turn that into a pile-up on top of the outage it is reporting.
//
// Failures are swallowed. Losing a statistic must never change a permission
// decision or replace it with an infrastructure error.
func recordDenialCount(ctx context.Context, processorID, callerTeam string, configStore services_pb.ConfigurationServiceClient) {
	_, err := configStore.RecordProcessorDenial(ctx, &services_pb.RecordProcessorDenialRequest{
		ProcessorId: processorID,
		CallerTeam:  callerTeam,
	})
	if err != nil {
		log.Printf("WARN: denial not counted for processor %s (team %s): %v", processorID, callerTeam, err)
	}
}

// grantContact renders who to ask for access.
//
// Two team names tell an author they are stuck without telling them what to do
// about it. Any member of the owning team can grant, so naming them turns a
// dead end into a next step.
//
// Best-effort by design: this runs only on the denial path, and a failure to
// list members must never change a permission decision or replace it with an
// infrastructure error. When the roster cannot be read, the caller still gets a
// correct — if less helpful — denial.
func grantContact(ctx context.Context, ownerTeam string, configStore services_pb.ConfigurationServiceClient) string {
	fallback := fmt.Sprintf("Ask a member of team %q to grant access.", ownerTeam)

	resp, err := configStore.ListTeamMembers(ctx, &services_pb.ListTeamMembersRequest{
		TeamId: ownerTeam,
	})
	if err != nil {
		return fallback
	}

	members := resp.GetMembers()
	if len(members) == 0 {
		return fallback
	}

	// Bounded so a large team cannot turn an error message into a wall of ids.
	const maxNamed = 5
	names := make([]string, 0, maxNamed)
	for _, member := range members {
		if len(names) == maxNamed {
			break
		}
		names = append(names, member.GetUserId())
	}

	suffix := ""
	if len(members) > len(names) {
		suffix = fmt.Sprintf(" and %d more", len(members)-len(names))
	}
	return fmt.Sprintf("Any member of team %q can grant access: %s%s.",
		ownerTeam, strings.Join(names, ", "), suffix)
}
