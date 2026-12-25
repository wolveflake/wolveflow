// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package secret

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/structpb"

	common_pb "github.com/wolveflake/wolveflow/proto/common"
)

const (
	// EnvK8sSecretMountDir overrides the directory used for K8s Secret file mounts.
	EnvK8sSecretMountDir = "WOLVEFLOW_K8S_SECRET_MOUNT_DIR"
	// DefaultK8sSecretMountDir is the default root for mounted secret files.
	DefaultK8sSecretMountDir = "/var/run/secrets/wolveflow"

	// Default in-cluster service account files.
	defaultK8sTokenFile     = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	defaultK8sCAFile        = "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"
	defaultK8sNamespaceFile = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"

	// In-cluster API discovery env vars.
	k8sServiceHostEnv = "KUBERNETES_SERVICE_HOST"
	k8sServicePortEnv = "KUBERNETES_SERVICE_PORT"
	podNamespaceEnv   = "POD_NAMESPACE"
)

// ResolverOptions configures secret resolution behavior.
type ResolverOptions struct {
	K8sSecretMountDir string
	K8sAPIBaseURL     string
	K8sBearerToken    string
	K8sNamespace      string
	K8sTokenFile      string
	K8sCAFile         string
	K8sNamespaceFile  string
	K8sAPITimeout     time.Duration
	HTTPClient        *http.Client
}

// Resolver resolves SecretValue inputs into concrete values.
type Resolver struct {
	k8sSecretMountDir string
	k8sAPIBaseURL     string
	k8sBearerToken    string
	k8sNamespace      string
	httpClient        *http.Client
}

// NewResolver creates a resolver using optional overrides and environment defaults.
func NewResolver(opts ResolverOptions) *Resolver {
	dir := strings.TrimSpace(opts.K8sSecretMountDir)
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv(EnvK8sSecretMountDir))
	}
	if dir == "" {
		dir = DefaultK8sSecretMountDir
	}

	apiBaseURL := strings.TrimSpace(opts.K8sAPIBaseURL)
	if apiBaseURL == "" {
		apiBaseURL = DetectInClusterAPIBaseURL()
	}

	token := strings.TrimSpace(opts.K8sBearerToken)
	if token == "" {
		tokenFile := strings.TrimSpace(opts.K8sTokenFile)
		if tokenFile == "" {
			tokenFile = defaultK8sTokenFile
		}
		token = strings.TrimSpace(ReadOptionalFile(tokenFile))
	}

	namespace := strings.TrimSpace(opts.K8sNamespace)
	if namespace == "" {
		namespace = strings.TrimSpace(os.Getenv(podNamespaceEnv))
	}
	if namespace == "" {
		nsFile := strings.TrimSpace(opts.K8sNamespaceFile)
		if nsFile == "" {
			nsFile = defaultK8sNamespaceFile
		}
		namespace = strings.TrimSpace(ReadOptionalFile(nsFile))
	}

	timeout := opts.K8sAPITimeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		caFile := strings.TrimSpace(opts.K8sCAFile)
		if caFile == "" {
			caFile = defaultK8sCAFile
		}
		httpClient = BuildK8sHTTPClient(apiBaseURL, caFile, timeout)
	}

	return &Resolver{
		k8sSecretMountDir: dir,
		k8sAPIBaseURL:     apiBaseURL,
		k8sBearerToken:    token,
		k8sNamespace:      namespace,
		httpClient:        httpClient,
	}
}

// K8sAPIBaseURL returns the discovered Kubernetes API base URL.
func (r *Resolver) K8sAPIBaseURL() string { return r.k8sAPIBaseURL }

// K8sBearerToken returns the service account bearer token.
func (r *Resolver) K8sBearerToken() string { return r.k8sBearerToken }

// K8sNamespace returns the discovered namespace.
func (r *Resolver) K8sNamespace() string { return r.k8sNamespace }

// HTTPClient returns the configured HTTP client for K8s API calls.
func (r *Resolver) HTTPClient() *http.Client { return r.httpClient }

// ResolveSecret resolves a SecretValue source into a string.
func (r *Resolver) ResolveSecret(ctx context.Context, sv *common_pb.SecretValue) (string, error) {
	if err := ValidateSecretValue(sv); err != nil {
		return "", err
	}
	if sv == nil {
		return "", nil
	}

	msg := sv.ProtoReflect()
	oneof := msg.Descriptor().Oneofs().ByName("source")
	if oneof == nil {
		return "", fmt.Errorf("secret source oneof is not defined")
	}

	active := msg.WhichOneof(oneof)
	if active == nil {
		return "", nil
	}

	switch string(active.Name()) {
	case "text":
		return msg.Get(active).String(), nil
	case "k8s_secret_ref":
		return r.resolveK8sSecretRef(ctx, msg.Get(active).Message())
	default:
		return "", fmt.Errorf("unsupported secret source %q", active.Name())
	}
}

// ValidateSecretValue performs structural validation of SecretValue fields
// without requiring runtime environment access.
func ValidateSecretValue(sv *common_pb.SecretValue) error {
	if sv == nil {
		return nil
	}

	msg := sv.ProtoReflect()
	oneof := msg.Descriptor().Oneofs().ByName("source")
	if oneof == nil {
		return fmt.Errorf("secret source oneof is not defined")
	}

	active := msg.WhichOneof(oneof)
	if active == nil {
		return nil
	}

	switch string(active.Name()) {
	case "text":
		return nil
	case "k8s_secret_ref":
		b, err := protojson.Marshal(msg.Get(active).Message().Interface())
		if err != nil {
			return fmt.Errorf("marshal k8s secret ref: %w", err)
		}
		ref := &common_pb.K8SSecretRef{}
		if err := protojson.Unmarshal(b, ref); err != nil {
			return fmt.Errorf("parse k8s secret ref: %w", err)
		}
		if strings.TrimSpace(ref.GetName()) == "" || strings.TrimSpace(ref.GetKey()) == "" {
			return fmt.Errorf("k8s secret reference requires non-empty name and key")
		}
		return validateK8sRefComponents(
			strings.TrimSpace(ref.GetNamespace()),
			strings.TrimSpace(ref.GetName()),
			strings.TrimSpace(ref.GetKey()),
		)
	default:
		return fmt.Errorf("unsupported secret source %q", active.Name())
	}
}

// validateK8sRefComponents rejects Kubernetes secret reference fields that could be
// abused for path traversal (mounted-file resolution) or to reach outside the caller's
// namespace. Names, keys, and namespaces are DNS-label / data-key shaped and must never
// contain path separators or parent-directory segments.
func validateK8sRefComponents(namespace, name, key string) error {
	for label, v := range map[string]string{"namespace": namespace, "name": name, "key": key} {
		if v == "" {
			continue
		}
		if strings.ContainsAny(v, "/\\") || strings.Contains(v, "..") {
			return fmt.Errorf("k8s secret %s contains illegal path characters", label)
		}
		if v == "." {
			return fmt.Errorf("k8s secret %s is invalid", label)
		}
	}
	return nil
}

// ResolveSecretFromValue resolves legacy struct-based secret values.
// Supported formats:
// 1) plain string
// 2) object matching common.SecretValue JSON shape
func (r *Resolver) ResolveSecretFromValue(ctx context.Context, v *structpb.Value) (string, error) {
	if v == nil {
		return "", nil
	}
	switch kind := v.GetKind().(type) {
	case *structpb.Value_StringValue:
		return kind.StringValue, nil
	}

	structValue := v.GetStructValue()
	if structValue == nil {
		return "", fmt.Errorf("unsupported secret value type")
	}

	b, err := protojson.Marshal(structValue)
	if err != nil {
		return "", fmt.Errorf("marshal secret struct: %w", err)
	}

	sv := &common_pb.SecretValue{}
	if err := protojson.Unmarshal(b, sv); err != nil {
		return "", fmt.Errorf("parse secret struct: %w", err)
	}

	return r.ResolveSecret(ctx, sv)
}

// ParseSecretFromValue extracts a SecretValue from a structpb.Value without resolving it.
// Returns (nil, nil) for nil or plain-string values.
func ParseSecretFromValue(v *structpb.Value) (*common_pb.SecretValue, error) {
	if v == nil {
		return nil, nil
	}
	if _, ok := v.GetKind().(*structpb.Value_StringValue); ok {
		return &common_pb.SecretValue{Source: &common_pb.SecretValue_Text{Text: v.GetStringValue()}}, nil
	}

	structValue := v.GetStructValue()
	if structValue == nil {
		return nil, fmt.Errorf("unsupported secret value type")
	}

	b, err := protojson.Marshal(structValue)
	if err != nil {
		return nil, fmt.Errorf("marshal secret struct: %w", err)
	}

	sv := &common_pb.SecretValue{}
	if err := protojson.Unmarshal(b, sv); err != nil {
		return nil, fmt.Errorf("parse secret struct: %w", err)
	}
	return sv, nil
}

func (r *Resolver) resolveK8sSecretRef(ctx context.Context, refMsg protoreflect.Message) (string, error) {
	b, err := protojson.Marshal(refMsg.Interface())
	if err != nil {
		return "", fmt.Errorf("marshal k8s secret ref: %w", err)
	}

	ref := &common_pb.K8SSecretRef{}
	if err := protojson.Unmarshal(b, ref); err != nil {
		return "", fmt.Errorf("parse k8s secret ref: %w", err)
	}

	name := strings.TrimSpace(ref.GetName())
	key := strings.TrimSpace(ref.GetKey())
	namespace := strings.TrimSpace(ref.GetNamespace())
	if name == "" || key == "" {
		return "", fmt.Errorf("k8s secret reference requires non-empty name and key")
	}
	if err := validateK8sRefComponents(namespace, name, key); err != nil {
		return "", err
	}
	if namespace == "" {
		namespace = r.k8sNamespace
	}

	var apiErr error
	if r.httpClient != nil && r.k8sAPIBaseURL != "" && r.k8sBearerToken != "" && namespace != "" {
		val, err := r.fetchFromK8sAPI(ctx, namespace, name, key)
		if err == nil {
			return val, nil
		}
		apiErr = err
	}

	val, fileErr := r.fetchFromMountedSecret(namespace, name, key)
	if fileErr == nil {
		return val, nil
	}

	if apiErr != nil {
		return "", fmt.Errorf(
			"resolve k8s secret %q key %q failed: api=%v; file=%v",
			name,
			key,
			apiErr,
			fileErr,
		)
	}
	return "", fileErr
}

// ResolveSecret keeps backward compatibility with existing call sites that do
// not consume resolution errors.
func ResolveSecret(sv *common_pb.SecretValue) string {
	resolver := NewResolver(ResolverOptions{})
	value, err := resolver.ResolveSecret(context.Background(), sv)
	if err != nil {
		return ""
	}
	return value
}

func (r *Resolver) fetchFromMountedSecret(namespace, name, key string) (string, error) {
	if err := validateK8sRefComponents(namespace, name, key); err != nil {
		return "", err
	}

	pathParts := []string{r.k8sSecretMountDir}
	if namespace != "" {
		pathParts = append(pathParts, namespace)
	}
	pathParts = append(pathParts, name, key)

	secretPath := filepath.Clean(filepath.Join(pathParts...))

	// Defense in depth: even though the components are validated above, confirm the
	// resolved path never escapes the mount root before touching the filesystem.
	root := filepath.Clean(r.k8sSecretMountDir)
	if secretPath != root && !strings.HasPrefix(secretPath, root+string(os.PathSeparator)) {
		return "", fmt.Errorf("resolved secret path escapes mount directory")
	}

	content, err := os.ReadFile(secretPath)
	if err != nil {
		return "", fmt.Errorf("read mounted k8s secret %q key %q: %w", name, key, err)
	}
	return strings.TrimSpace(string(content)), nil
}

func (r *Resolver) fetchFromK8sAPI(ctx context.Context, namespace, name, key string) (string, error) {
	secretURL := fmt.Sprintf(
		"%s/api/v1/namespaces/%s/secrets/%s",
		strings.TrimRight(r.k8sAPIBaseURL, "/"),
		url.PathEscape(namespace),
		url.PathEscape(name),
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, secretURL, nil)
	if err != nil {
		return "", fmt.Errorf("build k8s request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+r.k8sBearerToken)

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("call k8s api: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("k8s api status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var secretResp struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(body, &secretResp); err != nil {
		return "", fmt.Errorf("decode k8s secret response: %w", err)
	}

	raw, ok := secretResp.Data[key]
	if !ok {
		return "", fmt.Errorf("key %q not found in secret %q", key, name)
	}

	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", fmt.Errorf("decode k8s secret key %q: %w", key, err)
	}
	return strings.TrimSpace(string(decoded)), nil
}

// DetectInClusterAPIBaseURL discovers the Kubernetes API server URL from
// in-cluster environment variables.
func DetectInClusterAPIBaseURL() string {
	host := strings.TrimSpace(os.Getenv(k8sServiceHostEnv))
	port := strings.TrimSpace(os.Getenv(k8sServicePortEnv))
	if host == "" || port == "" {
		return ""
	}
	return fmt.Sprintf("https://%s:%s", host, port)
}

// BuildK8sHTTPClient creates an HTTP client configured for Kubernetes API access.
func BuildK8sHTTPClient(apiBaseURL, caFile string, timeout time.Duration) *http.Client {
	if apiBaseURL == "" {
		return nil
	}

	u, err := url.Parse(apiBaseURL)
	if err != nil {
		return &http.Client{Timeout: timeout}
	}
	if u.Scheme != "https" {
		return &http.Client{Timeout: timeout}
	}

	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}

	caData := ReadOptionalFile(caFile)
	if caData != "" {
		_ = pool.AppendCertsFromPEM([]byte(caData))
	}

	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
				RootCAs:    pool,
			},
		},
	}
}

// ReadOptionalFile reads a file, returning an empty string on any error.
func ReadOptionalFile(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}
