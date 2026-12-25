// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package logger

import (
	"context"

	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

// FromContext returns a sugared logger enriched with trace_id and span_id
// from the OpenTelemetry span context, if present. Use this in request
// handlers to correlate log lines with traces in Tempo.
//
// Usage:
//
//	log := logger.FromContext(ctx)
//	log.Infof("processing workflow %s", workflowID)
//	// Output: {"trace_id":"abc123", "span_id":"def456", "message":"processing workflow ..."}
func FromContext(ctx context.Context) *zap.SugaredLogger {
	log := S()
	sc := trace.SpanContextFromContext(ctx)
	if sc.HasTraceID() {
		log = log.With(
			"trace_id", sc.TraceID().String(),
			"span_id", sc.SpanID().String(),
		)
	}
	return log
}
