// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package triggers

import (
	"context"

	"google.golang.org/protobuf/types/known/structpb"

	"github.com/wolveflake/wolveflow/go/common/secret"
	"github.com/wolveflake/wolveflow/go/triggers/webhook"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

type triggerSecretResolver struct {
	client   services_pb.SecretServiceClient
	fallback *secret.Resolver
}

func newTriggerSecretResolver(client services_pb.SecretServiceClient) webhook.SecretResolver {
	return &triggerSecretResolver{
		client:   client,
		fallback: secret.NewResolver(secret.ResolverOptions{}),
	}
}

func (r *triggerSecretResolver) ResolveSecret(ctx context.Context, sv *common_pb.SecretValue) (string, error) {
	if r.client != nil {
		resp, err := r.client.ResolveSecret(ctx, &services_pb.ResolveSecretRequest{Secret: sv})
		if err != nil {
			return "", err
		}
		return resp.GetValue(), nil
	}
	return r.fallback.ResolveSecret(ctx, sv)
}

func (r *triggerSecretResolver) ResolveSecretFromValue(ctx context.Context, v *structpb.Value) (string, error) {
	if r.client == nil {
		return r.fallback.ResolveSecretFromValue(ctx, v)
	}
	// Parse the struct value into a SecretValue, then resolve via the remote client.
	sv, err := secret.ParseSecretFromValue(v)
	if err != nil {
		return "", err
	}
	if sv == nil {
		return "", nil
	}
	return r.ResolveSecret(ctx, sv)
}
