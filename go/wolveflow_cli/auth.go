// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package wolveflow_cli

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Sign-in is OAuth 2.0 authorization code + PKCE with a loopback redirect
// (RFC 8252), against the authorization server the Wolveflow gateway
// advertises. It is the same flow MCP clients use, so the resulting access
// token is accepted by /v1 exactly like theirs.

const (
	envCredentialsFile = "WOLVEFLOW_CREDENTIALS_FILE"
	envOAuthClientID   = "WOLVEFLOW_OAUTH_CLIENT_ID"

	// Scopes the gateway needs to resolve the caller's organization, plus
	// offline_access so the sign-in can be refreshed without the browser.
	loginScopes = "openid user:org:read offline_access"

	callbackPath = "/callback"
	// refreshSkew renews a token slightly before it expires.
	refreshSkew = 60 * time.Second
)

// credential is one stored sign-in, keyed by the server it is for.
type credential struct {
	AccessToken   string    `json:"access_token"`
	RefreshToken  string    `json:"refresh_token,omitempty"`
	Expiry        time.Time `json:"expiry,omitempty"`
	TokenEndpoint string    `json:"token_endpoint"`
	ClientID      string    `json:"client_id"`
}

// oauthClient is this machine's registration with the authorization server.
// It holds no secret (the CLI is a public client), and is kept across
// sign-outs so signing in again does not register a new client each time.
type oauthClient struct {
	ClientID string `json:"client_id"`
	Port     int    `json:"port"`
}

type credentialFile struct {
	Credentials map[string]credential  `json:"credentials,omitempty"`
	Clients     map[string]oauthClient `json:"clients,omitempty"`
}

// credStore keeps sign-ins in one JSON file readable only by its owner.
type credStore struct{ path string }

func defaultCredStore(getenv func(string) string) (*credStore, error) {
	if p := getenv(envCredentialsFile); p != "" {
		return &credStore{path: p}, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("find a config directory for the sign-in: %w", err)
	}
	path := filepath.Join(dir, "wolveflow", "credentials.json")
	// Keep using a sign-in saved by the standalone wolve client.
	if legacy := filepath.Join(dir, "wolve", "credentials.json"); !fileExists(path) && fileExists(legacy) {
		path = legacy
	}
	return &credStore{path: path}, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s *credStore) read() (credentialFile, error) {
	var f credentialFile
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, fmt.Errorf("read %s: %w", s.path, err)
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return f, fmt.Errorf("%s is not valid JSON (delete it and run `wolveflow login` again): %w", s.path, err)
	}
	return f, nil
}

func (s *credStore) update(change func(*credentialFile)) error {
	f, err := s.read()
	if err != nil {
		return err
	}
	if f.Credentials == nil {
		f.Credentials = map[string]credential{}
	}
	if f.Clients == nil {
		f.Clients = map[string]oauthClient{}
	}
	change(&f)

	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("encode sign-in: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(s.path), err)
	}
	// Write to a private temp file and rename, so a crash never leaves a
	// half-written or world-readable credentials file.
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".credentials-*")
	if err != nil {
		return fmt.Errorf("write sign-in: %w", err)
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("write sign-in: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("write sign-in: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write sign-in: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("write sign-in: %w", err)
	}
	return nil
}

// ---- authorization server ----

type serverMetadata struct {
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
	RevocationEndpoint    string   `json:"revocation_endpoint"`
	ScopesSupported       []string `json:"scopes_supported"`
}

// errNoSignIn means the server does not advertise an authorization server:
// the local runtime, which needs no sign-in.
var errNoSignIn = errors.New("this server has no sign-in")

func (c *client) discover(ctx context.Context) (serverMetadata, error) {
	var meta serverMetadata
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/.well-known/oauth-authorization-server", nil)
	if err != nil {
		return meta, fmt.Errorf("build request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return meta, c.explainTransportError(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &meta) != nil ||
		meta.AuthorizationEndpoint == "" || meta.TokenEndpoint == "" {
		return meta, errNoSignIn
	}
	return meta, nil
}

func (c *client) registerClient(ctx context.Context, meta serverMetadata, redirectURI string) (string, error) {
	if meta.RegistrationEndpoint == "" {
		return "", fmt.Errorf("the sign-in server does not allow client registration: set %s to a pre-registered OAuth client id", envOAuthClientID)
	}
	body, _ := json.Marshal(map[string]any{
		"client_name":                "Wolve CLI",
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, meta.RegistrationEndpoint, strings.NewReader(string(body)))
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("register with the sign-in server: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		ClientID string `json:"client_id"`
	}
	if resp.StatusCode/100 != 2 || json.Unmarshal(raw, &out) != nil || out.ClientID == "" {
		return "", fmt.Errorf("register with the sign-in server: HTTP %d: %s", resp.StatusCode, oauthErrorText(raw))
	}
	return out.ClientID, nil
}

// oauthError is an error response from the token endpoint.
type oauthError struct {
	Code string
	Text string
}

func (e *oauthError) Error() string { return e.Text }

func oauthErrorText(raw []byte) string {
	var e struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error != "" {
		if e.Description != "" {
			return e.Error + ": " + e.Description
		}
		return e.Error
	}
	text := strings.TrimSpace(string(raw))
	if len(text) > 200 {
		text = text[:200] + "..."
	}
	return text
}

// exchange posts a grant to the token endpoint and returns the new credential.
func (c *client) exchange(ctx context.Context, tokenEndpoint, clientID string, form url.Values) (credential, error) {
	form.Set("client_id", clientID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return credential{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return credential{}, fmt.Errorf("reach the sign-in server: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return credential{}, &oauthError{Code: e.Error, Text: oauthErrorText(raw)}
	}
	var out struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.AccessToken == "" {
		return credential{}, errors.New("the sign-in server returned no access token")
	}
	cred := credential{
		AccessToken:   out.AccessToken,
		RefreshToken:  out.RefreshToken,
		TokenEndpoint: tokenEndpoint,
		ClientID:      clientID,
	}
	if out.ExpiresIn > 0 {
		cred.Expiry = time.Now().Add(time.Duration(out.ExpiresIn) * time.Second)
	}
	return cred, nil
}

// storedToken returns the access token saved by `wolveflow login` for this
// server, refreshing it first when it has expired. It returns "" when there
// is no sign-in.
func (a *app) storedToken(ctx context.Context) (string, error) {
	f, err := a.store.read()
	if err != nil {
		return "", err
	}
	cred, ok := f.Credentials[a.client.baseURL]
	if !ok {
		return "", nil
	}
	if cred.Expiry.IsZero() || time.Until(cred.Expiry) > refreshSkew {
		return cred.AccessToken, nil
	}
	if cred.RefreshToken == "" {
		return "", errors.New("your sign-in has expired: run `wolveflow login`")
	}
	fresh, err := a.client.exchange(ctx, cred.TokenEndpoint, cred.ClientID, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {cred.RefreshToken},
	})
	if err != nil {
		var oerr *oauthError
		if errors.As(err, &oerr) {
			return "", fmt.Errorf("your sign-in has expired (%s): run `wolveflow login`", oerr.Text)
		}
		return "", err
	}
	if fresh.RefreshToken == "" {
		fresh.RefreshToken = cred.RefreshToken
	}
	if err := a.store.update(func(f *credentialFile) { f.Credentials[a.client.baseURL] = fresh }); err != nil {
		return "", err
	}
	return fresh.AccessToken, nil
}

// ---- login ----

func randomString() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random value: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

type callbackResult struct {
	code string
	err  error
}

func (a *app) login(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	noBrowser := fs.Bool("no-browser", false, "")
	timeout := fs.Duration("timeout", 5*time.Minute, "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usagef("takes no arguments")
	}

	meta, err := a.client.discover(ctx)
	if errors.Is(err, errNoSignIn) {
		fmt.Fprintf(a.out, "%s has no sign-in (the local runtime runs every request as its own organization). Nothing to do.\n", a.client.baseURL)
		return nil
	}
	if err != nil {
		return err
	}

	f, err := a.store.read()
	if err != nil {
		return err
	}
	saved, haveClient := f.Clients[a.client.baseURL]
	if id := a.getenv(envOAuthClientID); id != "" {
		saved, haveClient = oauthClient{ClientID: id, Port: saved.Port}, true
	}

	// The redirect address is fixed at registration, so reuse the registered
	// port when it is free and register again when it is not.
	var listener net.Listener
	if haveClient && saved.Port != 0 {
		listener, _ = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", saved.Port))
	}
	if listener == nil {
		if listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return fmt.Errorf("open a local port for the sign-in redirect: %w", err)
		}
		if a.getenv(envOAuthClientID) == "" {
			haveClient = false
		}
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d%s", port, callbackPath)

	clientID := saved.ClientID
	if !haveClient {
		if clientID, err = a.client.registerClient(ctx, meta, redirectURI); err != nil {
			return err
		}
		registered := oauthClient{ClientID: clientID, Port: port}
		if err := a.store.update(func(f *credentialFile) { f.Clients[a.client.baseURL] = registered }); err != nil {
			return err
		}
	}

	verifier, err := randomString()
	if err != nil {
		return err
	}
	state, err := randomString()
	if err != nil {
		return err
	}
	challenge := sha256.Sum256([]byte(verifier))
	authURL := meta.AuthorizationEndpoint + "?" + url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI},
		"scope":                 {loginScopes},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
	}.Encode()

	results := make(chan callbackResult, 1)
	srv := &http.Server{Handler: callbackHandler(state, results), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(listener) }()
	defer srv.Close()

	fmt.Fprintf(a.out, "Sign in to %s in your browser:\n\n  %s\n\n", a.client.baseURL, authURL)
	if !*noBrowser {
		if err := a.openBrowser(authURL); err != nil {
			fmt.Fprintln(a.out, "Could not open a browser; open the link above yourself.")
		}
	}
	fmt.Fprintln(a.out, "Waiting for you to finish signing in...")

	var result callbackResult
	select {
	case result = <-results:
	case <-time.After(*timeout):
		return fmt.Errorf("no sign-in completed within %s", *timeout)
	case <-ctx.Done():
		return ctx.Err()
	}
	if result.err != nil {
		return result.err
	}

	cred, err := a.client.exchange(ctx, meta.TokenEndpoint, clientID, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {result.code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	})
	if err != nil {
		var oerr *oauthError
		if errors.As(err, &oerr) && oerr.Code == "invalid_client" {
			// The saved registration is gone on the server; drop it so the
			// next attempt registers again.
			_ = a.store.update(func(f *credentialFile) { delete(f.Clients, a.client.baseURL) })
			return fmt.Errorf("the sign-in server no longer recognizes this CLI (%s): run `wolveflow login` again", oerr.Text)
		}
		return fmt.Errorf("finish sign-in: %w", err)
	}
	if err := a.store.update(func(f *credentialFile) { f.Credentials[a.client.baseURL] = cred }); err != nil {
		return err
	}

	fmt.Fprintf(a.out, "✓ signed in to %s\n", a.client.baseURL)
	a.client.bearer, a.client.usingAPIKey = cred.AccessToken, false
	if id, err := a.client.identity(ctx); err == nil {
		fmt.Fprintf(a.out, "  %s\n", id.describe())
	}
	if a.getenv(envAPIKey) != "" {
		fmt.Fprintf(a.out, "  Note: %s is set and takes precedence over this sign-in.\n", envAPIKey)
	}
	return nil
}

// callbackHandler receives the browser redirect that ends the sign-in.
func callbackHandler(state string, results chan<- callbackResult) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != callbackPath {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		result := callbackResult{code: q.Get("code")}
		switch {
		case q.Get("state") != state:
			// Not the redirect this login started: ignore it and keep waiting.
			http.Error(w, "This sign-in link does not match the one wolveflow started. Run `wolveflow login` again.", http.StatusBadRequest)
			return
		case q.Get("error") != "":
			result.err = fmt.Errorf("sign-in was not completed: %s", firstNonEmpty(q.Get("error_description"), q.Get("error")))
		case result.code == "":
			result.err = errors.New("sign-in was not completed: the browser returned no authorization code")
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if result.err != nil {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "<!doctype html><title>Wolveflake</title><p>Sign-in was not completed. Return to your terminal for details.</p>")
		} else {
			fmt.Fprint(w, "<!doctype html><title>Wolveflake</title><p>You're signed in. You can close this tab and return to your terminal.</p>")
		}
		select {
		case results <- result:
		default:
		}
	})
}

func openBrowser(target string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", target).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
	default:
		return exec.Command("xdg-open", target).Start()
	}
}

// ---- logout ----

func (a *app) logout(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return usagef("takes no arguments")
	}
	f, err := a.store.read()
	if err != nil {
		return err
	}
	cred, ok := f.Credentials[a.client.baseURL]
	if !ok {
		fmt.Fprintf(a.out, "Not signed in to %s.\n", a.client.baseURL)
		return nil
	}
	// Removing the local copy is what signs this machine out. Revoking the
	// refresh token on the server is best effort.
	if err := a.store.update(func(f *credentialFile) { delete(f.Credentials, a.client.baseURL) }); err != nil {
		return err
	}
	if meta, err := a.client.discover(ctx); err == nil && meta.RevocationEndpoint != "" && cred.RefreshToken != "" {
		form := url.Values{"token": {cred.RefreshToken}, "token_type_hint": {"refresh_token"}, "client_id": {cred.ClientID}}
		if req, err := http.NewRequestWithContext(ctx, http.MethodPost, meta.RevocationEndpoint, strings.NewReader(form.Encode())); err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if resp, err := a.client.http.Do(req); err == nil {
				resp.Body.Close()
			}
		}
	}
	fmt.Fprintf(a.out, "✓ signed out of %s\n", a.client.baseURL)
	return nil
}

// ---- whoami ----

type identity struct {
	UserID  string `json:"user_id"`
	OrgID   string `json:"org_id"`
	OrgRole string `json:"org_role"`
}

func (id identity) describe() string {
	role := strings.TrimPrefix(id.OrgRole, "org:")
	if role == "" {
		role = "no role"
	}
	return fmt.Sprintf("user %s, organization %s (%s)", id.UserID, id.OrgID, role)
}

func (c *client) identity(ctx context.Context) (identity, error) {
	var id identity
	err := c.do(ctx, http.MethodGet, "/v1/auth/identity", nil, &id)
	return id, err
}

func (a *app) whoami(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return usagef("takes no arguments")
	}
	id, err := a.client.identity(ctx)
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound {
		fmt.Fprintf(a.out, "%s has no accounts (the local runtime runs every request as its own organization).\n", a.client.baseURL)
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s\n  %s\n", a.client.baseURL, id.describe())
	return nil
}
