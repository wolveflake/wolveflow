// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

package wolveflow_cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeOAuth is a minimal authorization server: metadata, dynamic client
// registration, a token endpoint that enforces PKCE, and revocation.
type fakeOAuth struct {
	baseURL string

	registrations []map[string]any
	// challenge is what the "browser" saw on the authorize URL; the token
	// endpoint checks the code_verifier against it.
	challenge   string
	redirectURI string

	issued       int
	refreshes    int
	revoked      []string
	tokenError   string // when set, the token endpoint fails with this code
	expiresIn    int64
	noRegister   bool
	knownClients map[string]bool
}

func withOAuth(f *fakeAPI, srv *httptest.Server) *fakeOAuth {
	o := &fakeOAuth{baseURL: srv.URL, expiresIn: 3600, knownClients: map[string]bool{}}
	f.oauth = o
	return o
}

func (o *fakeOAuth) accessToken() string { return fmt.Sprintf("access-%d", o.issued) }

// handle serves the OAuth routes. It reports whether it handled the request.
func (o *fakeOAuth) handle(w http.ResponseWriter, r *http.Request, raw []byte, body map[string]any) bool {
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	switch r.URL.Path {
	case "/.well-known/oauth-authorization-server":
		meta := map[string]any{
			"authorization_endpoint": o.baseURL + "/oauth/authorize",
			"token_endpoint":         o.baseURL + "/oauth/token",
			"revocation_endpoint":    o.baseURL + "/oauth/revoke",
		}
		if !o.noRegister {
			meta["registration_endpoint"] = o.baseURL + "/oauth/register"
		}
		reply(http.StatusOK, meta)
	case "/oauth/register":
		o.registrations = append(o.registrations, body)
		id := fmt.Sprintf("client-%d", len(o.registrations))
		o.knownClients[id] = true
		reply(http.StatusCreated, map[string]any{"client_id": id})
	case "/oauth/token":
		form, _ := url.ParseQuery(string(raw))
		if o.tokenError != "" {
			reply(http.StatusBadRequest, map[string]any{"error": o.tokenError, "error_description": "nope"})
			return true
		}
		switch form.Get("grant_type") {
		case "authorization_code":
			sum := sha256.Sum256([]byte(form.Get("code_verifier")))
			switch {
			case !o.knownClients[form.Get("client_id")]:
				reply(http.StatusUnauthorized, map[string]any{"error": "invalid_client"})
				return true
			case form.Get("code") != "the-code",
				form.Get("redirect_uri") != o.redirectURI,
				base64.RawURLEncoding.EncodeToString(sum[:]) != o.challenge:
				reply(http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "PKCE or code mismatch"})
				return true
			}
		case "refresh_token":
			if form.Get("refresh_token") != fmt.Sprintf("refresh-%d", o.issued) {
				reply(http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "refresh token is not valid"})
				return true
			}
			o.refreshes++
		default:
			reply(http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"})
			return true
		}
		o.issued++
		reply(http.StatusOK, map[string]any{
			"access_token":  o.accessToken(),
			"refresh_token": fmt.Sprintf("refresh-%d", o.issued),
			"expires_in":    o.expiresIn,
		})
	case "/oauth/revoke":
		form, _ := url.ParseQuery(string(raw))
		o.revoked = append(o.revoked, form.Get("token"))
		w.WriteHeader(http.StatusOK)
	case "/v1/auth/identity":
		if r.Header.Get("Authorization") != "Bearer "+o.accessToken() || o.issued == 0 {
			http.Error(w, "Invalid or expired token", http.StatusUnauthorized)
			return true
		}
		reply(http.StatusOK, map[string]any{"user_id": "user_42", "org_id": "org_acme", "org_role": "org:admin"})
	default:
		return false
	}
	return true
}

// session runs several commands that share one credentials file, as a
// developer's shell would.
type session struct {
	t     *testing.T
	api   *fakeAPI
	oauth *fakeOAuth
	srv   *httptest.Server
	file  string
	env   map[string]string
	// browser stands in for the user: it receives the sign-in URL.
	browser func(authURL string) error
}

func newSession(t *testing.T) *session {
	api, srv := newFakeAPI(t)
	s := &session{t: t, api: api, srv: srv, oauth: withOAuth(api, srv), env: map[string]string{}}
	s.file = filepath.Join(t.TempDir(), "wolveflow", "credentials.json")
	s.browser = s.approve
	return s
}

// approve behaves like a user who signs in and approves: it follows the
// redirect back to the CLI with a code and the same state.
func (s *session) approve(authURL string) error { return s.redirect(authURL, nil) }

func (s *session) redirect(authURL string, override url.Values) error {
	u, err := url.Parse(authURL)
	if err != nil {
		return err
	}
	q := u.Query()
	s.api.mu.Lock()
	s.oauth.challenge = q.Get("code_challenge")
	s.oauth.redirectURI = q.Get("redirect_uri")
	s.api.mu.Unlock()

	back := url.Values{"code": {"the-code"}, "state": {q.Get("state")}}
	for k, v := range override {
		if len(v) == 0 {
			back.Del(k)
		} else {
			back[k] = v
		}
	}
	go func() {
		resp, err := http.Get(q.Get("redirect_uri") + "?" + back.Encode())
		if err == nil {
			resp.Body.Close()
		}
	}()
	return nil
}

func (s *session) run(args ...string) (int, string, string) {
	s.t.Helper()
	var stdout, stderr bytes.Buffer
	getenv := func(key string) string {
		if v, ok := s.env[key]; ok {
			return v
		}
		switch key {
		case envURL:
			return s.srv.URL
		case envCredentialsFile:
			return s.file
		}
		return ""
	}
	code := runWith(context.Background(), args, getenv, &stdout, &stderr, s.browser)
	return code, stdout.String(), stderr.String()
}

func (s *session) stored() credentialFile {
	s.t.Helper()
	f, err := (&credStore{path: s.file}).read()
	require.NoError(s.t, err)
	return f
}

func TestLoginSignsInAndLaterCommandsUseIt(t *testing.T) {
	s := newSession(t)
	var sawURL string
	s.browser = func(authURL string) error { sawURL = authURL; return s.approve(authURL) }

	code, out, errOut := s.run("login")
	require.Equal(t, 0, code, errOut)
	assert.Contains(t, out, "✓ signed in to "+s.srv.URL)
	assert.Contains(t, out, "user user_42, organization org_acme (admin)")

	// The browser was sent to the authorization endpoint with PKCE.
	u, err := url.Parse(sawURL)
	require.NoError(t, err)
	assert.Equal(t, "/oauth/authorize", u.Path)
	q := u.Query()
	assert.Equal(t, "code", q.Get("response_type"))
	assert.Equal(t, "client-1", q.Get("client_id"))
	assert.Equal(t, "S256", q.Get("code_challenge_method"))
	assert.Len(t, q.Get("code_challenge"), 43, "a SHA-256 challenge, base64url without padding")
	assert.NotEmpty(t, q.Get("state"))
	assert.Equal(t, loginScopes, q.Get("scope"))
	assert.True(t, strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:"), "redirect stays on loopback")
	assert.True(t, strings.HasSuffix(q.Get("redirect_uri"), "/callback"))

	// The CLI registered as a public client for exactly that redirect.
	require.Len(t, s.oauth.registrations, 1)
	reg := s.oauth.registrations[0]
	assert.Equal(t, "none", reg["token_endpoint_auth_method"])
	assert.Equal(t, []any{q.Get("redirect_uri")}, reg["redirect_uris"])

	// The sign-in is on disk, private to the user.
	saved := s.stored().Credentials[s.srv.URL]
	assert.Equal(t, "access-1", saved.AccessToken)
	assert.Equal(t, "refresh-1", saved.RefreshToken)
	assert.WithinDuration(t, time.Now().Add(time.Hour), saved.Expiry, time.Minute)
	if runtime.GOOS != "windows" {
		info, err := os.Stat(s.file)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		dir, err := os.Stat(filepath.Dir(s.file))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o700), dir.Mode().Perm())
	}

	// A later command sends the saved token.
	s.api.wantAuth = "Bearer access-1"
	code, out, errOut = s.run("ls")
	assert.Equal(t, 0, code, errOut)
	assert.Contains(t, out, "Services (1)")

	code, out, _ = s.run("whoami")
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "user user_42, organization org_acme (admin)")
}

func TestLoginAgainReusesTheRegisteredClient(t *testing.T) {
	s := newSession(t)
	code, _, errOut := s.run("login")
	require.Equal(t, 0, code, errOut)
	code, _, errOut = s.run("logout")
	require.Equal(t, 0, code, errOut)
	code, _, errOut = s.run("login")
	require.Equal(t, 0, code, errOut)

	assert.Len(t, s.oauth.registrations, 1, "one registration per machine, not one per sign-in")
	assert.Equal(t, "access-2", s.stored().Credentials[s.srv.URL].AccessToken)
}

func TestLoginFailures(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(*session)
		args     []string
		wantCode int
		wantErr  string
		wantOut  string
	}{
		{
			name: "the user denies access",
			setup: func(s *session) {
				s.browser = func(u string) error {
					return s.redirect(u, url.Values{"code": nil, "error": {"access_denied"}, "error_description": {"The user said no"}})
				}
			},
			wantCode: 1, wantErr: "sign-in was not completed: The user said no",
		},
		{
			name: "the redirect carries no code",
			setup: func(s *session) {
				s.browser = func(u string) error { return s.redirect(u, url.Values{"code": nil}) }
			},
			wantCode: 1, wantErr: "returned no authorization code",
		},
		{
			name: "a redirect with the wrong state is ignored",
			setup: func(s *session) {
				s.browser = func(u string) error { return s.redirect(u, url.Values{"state": {"forged"}}) }
			},
			args:     []string{"login", "--timeout", "300ms"},
			wantCode: 1, wantErr: "no sign-in completed within 300ms",
		},
		{
			name:     "nobody signs in",
			setup:    func(s *session) { s.browser = func(string) error { return nil } },
			args:     []string{"login", "--timeout", "50ms"},
			wantCode: 1, wantErr: "no sign-in completed within 50ms",
		},
		{
			name:     "the code exchange is rejected",
			setup:    func(s *session) { s.oauth.tokenError = "invalid_grant" },
			wantCode: 1, wantErr: "finish sign-in: invalid_grant: nope",
		},
		{
			name:     "registration is not offered",
			setup:    func(s *session) { s.oauth.noRegister = true },
			wantCode: 1, wantErr: "set WOLVEFLOW_OAUTH_CLIENT_ID",
		},
		{
			name:    "a server with no sign-in",
			setup:   func(s *session) { s.api.oauth = nil },
			wantOut: "has no sign-in",
		},
		{name: "unexpected argument", args: []string{"login", "extra"}, wantCode: 2, wantErr: "takes no arguments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newSession(t)
			if tt.setup != nil {
				tt.setup(s)
			}
			args := tt.args
			if args == nil {
				args = []string{"login"}
			}
			code, out, errOut := s.run(args...)
			assert.Equal(t, tt.wantCode, code)
			if tt.wantErr != "" {
				assert.Contains(t, errOut, tt.wantErr)
			}
			if tt.wantOut != "" {
				assert.Contains(t, out, tt.wantOut)
			}
			assert.Empty(t, s.stored().Credentials, "a failed sign-in stores no credential")
		})
	}
}

func TestLoginCannotOpenABrowser(t *testing.T) {
	s := newSession(t)
	s.browser = func(u string) error {
		_ = s.approve(u) // the user opens the printed link themselves
		return errors.New("no display")
	}
	code, out, errOut := s.run("login")
	assert.Equal(t, 0, code, errOut)
	assert.Contains(t, out, "open the link above yourself")
	assert.Contains(t, out, s.srv.URL+"/oauth/authorize?")
}

func TestLoginWithAPreRegisteredClient(t *testing.T) {
	s := newSession(t)
	s.oauth.noRegister = true
	s.oauth.knownClients["preset"] = true
	s.env[envOAuthClientID] = "preset"

	code, _, errOut := s.run("login")

	require.Equal(t, 0, code, errOut)
	assert.Empty(t, s.oauth.registrations)
	assert.Equal(t, "preset", s.stored().Credentials[s.srv.URL].ClientID)
}

func TestLoginRecoversWhenTheServerForgotTheClient(t *testing.T) {
	s := newSession(t)
	code, _, errOut := s.run("login")
	require.Equal(t, 0, code, errOut)

	s.oauth.knownClients = map[string]bool{}
	code, _, errOut = s.run("login")
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "no longer recognizes this CLI")
	assert.Empty(t, s.stored().Clients, "the stale registration is dropped")

	code, _, errOut = s.run("login")
	assert.Equal(t, 0, code, errOut)
	assert.Len(t, s.oauth.registrations, 2)
}

func TestExpiredSignInIsRefreshed(t *testing.T) {
	s := newSession(t)
	s.oauth.expiresIn = 1 // inside the refresh window straight away
	code, _, errOut := s.run("login")
	require.Equal(t, 0, code, errOut)

	s.api.wantAuth = "Bearer access-2"
	code, _, errOut = s.run("ls")
	assert.Equal(t, 0, code, errOut)
	assert.Equal(t, 1, s.oauth.refreshes)
	saved := s.stored().Credentials[s.srv.URL]
	assert.Equal(t, "access-2", saved.AccessToken, "the refreshed token is saved")
	assert.Equal(t, "refresh-2", saved.RefreshToken, "the rotated refresh token is saved")
}

func TestSignInThatCannotBeRefreshed(t *testing.T) {
	t.Run("the refresh token is rejected", func(t *testing.T) {
		s := newSession(t)
		s.oauth.expiresIn = 1
		code, _, errOut := s.run("login")
		require.Equal(t, 0, code, errOut)
		s.oauth.tokenError = "invalid_grant"

		code, _, errOut = s.run("ls")
		assert.Equal(t, 1, code)
		assert.Contains(t, errOut, "your sign-in has expired (invalid_grant: nope): run `wolveflow login`")
	})

	t.Run("the server rejects a saved token", func(t *testing.T) {
		s := newSession(t)
		code, _, errOut := s.run("login")
		require.Equal(t, 0, code, errOut)
		s.api.wantAuth = "Bearer something-else"

		code, _, errOut = s.run("ls")
		assert.Equal(t, 1, code)
		assert.Contains(t, errOut, "your sign-in was not accepted: run `wolveflow login` again")
	})
}

func TestAPIKeyTakesPrecedenceOverTheSignIn(t *testing.T) {
	s := newSession(t)
	code, _, errOut := s.run("login")
	require.Equal(t, 0, code, errOut)

	s.env[envAPIKey] = "key-123"
	s.api.wantAuth = "Bearer key-123"
	code, _, errOut = s.run("ls")
	assert.Equal(t, 0, code, errOut)
}

func TestSignInsAreKeptPerServer(t *testing.T) {
	s := newSession(t)
	code, _, errOut := s.run("login")
	require.Equal(t, 0, code, errOut)

	other, otherSrv := newFakeAPI(t)
	other.wantAuth = "Bearer access-1"
	s.env[envURL] = otherSrv.URL
	code, _, errOut = s.run("ls")
	assert.Equal(t, 1, code, "the token for one server is never sent to another")
	assert.Contains(t, errOut, "run `wolveflow login`")
	for _, r := range other.requests {
		assert.Empty(t, r.Body)
	}
}

func TestLogout(t *testing.T) {
	s := newSession(t)
	code, out, _ := s.run("logout")
	assert.Equal(t, 0, code)
	assert.Contains(t, out, "Not signed in")

	code, _, errOut := s.run("login")
	require.Equal(t, 0, code, errOut)
	code, out, errOut = s.run("logout")
	assert.Equal(t, 0, code, errOut)
	assert.Contains(t, out, "✓ signed out of "+s.srv.URL)
	assert.Empty(t, s.stored().Credentials)
	assert.Equal(t, []string{"refresh-1"}, s.oauth.revoked, "the refresh token is revoked on the server")

	s.api.wantAuth = "Bearer access-1"
	code, _, errOut = s.run("ls")
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "run `wolveflow login`")
}

func TestWhoami(t *testing.T) {
	t.Run("not signed in", func(t *testing.T) {
		s := newSession(t)
		code, _, errOut := s.run("whoami")
		assert.Equal(t, 1, code)
		assert.Contains(t, errOut, "run `wolveflow login`")
	})

	t.Run("local runtime", func(t *testing.T) {
		_, srv := newFakeAPI(t)
		code, out, _ := wolveflow(t, srv, nil, "whoami")
		assert.Equal(t, 0, code)
		assert.Contains(t, out, "has no accounts")
	})
}

func TestCorruptCredentialsFile(t *testing.T) {
	s := newSession(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(s.file), 0o700))
	require.NoError(t, os.WriteFile(s.file, []byte("{broken"), 0o600))

	code, _, errOut := s.run("ls")
	assert.Equal(t, 1, code)
	assert.Contains(t, errOut, "is not valid JSON")
	assert.Contains(t, errOut, "run `wolveflow login` again")
}

func TestDefaultCredStoreKeepsLegacySignIn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	dir, err := os.UserConfigDir()
	require.NoError(t, err)
	noEnv := func(string) string { return "" }

	store, err := defaultCredStore(noEnv)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "wolveflow", "credentials.json"), store.path, "new installs use the wolveflow folder")

	legacy := filepath.Join(dir, "wolve", "credentials.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(legacy), 0o700))
	require.NoError(t, os.WriteFile(legacy, []byte(`{}`), 0o600))
	store, err = defaultCredStore(noEnv)
	require.NoError(t, err)
	assert.Equal(t, legacy, store.path, "a sign-in saved by wolve keeps working")

	current := filepath.Join(dir, "wolveflow", "credentials.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(current), 0o700))
	require.NoError(t, os.WriteFile(current, []byte(`{}`), 0o600))
	store, err = defaultCredStore(noEnv)
	require.NoError(t, err)
	assert.Equal(t, current, store.path, "the wolveflow folder wins once it exists")
}
