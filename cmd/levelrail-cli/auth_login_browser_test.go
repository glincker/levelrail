package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// browserServer approves every device sign-in at once and records the tokens asked to end themselves.
type browserServer struct {
	srv       *httptest.Server
	link      string // approval link, "" for one on this server
	endStatus int
	ended     []string
}

func newBrowserServer(t *testing.T) *browserServer {
	t.Helper()
	bs := &browserServer{endStatus: http.StatusNoContent}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(apiclient.InstanceInfo{InstanceID: "inst-1", Name: "test", Fingerprint: "fp-1"})
	})
	mux.HandleFunc("POST /api/v1/auth/device/start", func(w http.ResponseWriter, _ *http.Request) {
		link := bs.link
		if link == "" {
			link = bs.srv.URL + "/settings/cli-access"
		}
		_ = json.NewEncoder(w).Encode(deviceStartResponse{DeviceCode: "d", UserCode: "AAAA-1111", VerificationURI: link, ExpiresIn: 600, Interval: 1})
	})
	mux.HandleFunc("POST /api/v1/auth/device/token", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(deviceTokenResponse{ID: "tok_new", Name: "cli login", Token: "new-token"})
	})
	mux.HandleFunc("POST /api/v1/auth/cli-pairing/redeem", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"token":"new-token","token_id":"tok_new","username":"admin","expires_at":"2027-01-01T00:00:00Z"}`))
	})
	mux.HandleFunc("GET /api/v1/auth/whoami", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "token", "name": "admin"})
	})
	mux.HandleFunc("DELETE /api/v1/auth/tokens/self", func(w http.ResponseWriter, r *http.Request) {
		bs.ended = append(bs.ended, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		w.WriteHeader(bs.endStatus)
	})
	bs.srv = httptest.NewServer(mux)
	t.Cleanup(bs.srv.Close)

	setTestHome(t, t.TempDir())
	t.Chdir(t.TempDir())
	oldTerminal, oldSleep, oldOpen := loginAtTerminal, devicePollSleep, openBrowserFunc
	t.Cleanup(func() { loginAtTerminal, devicePollSleep, openBrowserFunc = oldTerminal, oldSleep, oldOpen })
	loginAtTerminal = func(io.Reader) bool { return true }
	devicePollSleep = func(time.Duration) {}
	openBrowserFunc = func(context.Context, string) error { return nil }
	return bs
}

func saveCreds(t *testing.T, prog, profile string, c credentials) {
	t.Helper()
	if err := writeCredentialsFile(prog, profile, c); err != nil {
		t.Fatal(err)
	}
}

func TestBrowserLogin_OpensOnlyALinkOnTheLoginServer(t *testing.T) {
	cases := []struct {
		name, link string
		wantOpen   bool
	}{
		{"same server", "", true},
		{"another host", "https://other.example.com/settings/cli-access", false},
		{"another scheme", "file:///settings/cli-access", false},
		{"no host", "/settings/cli-access", false},
		{"control characters", "https://other.example.com/\x1b[2J\u009bcli", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bs := newBrowserServer(t)
			bs.link = tc.link
			opened := ""
			openBrowserFunc = func(_ context.Context, u string) error { opened = u; return nil }
			var out, errb bytes.Buffer
			if code := run("lr-test-link", []string{"login", bs.srv.URL, "--open"}, &out, &errb, envMap()); code != exitOK {
				t.Fatalf("exit %d: %s", code, errb.String())
			}
			if (opened != "") != tc.wantOpen {
				t.Errorf("opened %q, want open=%v", opened, tc.wantOpen)
			}
			if !strings.Contains(errb.String(), "/settings/cli-access") && !strings.Contains(errb.String(), "other.example.com") {
				t.Errorf("link not printed: %q", errb.String())
			}
			if strings.ContainsAny(errb.String(), "\x1b\u009b") {
				t.Errorf("control characters printed: %q", errb.String())
			}
		})
	}
}

func TestBrowserLogin_KeepsLoginsOfOtherServers(t *testing.T) {
	bs := newBrowserServer(t)
	const prog = "lr-test-keep"
	saveCreds(t, prog, defaultProfile, credentials{APIURL: "https://a.example.com", Token: "keep-a"})
	saveCreds(t, prog, "127.0.0.1", credentials{APIURL: "https://b.example.com", Token: "keep-b"})
	var out, errb bytes.Buffer
	if code := run(prog, []string{"login", bs.srv.URL}, &out, &errb, envMap()); code != exitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	for profile, want := range map[string]string{defaultProfile: "keep-a", "127.0.0.1": "keep-b", "127.0.0.1-2": "new-token"} {
		if c, _ := readCredentialsFile(prog, profile); c.Token != want {
			t.Errorf("profile %s token = %q, want %q", profile, c.Token, want)
		}
	}
}

func TestBrowserLogin_DefaultProfileSwitchesOnlyOnAPlainNewLogin(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		env         map[string]string
		repo, reuse bool
		want        string
	}{
		{name: "new login", want: "127.0.0.1"},
		{name: "named by flag", args: []string{"--profile", "lab"}, want: ""},
		{name: "named by env", env: map[string]string{envProfile: "lab"}, want: ""},
		{name: "named by repo", repo: true, want: ""},
		{name: "reused login", reuse: true, want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bs := newBrowserServer(t)
			const prog = "lr-test-switch"
			saveCreds(t, prog, defaultProfile, credentials{APIURL: "https://a.example.com", Token: "keep-a", InstanceID: "inst-a", Fingerprint: "fp-a"})
			if tc.reuse {
				saveCreds(t, prog, "127.0.0.1", credentials{APIURL: bs.srv.URL, Token: "live", InstanceID: "inst-1", Fingerprint: "fp-1"})
			}
			if tc.repo {
				if err := os.Mkdir(".levelrail", 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.FromSlash(apiclient.RepoPointerPath), []byte("profile=lab\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var out, errb bytes.Buffer
			if code := run(prog, append([]string{"login", bs.srv.URL}, tc.args...), &out, &errb, envOf(tc.env)); code != exitOK {
				t.Fatalf("exit %d: %s", code, errb.String())
			}
			if tc.reuse != strings.Contains(out.String(), "already signed in") {
				t.Errorf("reuse = %v, out %q", tc.reuse, out.String())
			}
			if got := readCurrentContext(prog); got != tc.want {
				t.Errorf("default profile = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestForcedLogin_EndsTheTokenItReplaces(t *testing.T) {
	pinned := credentials{Token: "old-token", InstanceID: "inst-1", Fingerprint: "fp-1"}
	cases := []struct {
		name, warn string
		args       []string
		env        map[string]string
		old        credentials
		elsewhere  bool
		status     int
		ended      int
	}{
		{name: "browser", args: []string{"--force"}, old: pinned, ended: 1},
		{name: "pairing code", args: []string{"--force", "--code", "ABCD-1234"}, old: pinned, ended: 1},
		{name: "already ended", args: []string{"--force"}, old: pinned, status: http.StatusUnauthorized, ended: 1},
		{name: "server refuses", args: []string{"--force"}, old: pinned, status: http.StatusInternalServerError, ended: 1, warn: "still active"},
		{name: "same token in the environment", args: []string{"--force"}, env: map[string]string{envAPIToken: "old-token"}, old: pinned, warn: "still active"},
		{name: "another server answers now", args: []string{"--reauth"}, old: credentials{Token: "old-token", InstanceID: "inst-0", Fingerprint: "fp-0"}, warn: "still active"},
		{name: "saved for another address", args: []string{"--force", "--profile", defaultProfile}, old: credentials{Token: "old-token"}, elsewhere: true, warn: "still active"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bs := newBrowserServer(t)
			if tc.status != 0 {
				bs.endStatus = tc.status
			}
			const prog = "lr-test-replace"
			tc.old.APIURL = bs.srv.URL
			if tc.elsewhere {
				tc.old.APIURL = "https://a.example.com"
			}
			saveCreds(t, prog, defaultProfile, tc.old)
			var out, errb bytes.Buffer
			if code := run(prog, append([]string{"login", bs.srv.URL}, tc.args...), &out, &errb, envOf(tc.env)); code != exitOK {
				t.Fatalf("exit %d: %s", code, errb.String())
			}
			if len(bs.ended) != tc.ended || (tc.ended == 1 && bs.ended[0] != "old-token") {
				t.Errorf("ended %v, want %d calls with the old token", bs.ended, tc.ended)
			}
			if got := strings.Contains(errb.String(), "still active"); got != (tc.warn != "") {
				t.Errorf("warned = %v, stderr %q", got, errb.String())
			}
			if c, _ := readCredentialsFile(prog, defaultProfile); c.Token != "new-token" {
				t.Errorf("saved token = %q, want the new one", c.Token)
			}
		})
	}
}

func TestSetup_ChecksTheAddressBeforeSignIn(t *testing.T) {
	setTestHome(t, t.TempDir())
	t.Chdir(t.TempDir())
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	var out, errb bytes.Buffer
	env := envOf(map[string]string{envLoginUsername: "admin"})
	if code := runSetupFlow("lr-test-setup", []string{"--api-url", srv.URL}, &out, &errb, env, strings.NewReader("pw\n"), false, false); code == exitOK {
		t.Fatal("setup accepted an address that is not a Levelrail server")
	}
	if !strings.Contains(errb.String(), "does not answer as a Levelrail server") || strings.Join(paths, " ") != "/api/v1/instance" {
		t.Errorf("requests %v, stderr %q", paths, errb.String())
	}
}
