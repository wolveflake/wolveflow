// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"context"

	"google.golang.org/grpc"
)

// FixedIdentityUnaryInterceptor gives every incoming unary call the same
// verified identity, replacing whatever the caller sent. It is meant for a
// single-user runtime that listens on a trusted interface (for example the
// standalone binary on loopback), where there is no authentication provider
// and every caller is the local owner. Never install it on a server reachable
// by untrusted clients.
func FixedIdentityUnaryInterceptor(id Identity) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req interface{}, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		return handler(withFixedIdentity(ctx, id), req)
	}
}

// FixedIdentityStreamInterceptor is the streaming counterpart of
// FixedIdentityUnaryInterceptor.
func FixedIdentityStreamInterceptor(id Identity) grpc.StreamServerInterceptor {
	return func(srv interface{}, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		return handler(srv, &identityServerStream{ServerStream: ss, ctx: withFixedIdentity(ss.Context(), id)})
	}
}

func withFixedIdentity(ctx context.Context, id Identity) context.Context {
	return ContextWithIdentity(ctx, &id)
}

type identityServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *identityServerStream) Context() context.Context { return s.ctx }
