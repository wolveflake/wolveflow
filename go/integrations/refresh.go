// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package integrations

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/wolveflake/wolveflow/go/common/auth"
	common_pb "github.com/wolveflake/wolveflow/proto/common"
	model_pb "github.com/wolveflake/wolveflow/proto/model"
	services_pb "github.com/wolveflake/wolveflow/proto/services"
)

// refreshSkew is how far in advance of the actual expiry we'll proactively
// refresh. 5 minutes is the standard heuristic — long enough to absorb clock
// skew + network latency, short enough that we don't burn refresh-token quota.
const refreshSkew = 5 * time.Minute

// expiresAtConfigKey is the key under Processor.configuration_values where
// the access_token expiry timestamp (Unix ms) lives. Stored as a non-secret
// because it's just a timestamp.
const expiresAtConfigKey = "expires_at_ms"

// RefreshResult is what an integration-specific refresher returns when it
// successfully exchanges a refresh_token for a fresh access_token.
type RefreshResult struct {
	// AccessToken is the new bearer token.
	AccessToken string
	// ExpiresAtMs is the new expiry as Unix ms. 0 means "unknown — don't write back".
	ExpiresAtMs int64
	// RefreshToken is optionally rotated by the provider. Empty means "keep the existing one".
	RefreshToken string
}

// Refresher is implemented by per-integration refresh logic. Given the
// current Processor (with its secret_configuration_values populated by the
// caller), it makes the provider-specific HTTP call to mint a new access
// token and returns the result.
type Refresher interface {
	// Refresh consumes the current secret values from p (access_token,
	// refresh_token, client_id, client_secret as relevant) and returns the
	// new credentials. Resolving secret values is the caller's responsibility.
	Refresh(ctx context.Context, p *model_pb.Processor, resolved map[string]string) (*RefreshResult, error)
}

// Manager handles lazy token refresh + persistence for integration processors.
// Created once at service startup; safe for concurrent use.
type Manager struct {
	configurationStore services_pb.ConfigurationServiceClient
	secretStore        services_pb.SecretServiceClient
	refreshers         map[string]Refresher
	locks              sync.Map // key: orgID|processorID -> *sync.Mutex
}

// NewManager builds a Manager with the Refresher of every registered
// integration whose refresh strategy is not NONE. Create it after all
// integrations are registered. Pass a nil
// secretStore to disable refresh entirely (resolving secrets requires it).
func NewManager(cs services_pb.ConfigurationServiceClient, ss services_pb.SecretServiceClient) *Manager {
	m := &Manager{
		configurationStore: cs,
		secretStore:        ss,
		refreshers:         map[string]Refresher{},
	}
	for name, def := range registry {
		if def.RefreshStrategy != model_pb.RefreshStrategy_REFRESH_STRATEGY_NONE && def.Refresher != nil {
			m.refreshers[name] = def.Refresher
		}
	}
	return m
}

// MaybeRefresh inspects the processor and, if it's an IntegrationProcessor
// whose token is near expiry, performs a refresh and persists the updated
// tokens. Returns the (possibly updated) processor — callers should use this
// for any subsequent secret resolution.
//
// On any failure (no refresher, missing creds, provider error, persist error)
// MaybeRefresh logs a warning and returns the ORIGINAL processor unchanged,
// so the caller can attempt the lambda call with the stale token. This keeps
// transient refresh failures from masking a still-working token.
func (m *Manager) MaybeRefresh(ctx context.Context, p *model_pb.Processor) *model_pb.Processor {
	if p == nil {
		return p
	}
	ip := p.GetIntegration()
	if ip == nil {
		return p // not an integration processor
	}
	def := Get(ip.GetIntegration())
	if def == nil {
		return p // unknown integration — surfaced elsewhere
	}
	if def.RefreshStrategy == model_pb.RefreshStrategy_REFRESH_STRATEGY_NONE {
		return p
	}
	if !shouldRefresh(p) {
		return p
	}

	refresher, ok := m.refreshers[ip.GetIntegration()]
	if !ok {
		// Strategy is non-NONE but we haven't registered a concrete refresher.
		log.Printf("integrations: no refresher registered for %q (strategy=%v); using stale token",
			ip.GetIntegration(), def.RefreshStrategy)
		return p
	}

	updated, err := m.refreshAndPersist(ctx, p, def, refresher)
	if err != nil {
		log.Printf("integrations: refresh failed for processor %s (integration=%s): %v — using stale token",
			p.GetId(), ip.GetIntegration(), err)
		return p
	}
	return updated
}

// shouldRefresh returns true when the processor's access token is within
// refreshSkew of its expiry. If expires_at_ms is missing or zero we don't
// refresh — there's nothing to compare against, and many integrations
// support tokens that simply don't carry an expiry.
func shouldRefresh(p *model_pb.Processor) bool {
	cfg := p.GetConfigurationValues()
	if cfg == nil {
		return false
	}
	expVal := cfg.GetFields()[expiresAtConfigKey]
	if expVal == nil {
		return false
	}
	exp := int64(expVal.GetNumberValue())
	if exp == 0 {
		return false
	}
	return time.Now().UnixMilli() >= exp-refreshSkew.Milliseconds()
}

// refreshAndPersist runs under a per-processor singleflight lock so concurrent
// lambda invocations don't all hit the provider at once. It re-checks
// shouldRefresh under the lock to absorb the race where we waited for a
// concurrent refresh and now have a fresh token already.
func (m *Manager) refreshAndPersist(ctx context.Context, p *model_pb.Processor, def *Definition, r Refresher) (*model_pb.Processor, error) {
	lock := m.lockFor(lockKey(p))
	lock.Lock()
	defer lock.Unlock()

	// Re-fetch the processor under the lock — another goroutine may have
	// already refreshed while we were waiting.
	getResp, err := m.configurationStore.GetProcessor(ctx, &services_pb.GetProcessorRequest{
		ProcessorId: p.GetId(),
	})
	if err != nil {
		return nil, fmt.Errorf("re-fetch processor under lock: %w", err)
	}
	current := getResp.GetProcessor()
	if current == nil {
		return nil, fmt.Errorf("processor %s not found under lock", p.GetId())
	}
	if !shouldRefresh(current) {
		return current, nil // someone else refreshed; we're done
	}

	// Resolve the relevant secrets so the refresher gets plaintext.
	resolved, err := m.resolveRefreshSecrets(ctx, current, def)
	if err != nil {
		return nil, fmt.Errorf("resolve refresh secrets: %w", err)
	}

	result, err := r.Refresh(ctx, current, resolved)
	if err != nil {
		return nil, fmt.Errorf("provider refresh: %w", err)
	}
	if result == nil || result.AccessToken == "" {
		return nil, fmt.Errorf("provider returned empty access_token")
	}

	// Build the updated processor: clone, swap the access_token + expires_at_ms,
	// optionally rotate refresh_token if the provider returned a new one.
	updated := proto.Clone(current).(*model_pb.Processor)
	if updated.SecretConfigurationValues == nil {
		updated.SecretConfigurationValues = map[string]*common_pb.SecretValue{}
	}
	updated.SecretConfigurationValues[def.AccessTokenSecretKey] = &common_pb.SecretValue{
		Source: &common_pb.SecretValue_Text{Text: result.AccessToken},
	}
	if result.RefreshToken != "" {
		updated.SecretConfigurationValues["refresh_token"] = &common_pb.SecretValue{
			Source: &common_pb.SecretValue_Text{Text: result.RefreshToken},
		}
	}
	if result.ExpiresAtMs > 0 {
		if updated.ConfigurationValues == nil {
			updated.ConfigurationValues = &structpb.Struct{Fields: map[string]*structpb.Value{}}
		}
		updated.ConfigurationValues.Fields[expiresAtConfigKey] = structpb.NewNumberValue(float64(result.ExpiresAtMs))
	}

	// Persist via UpdateProcessor with admin elevation so the call passes
	// auth.RequireMinOrgRole even when the originating workflow caller is
	// a regular member.
	sysCtx := systemAdminContext(ctx, current.GetTenant())
	if _, err := m.configurationStore.UpdateProcessor(sysCtx, &services_pb.UpdateProcessorRequest{
		Processor: updated,
	}); err != nil {
		return nil, fmt.Errorf("persist refreshed processor: %w", err)
	}

	log.Printf("integrations: refreshed token for processor %s (integration=%s, expires_in=%dms)",
		updated.GetId(), def.Name, result.ExpiresAtMs-time.Now().UnixMilli())
	return updated, nil
}

// resolveRefreshSecrets returns plaintext for the secret_configuration_values
// keys that the refresher needs. Missing keys are returned as empty strings —
// the refresher decides whether they're required.
func (m *Manager) resolveRefreshSecrets(ctx context.Context, p *model_pb.Processor, def *Definition) (map[string]string, error) {
	out := map[string]string{}
	if m.secretStore == nil {
		return out, fmt.Errorf("SecretService not wired; cannot resolve secret_configuration_values for refresh")
	}
	for key, sv := range p.GetSecretConfigurationValues() {
		resp, err := m.secretStore.ResolveSecret(ctx, &services_pb.ResolveSecretRequest{Secret: sv})
		if err != nil {
			return nil, fmt.Errorf("resolve secret %q: %w", key, err)
		}
		out[key] = resp.GetValue()
	}
	return out, nil
}

func (m *Manager) lockFor(key string) *sync.Mutex {
	actual, _ := m.locks.LoadOrStore(key, &sync.Mutex{})
	return actual.(*sync.Mutex)
}

func lockKey(p *model_pb.Processor) string {
	t := p.GetTenant()
	return t.GetOrgId() + "|" + p.GetId()
}

// systemAdminContext attaches the processor's tenant + an admin role to the
// outgoing gRPC metadata, so privileged ConfigurationService writes (e.g.,
// UpdateProcessor + the SecretService UpsertSecret it triggers) succeed even
// when the originating event is being processed under a non-admin caller.
func systemAdminContext(ctx context.Context, t *model_pb.TenantInfo) context.Context {
	return metadata.AppendToOutgoingContext(ctx,
		auth.HeaderOrgID, t.GetOrgId(),
		auth.HeaderUserID, t.GetUserId(),
		auth.HeaderOrgRole, auth.RoleAdmin,
	)
}
