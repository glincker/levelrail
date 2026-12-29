package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Enforces the session cookie on token creation, as the real router does.
func fakeControlPlane(t *testing.T, wantAbilities []string) *httptest.Server {
	t.Helper()
	const cookieName = "session_token"
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var req loginRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode login request: %v", err)
		}
		if req.Username != "admin" || req.Password != "correct-horse" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid credentials"}`))
			return
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "sess-abc", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}) //nolint:gosec // deliberately not Secure: this fake models the login-then-mint-token happy path over httptest.NewServer's own plain-http listener; the real server's cookie is Secure (auth.go's handleLogin), and TestRun_AuthWhoami_RealServer401/authclient.go's own doc comment cover the plain-http consequence of that separately
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(loginResponse{Username: req.Username})
	})
	mux.HandleFunc("GET /api/v1/auth/my-access", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"abilities":["root"]}`))
	})
	mux.HandleFunc("POST /api/v1/auth/tokens", func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil || c.Value != "sess-abc" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"authentication required"}`))
			return
		}
		var req createTokenRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode create token request: %v", err)
		}
		if wantAbilities != nil {
			if len(req.Abilities) != len(wantAbilities) {
				t.Errorf("abilities = %v, want %v", req.Abilities, wantAbilities)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(createTokenResponse{
			tokenResource: tokenResource{ID: "tok_1", Name: req.Name, Abilities: req.Abilities},
			Token:         "plaintext-token-value",
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// The session cookie from login must carry into token creation, then the token is persisted.
func TestRun_AuthLogin_MintsAndPersistsToken(t *testing.T) {
	srv := fakeControlPlane(t, []string{"read", "read:sensitive", "write", "write:sensitive", "deploy"})

	home := t.TempDir()
	setTestHome(t, home)
	prog := "levelrail-cli-test-auth-login"

	var stdout, stderr bytes.Buffer
	got := run(prog, []string{"auth", "login", "--username", "admin", "--password", "correct-horse", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "plaintext-token-value") {
		t.Errorf("stdout = %q, must not show the minted token without --print-token", stdout.String())
	}

	credPath := filepath.Join(home, ".config", prog, credentialsFileName)
	data, err := os.ReadFile(credPath) //nolint:gosec // test-only path built from t.TempDir()+a fixed filename, not external input
	if err != nil {
		t.Fatalf("credentials file not written: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "APP_API_TOKEN=plaintext-token-value") {
		t.Errorf("credentials file = %q, want it to contain the minted token", content)
	}
	if !strings.Contains(content, "APP_API_URL="+srv.URL) {
		t.Errorf("credentials file = %q, want it to contain the api url", content)
	}

	// And a later command resolves that persisted token automatically,
	// the entire point of "auth login" existing.
	got2 := resolveToken("", envMap(), prog, defaultProfile)
	if got2 != "plaintext-token-value" {
		t.Errorf("resolveToken() after login = %q, want the persisted token", got2)
	}
}

func TestRun_AuthLogin_JSONWritesFullTokenResource(t *testing.T) {
	srv := fakeControlPlane(t, []string{"read"})

	home := t.TempDir()
	setTestHome(t, home)

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test-auth-login-json", []string{
		"auth", "login", "--username", "admin", "--password", "correct-horse",
		"--api-url", srv.URL, "--abilities", "read", "--json", "--print-token",
	}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), `"token": "plaintext-token-value"`) {
		t.Errorf("stdout = %q, want the full created-token JSON including the raw token", stdout.String())
	}
}

func TestRun_AuthLogin_WrongPassword(t *testing.T) {
	srv := fakeControlPlane(t, nil)

	home := t.TempDir()
	setTestHome(t, home)

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test-auth-login-badpw", []string{"auth", "login", "--username", "admin", "--password", "wrong", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitAPIError {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitAPIError, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "invalid credentials") {
		t.Errorf("stderr = %q, want the server's real error message", stderr.String())
	}
}

// A right password without the second factor holds no session: stop there, save nothing, never print the pending token.
func TestRun_AuthLogin_TwoFactorStopsWithTheFix(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth/login" {
			_, _ = w.Write([]byte(`{"mfa_required":true,"mfa_token":"pending-mfa-value"}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/auth/") {
			calls = append(calls, r.URL.Path)
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	home := t.TempDir()
	setTestHome(t, home)
	prog := "levelrail-cli-test-2fa"

	var stdout, stderr bytes.Buffer
	got := run(prog, []string{"auth", "login", "--username", "admin", "--password", "correct-horse", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got == exitOK {
		t.Fatal("login must not succeed without the second factor")
	}
	out := stdout.String() + stderr.String()
	if !strings.Contains(out, "two-factor") || !strings.Contains(out, "auth login --device") || !strings.Contains(out, "--code") {
		t.Errorf("output lacks the fix: %s", out)
	}
	if strings.Contains(out, "pending-mfa-value") {
		t.Error("the pending token was printed")
	}
	if len(calls) != 0 {
		t.Errorf("calls after the login = %v, want none", calls)
	}
	if c, err := readCredentialsFile(prog, defaultProfile); err == nil && c.Token != "" {
		t.Error("credentials were saved")
	}
}

func TestRun_AuthLogin_MissingUsername(t *testing.T) {
	home := t.TempDir()
	setTestHome(t, home)

	var stdout, stderr bytes.Buffer
	// An empty stdin must surface as an error, not a hang or a blank-username login attempt.
	got := runAuthLogin("levelrail-cli-test-auth-login-nouser", []string{"--password", "x", "--api-url", "http://127.0.0.1:1"}, &stdout, &stderr, envMap(), strings.NewReader(""))
	if got == exitOK {
		t.Fatalf("exit = %d, want a failure (stdout=%q stderr=%q)", got, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "read username") {
		t.Errorf("stderr = %q, want it to report the username prompt failing", stderr.String())
	}
}

func TestRun_AuthLogin_Help(t *testing.T) {
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"auth", "login", "-h"}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d", got, exitOK)
	}
	if !strings.Contains(stderr.String(), "auth login") {
		t.Errorf("stderr = %q, want usage text", stderr.String())
	}
}

func TestRun_AuthLogin_PrintTokenShowsValue(t *testing.T) {
	srv := fakeControlPlane(t, []string{"read", "read:sensitive", "write", "write:sensitive", "deploy"})
	setTestHome(t, t.TempDir())

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test-auth-login-print", []string{"auth", "login", "--username", "admin", "--password", "correct-horse", "--api-url", srv.URL, "--print-token"}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d (stdout=%q stderr=%q)", got, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "plaintext-token-value") {
		t.Errorf("stdout = %q, want the token with --print-token", stdout.String())
	}
}

// The token arrives on stdin, is verified against the server, then saved without ever touching argv.
func TestRun_AuthLogin_WithTokenFromStdin(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/auth/whoami", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ci-token-123" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid token"}`))
			return
		}
		_, _ = w.Write([]byte(`{"kind":"token","name":"ci","abilities":["root"]}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	home := t.TempDir()
	setTestHome(t, home)
	prog := "levelrail-cli-test-auth-login-stdin"

	var stdout, stderr bytes.Buffer
	if got := runAuthLogin(prog, []string{"--with-token", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader("ci-token-123\n")); got != exitOK {
		t.Fatalf("exit = %d (stdout=%q stderr=%q)", got, stdout.String(), stderr.String())
	}
	if got := resolveToken("", envMap(), prog, defaultProfile); got != "ci-token-123" {
		t.Errorf("saved token = %q, want the one from stdin", got)
	}

	stdout.Reset()
	stderr.Reset()
	if got := runAuthLogin(prog, []string{"--token-stdin", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader("wrong\n")); got == exitOK {
		t.Errorf("a rejected token must fail, got exit %d", got)
	}
	if got := runAuthLogin(prog, []string{"--with-token", "--api-url", srv.URL}, &stdout, &stderr, envMap(), strings.NewReader("")); got == exitOK {
		t.Errorf("an empty stdin must fail")
	}
}

func TestCappedLoginAbilities(t *testing.T) {
	tests := []struct {
		name string
		held []string
		want string
	}{
		{name: "root account never gets a root token by default", held: []string{"root"}, want: "read,read:sensitive,write,write:sensitive,deploy"},
		{name: "operator gets only what it holds", held: []string{"read", "write", "deploy"}, want: "read,write,deploy"},
		{name: "viewer", held: []string{"read"}, want: "read"},
		{name: "nothing held", held: nil, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := strings.Join(cappedLoginAbilities(tt.held), ","); got != tt.want {
				t.Errorf("cappedLoginAbilities(%v) = %q, want %q", tt.held, got, tt.want)
			}
		})
	}
}

func TestNormalizeServerURL(t *testing.T) {
	for in, want := range map[string]string{
		"deploy.example.com":       "https://deploy.example.com",
		"deploy.example.com:8443/": "https://deploy.example.com:8443",
		"http://127.0.0.1:8080":    "http://127.0.0.1:8080",
	} {
		if got, err := normalizeServerURL(in); err != nil || got != want {
			t.Errorf("normalizeServerURL(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	if _, err := normalizeServerURL("ftp://x"); err == nil {
		t.Error("ftp URL accepted")
	}
}

func TestRun_AuthLogin_PositionalURLMustBeLevelrail(t *testing.T) {
	setTestHome(t, t.TempDir())
	srv := fakeControlPlane(t, nil) // serves no /api/v1/instance

	var stdout, stderr bytes.Buffer
	got := runAuthLogin("levelrail-cli-test-login-arg", []string{srv.URL, "--username", "admin", "--password", "correct-horse"}, &stdout, &stderr, envMap(), strings.NewReader(""))
	if got == exitOK || !strings.Contains(stderr.String(), "does not answer as a Levelrail server") {
		t.Fatalf("exit = %d, stderr = %q", got, stderr.String())
	}
}

func TestRun_AuthLogin_NoURLNeverGuesses(t *testing.T) {
	setTestHome(t, t.TempDir())

	dataDir := t.TempDir()
	env := func(k string) (string, bool) { return dataDir, k == envDataDir }

	var stdout, stderr bytes.Buffer
	got := runAuthLogin("levelrail-cli-test-login-nourl", nil, &stdout, &stderr, env, strings.NewReader("\n"))
	if got == exitOK || !strings.Contains(stderr.String(), "next: levelrail-cli-test-login-nourl login https://") {
		t.Fatalf("exit = %d, stderr = %q", got, stderr.String())
	}
}
