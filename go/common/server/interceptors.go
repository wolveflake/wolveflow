// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
)

// StandardLoggingInterceptor returns a grpc.UnaryServerInterceptor that logs each
// request with its method, duration, and final status (OK or error code).
func StandardLoggingInterceptor() grpc.UnaryServerInterceptor {
	log := logger.S()
	return func(
		ctx context.Context,
		req interface{},
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (interface{}, error) {
		start := time.Now()
		resp, err := handler(ctx, req)
		duration := time.Since(start)

		orgID, userID := tenantFromMetadata(ctx)
		traceID := ""
		if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() {
			traceID = sc.TraceID().String()
		}
		if err != nil {
			st, _ := status.FromError(err)
			log.Infow("rpc completed", "method", info.FullMethod, "duration", duration, "status", st.Code(), "error", st.Message(), "org_id", orgID, "user_id", userID, "trace_id", traceID)
		} else {
			log.Infow("rpc completed", "method", info.FullMethod, "duration", duration, "status", "OK", "org_id", orgID, "user_id", userID, "trace_id", traceID)
		}
		return resp, err
	}
}

// ErrorRecordingInterceptor returns a unary server interceptor that attaches
// handler errors to the current span so they show up in the tracing backend.
//
// otelgrpc's StatsHandler marks spans as errored when a non-OK gRPC code is
// returned, but it does not record the error message. Without this, Tempo
// counts the errors but shows no text in the span detail view. This
// interceptor fills that gap with RecordError (adds an "exception" event)
// plus rpc.grpc.status_code/message attributes.
func ErrorRecordingInterceptor() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req interface{},
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (interface{}, error) {
		resp, err := handler(ctx, req)
		if err == nil {
			return resp, nil
		}
		span := trace.SpanFromContext(ctx)
		if !span.IsRecording() {
			return resp, err
		}
		span.RecordError(err)
		st, _ := status.FromError(err)
		span.SetStatus(otelcodes.Error, st.Message())
		span.SetAttributes(
			attribute.String("rpc.grpc.status_message", st.Message()),
			attribute.Int("rpc.grpc.status_code", int(st.Code())),
		)
		return resp, err
	}
}

// tenantFromMetadata extracts org and user IDs from gRPC incoming metadata.
func tenantFromMetadata(ctx context.Context) (orgID, userID string) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", ""
	}
	if vals := md.Get(auth.HeaderOrgID); len(vals) > 0 {
		orgID = vals[0]
	}
	if vals := md.Get(auth.HeaderUserID); len(vals) > 0 {
		userID = vals[0]
	}
	return orgID, userID
}
