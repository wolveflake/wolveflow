// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package secret_manager

import (
	"context"
	"sort"
	"strings"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/wolveflake/wolveflow/go/common/auth"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// LocalSecretService implements SecretService in process memory for the
// single-process local runtime, where there is no Kubernetes API to store
// secrets in. It returns the same reference shape as the Kubernetes-backed
// service (a K8sSecretRef with name and key), so processors, triggers and
// the UI work unchanged; the namespace is left empty.
//
// Values live only as long as the process, like the rest of the local
// runtime's state. Each organization sees only its own secrets.
type LocalSecretService struct {
	services_pb.UnimplementedSecretServiceServer

	mu sync.RWMutex
	// org -> secret name -> key -> value
	data map[string]map[string]map[string]string
}

// NewLocalSecretService returns an empty in-memory secret service.
func NewLocalSecretService() *LocalSecretService {
	return &LocalSecretService{data: map[string]map[string]map[string]string{}}
}

func (s *LocalSecretService) UpsertSecret(ctx context.Context, req *services_pb.UpsertSecretRequest) (*services_pb.UpsertSecretResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}
	org, err := requireOrg(ctx)
	if err != nil {
		return nil, err
	}
	name, key, err := validNameKey(req.GetName(), req.GetKey())
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data[org] == nil {
		s.data[org] = map[string]map[string]string{}
	}
	if s.data[org][name] == nil {
		s.data[org][name] = map[string]string{}
	}
	s.data[org][name][key] = req.GetValue()

	return &services_pb.UpsertSecretResponse{Ref: &common_pb.K8SSecretRef{Name: name, Key: key}}, nil
}

func (s *LocalSecretService) ResolveSecret(ctx context.Context, req *services_pb.ResolveSecretRequest) (*services_pb.ResolveSecretResponse, error) {
	sv := req.GetSecret()
	switch src := sv.GetSource().(type) {
	case *common_pb.SecretValue_Text:
		return &services_pb.ResolveSecretResponse{Value: src.Text}, nil
	case *common_pb.SecretValue_K8SSecretRef:
		org, err := requireOrg(ctx)
		if err != nil {
			return nil, err
		}
		name, key, err := validNameKey(src.K8SSecretRef.GetName(), src.K8SSecretRef.GetKey())
		if err != nil {
			return nil, err
		}
		s.mu.RLock()
		value, ok := s.data[org][name][key]
		s.mu.RUnlock()
		if !ok {
			return nil, status.Errorf(codes.NotFound, "secret %q has no key %q; create it with the secrets API before running", name, key)
		}
		return &services_pb.ResolveSecretResponse{Value: value}, nil
	default:
		return nil, status.Error(codes.InvalidArgument, "secret value is required")
	}
}

func (s *LocalSecretService) ListSecrets(ctx context.Context, _ *services_pb.ListSecretsRequest) (*services_pb.ListSecretsResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}
	org, err := requireOrg(ctx)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, len(s.data[org]))
	for name := range s.data[org] {
		names = append(names, name)
	}
	sort.Strings(names)

	secrets := make([]*services_pb.SecretInfo, 0, len(names))
	for _, name := range names {
		keys := make([]string, 0, len(s.data[org][name]))
		for k := range s.data[org][name] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		secrets = append(secrets, &services_pb.SecretInfo{Name: name, Keys: keys})
	}
	return &services_pb.ListSecretsResponse{Secrets: secrets}, nil
}

func (s *LocalSecretService) DeleteSecret(ctx context.Context, req *services_pb.DeleteSecretRequest) (*services_pb.DeleteSecretResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}
	org, err := requireOrg(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data[org], name)
	return &services_pb.DeleteSecretResponse{}, nil
}

// DeleteSecretKey removes one key; a secret left with no keys is removed,
// matching the Kubernetes-backed service.
func (s *LocalSecretService) DeleteSecretKey(ctx context.Context, req *services_pb.DeleteSecretKeyRequest) (*services_pb.DeleteSecretKeyResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}
	org, err := requireOrg(ctx)
	if err != nil {
		return nil, err
	}
	name, key, err := validNameKey(req.GetName(), req.GetKey())
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	keys, ok := s.data[org][name]
	if !ok {
		return nil, status.Error(codes.NotFound, "secret not found")
	}
	delete(keys, key)
	if len(keys) == 0 {
		delete(s.data[org], name)
	}
	return &services_pb.DeleteSecretKeyResponse{}, nil
}

func requireOrg(ctx context.Context) (string, error) {
	org, _ := tenantFromContext(ctx)
	if org == "" {
		return "", status.Error(codes.PermissionDenied, "org identity is required")
	}
	return org, nil
}

func validNameKey(name, key string) (string, string, error) {
	name, key = strings.TrimSpace(name), strings.TrimSpace(key)
	if name == "" {
		return "", "", status.Error(codes.InvalidArgument, "name is required")
	}
	if key == "" {
		return "", "", status.Error(codes.InvalidArgument, "key is required")
	}
	return name, key, nil
}
