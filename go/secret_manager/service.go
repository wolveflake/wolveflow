// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package secret_manager

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/secret"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

const orgLabel = "wolveflow.io/org-id"

// SecretManagerService centralizes secret persistence and resolution.
type SecretManagerService struct {
	services_pb.UnimplementedSecretServiceServer

	resolver *secret.Resolver
	log      *zap.SugaredLogger
}

// NewSecretManagerService creates a SecretManagerService with in-cluster defaults.
func NewSecretManagerService(opts secret.ResolverOptions) *SecretManagerService {
	return &SecretManagerService{
		resolver: secret.NewResolver(opts),
		log:      logger.S(),
	}
}

// ResolveSecret resolves a secret descriptor to plaintext.
//
// Text secrets carry their own value and require no Kubernetes access, so they are
// resolved directly. Kubernetes secret references, however, name a cluster object and
// must be authorized against the caller's org — otherwise any authenticated caller could
// read any other tenant's (or any infrastructure) secret. We therefore verify org
// ownership before resolving a k8s_secret_ref, mirroring UpsertSecret/DeleteSecret.
func (s *SecretManagerService) ResolveSecret(ctx context.Context, req *services_pb.ResolveSecretRequest) (*services_pb.ResolveSecretResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request is required")
	}

	if ref := req.GetSecret().GetK8SSecretRef(); ref != nil {
		if strings.TrimSpace(ref.GetName()) == "" || strings.TrimSpace(ref.GetKey()) == "" {
			return nil, status.Error(codes.InvalidArgument, "k8s secret reference requires non-empty name and key")
		}
		org, _ := tenantFromContext(ctx)
		if org == "" {
			return nil, status.Error(codes.PermissionDenied, "org identity is required")
		}
		if err := s.authorizeK8sSecretRef(ctx, org, ref); err != nil {
			return nil, err
		}
	}

	value, err := s.resolver.ResolveSecret(ctx, req.GetSecret())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "resolve secret: %v", err)
	}

	org, user := tenantFromContext(ctx)
	s.log.Infow("ResolveSecret",
		"org_id", org,
		"user_id", user,
		"source_type", secretSourceType(req.GetSecret()),
	)

	return &services_pb.ResolveSecretResponse{Value: value}, nil
}

// authorizeK8sSecretRef confirms that the referenced Kubernetes secret is owned by org.
// It pins the namespace to the deployment namespace, rejects path-traversal characters,
// and verifies the org-ownership label written by UpsertSecret.
func (s *SecretManagerService) authorizeK8sSecretRef(ctx context.Context, org string, ref *common_pb.K8SSecretRef) error {
	name := strings.TrimSpace(ref.GetName())
	key := strings.TrimSpace(ref.GetKey())
	namespace := strings.TrimSpace(ref.GetNamespace())

	if strings.ContainsAny(name+key+namespace, "/\\") ||
		strings.Contains(name, "..") || strings.Contains(key, "..") || strings.Contains(namespace, "..") {
		return status.Error(codes.InvalidArgument, "k8s secret reference contains illegal characters")
	}

	deploymentNS := s.resolver.K8sNamespace()
	if namespace != "" && deploymentNS != "" && namespace != deploymentNS {
		return status.Error(codes.PermissionDenied, "custom namespace overrides are not allowed")
	}
	if namespace == "" {
		namespace = deploymentNS
	}
	if namespace == "" {
		return status.Error(codes.FailedPrecondition, "namespace is not configured")
	}
	if s.resolver.K8sAPIBaseURL() == "" || s.resolver.K8sBearerToken() == "" || s.resolver.HTTPClient() == nil {
		return status.Error(codes.FailedPrecondition, "kubernetes API client is not configured")
	}

	existing, statusCode, err := s.getSecret(ctx, namespace, name)
	if err != nil {
		return status.Errorf(codes.Unavailable, "read secret: %v", err)
	}
	if statusCode == http.StatusNotFound {
		return status.Error(codes.NotFound, "secret not found")
	}
	if existing.Metadata.Labels[orgLabel] != org {
		return status.Error(codes.PermissionDenied, "secret belongs to another organization")
	}
	return nil
}

// UpsertSecret creates or updates a Kubernetes Secret key and returns a reference.
func (s *SecretManagerService) UpsertSecret(ctx context.Context, req *services_pb.UpsertSecretRequest) (*services_pb.UpsertSecretResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "request is required")
	}
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.GetName())
	key := strings.TrimSpace(req.GetKey())
	namespace := strings.TrimSpace(req.GetNamespace())
	value := req.GetValue()

	if name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	if key == "" {
		return nil, status.Error(codes.InvalidArgument, "key is required")
	}
	defaultNamespace := s.resolver.K8sNamespace()
	if namespace == "" {
		namespace = defaultNamespace
	}
	if namespace == "" {
		return nil, status.Error(codes.InvalidArgument, "namespace is required")
	}
	if defaultNamespace != "" && namespace != defaultNamespace {
		return nil, status.Error(codes.PermissionDenied, "custom namespace overrides are not allowed")
	}
	if s.resolver.K8sAPIBaseURL() == "" || s.resolver.K8sBearerToken() == "" || s.resolver.HTTPClient() == nil {
		return nil, status.Error(codes.FailedPrecondition, "kubernetes API client is not configured")
	}

	encoded := base64.StdEncoding.EncodeToString([]byte(value))

	org, user := tenantFromContext(ctx)
	if org == "" {
		return nil, status.Error(codes.PermissionDenied, "org identity is required")
	}
	name = secret.BuildManagedSecretName(org, name)

	current, statusCode, err := s.getSecret(ctx, namespace, name)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "read secret: %v", err)
	}

	switch statusCode {
	case http.StatusNotFound:
		if err := s.createSecret(ctx, namespace, name, key, encoded, org); err != nil {
			return nil, status.Errorf(codes.Internal, "create secret: %v", err)
		}
	case http.StatusOK:
		if current.Metadata.Labels[orgLabel] != org {
			return nil, status.Error(codes.PermissionDenied, "secret belongs to another organization")
		}
		if err := s.updateSecret(ctx, current, namespace, name, key, encoded); err != nil {
			return nil, status.Errorf(codes.Internal, "update secret: %v", err)
		}
	default:
		return nil, status.Errorf(codes.Internal, "unexpected k8s status %d while reading secret", statusCode)
	}
	s.log.Infow("UpsertSecret",
		"org_id", org,
		"user_id", user,
		"action", upsertAction(statusCode),
		"secret_name", name,
		"secret_key", key,
		"namespace", namespace,
	)

	return &services_pb.UpsertSecretResponse{
		Ref: &common_pb.K8SSecretRef{
			Name:      name,
			Key:       key,
			Namespace: namespace,
		},
	}, nil
}

// ListSecrets returns metadata for all managed secrets belonging to the caller's org.
func (s *SecretManagerService) ListSecrets(ctx context.Context, _ *services_pb.ListSecretsRequest) (*services_pb.ListSecretsResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	org, _ := tenantFromContext(ctx)
	if org == "" {
		return nil, status.Error(codes.PermissionDenied, "org identity is required")
	}

	namespace := s.resolver.K8sNamespace()
	if namespace == "" {
		return nil, status.Error(codes.FailedPrecondition, "namespace is not configured")
	}
	if s.resolver.K8sAPIBaseURL() == "" || s.resolver.K8sBearerToken() == "" || s.resolver.HTTPClient() == nil {
		return nil, status.Error(codes.FailedPrecondition, "kubernetes API client is not configured")
	}

	selector := fmt.Sprintf("app.kubernetes.io/managed-by=wolveflow-secret-manager,%s=%s", orgLabel, org)
	listURL := fmt.Sprintf("%s?labelSelector=%s",
		s.namespaceSecretsURL(namespace),
		url.QueryEscape(selector),
	)
	httpReq, err := s.newRequest(ctx, http.MethodGet, listURL, nil)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "build list request: %v", err)
	}
	resp, body, err := s.do(httpReq)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "list secrets: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, status.Errorf(codes.Internal, "k8s list status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var list k8sSecretList
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, status.Errorf(codes.Internal, "decode secret list: %v", err)
	}

	secrets := make([]*services_pb.SecretInfo, 0, len(list.Items))
	for _, item := range list.Items {
		keys := make([]string, 0, len(item.Data))
		for k := range item.Data {
			keys = append(keys, k)
		}
		secrets = append(secrets, &services_pb.SecretInfo{
			Name:   item.Metadata.Name,
			Keys:   keys,
			Labels: item.Metadata.Labels,
		})
	}

	org, user := tenantFromContext(ctx)
	s.log.Infow("ListSecrets",
		"org_id", org,
		"user_id", user,
		"count", len(secrets),
	)

	return &services_pb.ListSecretsResponse{Secrets: secrets}, nil
}

// DeleteSecret removes a managed secret.
func (s *SecretManagerService) DeleteSecret(ctx context.Context, req *services_pb.DeleteSecretRequest) (*services_pb.DeleteSecretResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.GetName())
	if name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}

	org, _ := tenantFromContext(ctx)
	if org == "" {
		return nil, status.Error(codes.PermissionDenied, "org identity is required")
	}
	name = secret.BuildManagedSecretName(org, name)

	namespace := s.resolver.K8sNamespace()
	if namespace == "" {
		return nil, status.Error(codes.FailedPrecondition, "namespace is not configured")
	}
	if s.resolver.K8sAPIBaseURL() == "" || s.resolver.K8sBearerToken() == "" || s.resolver.HTTPClient() == nil {
		return nil, status.Error(codes.FailedPrecondition, "kubernetes API client is not configured")
	}

	existing, statusCode, err := s.getSecret(ctx, namespace, name)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "read secret: %v", err)
	}
	if statusCode == http.StatusOK && existing.Metadata.Labels[orgLabel] != org {
		return nil, status.Error(codes.PermissionDenied, "secret belongs to another organization")
	}

	httpReq, err := s.newRequest(ctx, http.MethodDelete, s.secretURL(namespace, name), nil)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "build delete request: %v", err)
	}
	resp, body, err := s.do(httpReq)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "delete secret: %v", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
		return nil, status.Errorf(codes.Internal, "k8s delete status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	org, user := tenantFromContext(ctx)
	s.log.Infow("DeleteSecret",
		"org_id", org,
		"user_id", user,
		"secret_name", name,
		"namespace", namespace,
		"k8s_status", resp.StatusCode,
	)

	return &services_pb.DeleteSecretResponse{}, nil
}

// DeleteSecretKey removes a single key from a managed secret.
// If the secret has no remaining keys, the entire secret is deleted.
func (s *SecretManagerService) DeleteSecretKey(ctx context.Context, req *services_pb.DeleteSecretKeyRequest) (*services_pb.DeleteSecretKeyResponse, error) {
	if err := auth.RequireMinOrgRole(ctx, auth.RoleAdmin); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.GetName())
	key := strings.TrimSpace(req.GetKey())
	if name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	if key == "" {
		return nil, status.Error(codes.InvalidArgument, "key is required")
	}

	org, user := tenantFromContext(ctx)
	if org == "" {
		return nil, status.Error(codes.PermissionDenied, "org identity is required")
	}
	name = secret.BuildManagedSecretName(org, name)

	namespace := s.resolver.K8sNamespace()
	if namespace == "" {
		return nil, status.Error(codes.FailedPrecondition, "namespace is not configured")
	}
	if s.resolver.K8sAPIBaseURL() == "" || s.resolver.K8sBearerToken() == "" || s.resolver.HTTPClient() == nil {
		return nil, status.Error(codes.FailedPrecondition, "kubernetes API client is not configured")
	}

	current, statusCode, err := s.getSecret(ctx, namespace, name)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "read secret: %v", err)
	}
	if statusCode == http.StatusNotFound {
		return nil, status.Error(codes.NotFound, "secret not found")
	}
	if current.Metadata.Labels[orgLabel] != org {
		return nil, status.Error(codes.PermissionDenied, "secret belongs to another organization")
	}

	// Remove the key from the data map
	delete(current.Data, key)

	if len(current.Data) == 0 {
		// No keys remaining — delete the entire secret
		httpReq, err := s.newRequest(ctx, http.MethodDelete, s.secretURL(namespace, name), nil)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "build delete request: %v", err)
		}
		resp, body, err := s.do(httpReq)
		if err != nil {
			return nil, status.Errorf(codes.Unavailable, "delete secret: %v", err)
		}
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
			return nil, status.Errorf(codes.Internal, "k8s delete status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
	} else {
		// PUT the secret back without the removed key
		current.APIVersion = "v1"
		current.Kind = "Secret"
		current.Metadata.Name = name
		current.Metadata.Namespace = namespace
		if current.Type == "" {
			current.Type = "Opaque"
		}
		body, err := json.Marshal(current)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "marshal update payload: %v", err)
		}
		httpReq, err := s.newRequest(ctx, http.MethodPut, s.secretURL(namespace, name), body)
		if err != nil {
			return nil, status.Errorf(codes.Internal, "build update request: %v", err)
		}
		resp, respBody, err := s.do(httpReq)
		if err != nil {
			return nil, status.Errorf(codes.Unavailable, "update secret: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, status.Errorf(codes.Internal, "k8s update status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		}
	}

	s.log.Infow("DeleteSecretKey",
		"org_id", org,
		"user_id", user,
		"secret_name", name,
		"key", key,
		"namespace", namespace,
		"remaining_keys", len(current.Data),
	)

	return &services_pb.DeleteSecretKeyResponse{}, nil
}

type k8sSecretList struct {
	Items []k8sSecret `json:"items"`
}

type k8sSecret struct {
	APIVersion string            `json:"apiVersion,omitempty"`
	Kind       string            `json:"kind,omitempty"`
	Metadata   k8sObjectMetadata `json:"metadata,omitempty"`
	Type       string            `json:"type,omitempty"`
	Data       map[string]string `json:"data,omitempty"`
}

type k8sObjectMetadata struct {
	Name            string            `json:"name,omitempty"`
	Namespace       string            `json:"namespace,omitempty"`
	ResourceVersion string            `json:"resourceVersion,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
}

func (s *SecretManagerService) getSecret(ctx context.Context, namespace, name string) (*k8sSecret, int, error) {
	req, err := s.newRequest(ctx, http.MethodGet, s.secretURL(namespace, name), nil)
	if err != nil {
		return nil, 0, err
	}
	resp, body, err := s.do(req)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, resp.StatusCode, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	current := &k8sSecret{}
	if err := json.Unmarshal(body, current); err != nil {
		return nil, 0, fmt.Errorf("decode secret response: %w", err)
	}
	return current, resp.StatusCode, nil
}

func (s *SecretManagerService) createSecret(ctx context.Context, namespace, name, key, encodedValue, orgID string) error {
	payload := &k8sSecret{
		APIVersion: "v1",
		Kind:       "Secret",
		Metadata: k8sObjectMetadata{
			Name:      name,
			Namespace: namespace,
			Labels: map[string]string{
				"app.kubernetes.io/managed-by": "wolveflow-secret-manager",
				orgLabel:                       orgID,
			},
		},
		Type: "Opaque",
		Data: map[string]string{
			key: encodedValue,
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal create payload: %w", err)
	}

	req, err := s.newRequest(ctx, http.MethodPost, s.namespaceSecretsURL(namespace), body)
	if err != nil {
		return err
	}
	resp, respBody, err := s.do(req)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

func (s *SecretManagerService) updateSecret(ctx context.Context, current *k8sSecret, namespace, name, key, encodedValue string) error {
	if current == nil {
		return fmt.Errorf("current secret is nil")
	}
	if current.Data == nil {
		current.Data = make(map[string]string)
	}
	current.APIVersion = "v1"
	current.Kind = "Secret"
	current.Metadata.Name = name
	current.Metadata.Namespace = namespace
	if current.Type == "" {
		current.Type = "Opaque"
	}
	current.Data[key] = encodedValue

	body, err := json.Marshal(current)
	if err != nil {
		return fmt.Errorf("marshal update payload: %w", err)
	}

	req, err := s.newRequest(ctx, http.MethodPut, s.secretURL(namespace, name), body)
	if err != nil {
		return err
	}
	resp, respBody, err := s.do(req)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

func (s *SecretManagerService) namespaceSecretsURL(namespace string) string {
	return fmt.Sprintf(
		"%s/api/v1/namespaces/%s/secrets",
		strings.TrimRight(s.resolver.K8sAPIBaseURL(), "/"),
		url.PathEscape(namespace),
	)
}

func (s *SecretManagerService) secretURL(namespace, name string) string {
	return fmt.Sprintf("%s/%s", s.namespaceSecretsURL(namespace), url.PathEscape(name))
}

func (s *SecretManagerService) newRequest(ctx context.Context, method, target string, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.resolver.K8sBearerToken())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func (s *SecretManagerService) do(req *http.Request) (*http.Response, []byte, error) {
	resp, err := s.resolver.HTTPClient().Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, nil, err
	}
	return resp, body, nil
}

func tenantFromContext(ctx context.Context) (orgID, userID string) {
	tenant, err := auth.MustGetTenant(ctx)
	if err != nil || tenant == nil {
		return "", ""
	}
	return tenant.GetOrgId(), tenant.GetUserId()
}

func secretSourceType(sv *common_pb.SecretValue) string {
	if sv == nil {
		return "nil"
	}
	switch sv.GetSource().(type) {
	case *common_pb.SecretValue_Text:
		return "text"
	case *common_pb.SecretValue_K8SSecretRef:
		ref := sv.GetK8SSecretRef()
		return fmt.Sprintf("k8s_secret_ref(%s/%s)", ref.GetName(), ref.GetKey())
	default:
		return "unknown"
	}
}

func upsertAction(statusCode int) string {
	if statusCode == http.StatusNotFound {
		return "created"
	}
	return "updated"
}
