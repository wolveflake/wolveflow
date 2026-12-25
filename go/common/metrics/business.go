// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Business-level counters scraped by Prometheus and visible in Grafana.
// Increment at the call site (frontend trigger handler, state-engine
// terminal transition, event-processor lambda call).

var (
	WorkflowRunsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: "wolveflow",
		Name:      "workflow_runs_total",
		Help:      "Total workflow runs by terminal status.",
	}, []string{"status"}) // triggered | completed | failed

	LambdaCallsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: "wolveflow",
		Name:      "lambda_calls_total",
		Help:      "Total lambda invocations by outcome.",
	}, []string{"status"}) // success | error

	ActiveOrgs = promauto.NewGauge(prometheus.GaugeOpts{
		Namespace: "wolveflow",
		Name:      "active_orgs",
		Help:      "Approximate number of distinct orgs that triggered a workflow since last restart.",
	})

	// ProcessorAccessDenialsTotal counts steps refused because the calling
	// service's team held no grant.
	//
	// A denial kills a step with no other trace, so without this a revocation
	// that breaks a service is invisible until someone reports it. It is also
	// how a team discovers which grants they are missing.
	//
	// Labelled by processor, domain, and the two teams — deliberately not by
	// org or workflow. Those are unbounded and would explode cardinality;
	// processors and teams are bounded per deployment.
	ProcessorAccessDenialsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: "wolveflow",
		Name:      "processor_access_denials_total",
		Help:      "Steps denied because the calling team lacked a grant on the processor.",
	}, []string{"processor_id", "domain", "caller_team", "owner_team"})

	// ProcessorGrantChangesTotal counts grants given and taken away.
	ProcessorGrantChangesTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: "wolveflow",
		Name:      "processor_grant_changes_total",
		Help:      "Processor grants created or revoked.",
	}, []string{"action"}) // granted | revoked
)

// activeOrgSet tracks unique org IDs in-process (reset on restart).
// Good enough for a gauge; not meant to survive restarts.
var activeOrgSet = make(map[string]struct{})

// RecordWorkflowTriggered increments the triggered counter and tracks
// the org for the active-orgs gauge.
func RecordWorkflowTriggered(orgID string) {
	WorkflowRunsTotal.WithLabelValues("triggered").Inc()
	if _, seen := activeOrgSet[orgID]; !seen {
		activeOrgSet[orgID] = struct{}{}
		ActiveOrgs.Set(float64(len(activeOrgSet)))
	}
}

func RecordWorkflowCompleted() {
	WorkflowRunsTotal.WithLabelValues("completed").Inc()
}

func RecordWorkflowFailed() {
	WorkflowRunsTotal.WithLabelValues("failed").Inc()
}

func RecordLambdaSuccess() {
	LambdaCallsTotal.WithLabelValues("success").Inc()
}

func RecordLambdaError() {
	LambdaCallsTotal.WithLabelValues("error").Inc()
}

// RecordProcessorAccessDenied records a step refused for lack of a grant.
func RecordProcessorAccessDenied(processorID, domain, callerTeam, ownerTeam string) {
	ProcessorAccessDenialsTotal.WithLabelValues(processorID, domain, callerTeam, ownerTeam).Inc()
}

// RecordProcessorGranted records access being given to a team.
func RecordProcessorGranted() {
	ProcessorGrantChangesTotal.WithLabelValues("granted").Inc()
}

// RecordProcessorRevoked records access being taken away from a team.
func RecordProcessorRevoked() {
	ProcessorGrantChangesTotal.WithLabelValues("revoked").Inc()
}
