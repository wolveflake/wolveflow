// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	model_pb "github.com/wolveflake/wolveflow/proto/model"
)

const (
	// HeaderOrgID is the gRPC metadata / HTTP header key for the organization ID.
	HeaderOrgID = "wolveflow-x-org-id"
	// HeaderUserID is the gRPC metadata / HTTP header key for the user ID.
	HeaderUserID = "wolveflow-x-user-id"
	// HeaderOrgRole is the gRPC metadata / HTTP header key for the caller's role in the active organization.
	HeaderOrgRole = "wolveflow-x-org-role"
)

// WolveflowHeaderMatcher is the public HTTP IncomingHeaderMatcher for
// grpc-gateway. Identity metadata is reserved for the trusted gateway
// annotator and must never be copied from client-controlled HTTP headers.
func WolveflowHeaderMatcher(key string) (string, bool) {
	canonical := strings.ToLower(key)
	if strings.HasPrefix(canonical, "wolveflow-x-") {
		return "", false
	}
	// Fall back to default behavior (Content-Type, Authorization, etc.)
	switch canonical {
	case "content-type", "authorization", "user-agent", "x-forwarded-for", "x-forwarded-host":
		return canonical, true
	}
	return "", false
}

// UnverifiedIdentityHeaderMatcher permits caller-supplied identity metadata.
// It is intended only for isolated local and test harnesses that have no
// authentication layer. Production and internet-facing gateways must use
// WolveflowHeaderMatcher instead.
func UnverifiedIdentityHeaderMatcher(key string) (string, bool) {
	canonical := strings.ToLower(key)
	if strings.HasPrefix(canonical, "wolveflow-x-") {
		return canonical, true
	}
	return WolveflowHeaderMatcher(key)
}

// MustGetTenant extracts tenant information from the context.
// It first checks for a verified Identity (set by auth middleware), then falls back to
// gRPC metadata headers forwarded by the frontend gateway.
// Returns an error if the org_id is empty (enforces org membership).
func MustGetTenant(ctx context.Context) (*model_pb.TenantInfo, error) {
	// Try the verified identity first (set by HTTP or gRPC auth middleware)
	if id, ok := IdentityFromContext(ctx); ok {
		if id.OrgID == "" {
			return nil, fmt.Errorf("organization membership required: no active organization found in token")
		}
		return &model_pb.TenantInfo{
			OrgId:  id.OrgID,
			UserId: id.UserID,
		}, nil
	}

	// Fall back to gRPC metadata (forwarded by frontend gateway)
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		orgID := firstMetadataValue(md, HeaderOrgID)
		userID := firstMetadataValue(md, HeaderUserID)
		if orgID != "" {
			return &model_pb.TenantInfo{
				OrgId:  orgID,
				UserId: userID,
			}, nil
		}
	}

	return nil, fmt.Errorf("no tenant information found in context: authentication required")
}

func firstMetadataValue(md metadata.MD, key string) string {
	if vals := md.Get(key); len(vals) > 0 {
		return vals[0]
	}
	return ""
}

// ForwardTenantInterceptor returns a gRPC unary client interceptor that forwards
// tenant metadata from the incoming context to outgoing calls.
// Use this on gRPC client connections so that downstream services receive tenant info.
func ForwardTenantInterceptor() grpc.UnaryClientInterceptor {
	return func(
		ctx context.Context,
		method string,
		req, reply interface{},
		cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker,
		opts ...grpc.CallOption,
	) error {
		// Try the verified identity first
		if id, ok := IdentityFromContext(ctx); ok && id.OrgID != "" {
			ctx = metadata.AppendToOutgoingContext(ctx,
				HeaderOrgID, id.OrgID,
				HeaderUserID, id.UserID,
				HeaderOrgRole, NormalizeOrgRole(id.OrgRole),
			)
			return invoker(ctx, method, req, reply, cc, opts...)
		}

		// Fall back to forwarding incoming metadata
		if md, ok := metadata.FromIncomingContext(ctx); ok {
			orgID := firstMetadataValue(md, HeaderOrgID)
			userID := firstMetadataValue(md, HeaderUserID)
			if orgID != "" {
				ctx = metadata.AppendToOutgoingContext(ctx,
					HeaderOrgID, orgID,
					HeaderUserID, userID,
					HeaderOrgRole, NormalizeOrgRole(firstMetadataValue(md, HeaderOrgRole)),
				)
			}
		}

		return invoker(ctx, method, req, reply, cc, opts...)
	}
}
