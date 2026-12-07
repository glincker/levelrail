package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func agentLoginServer(t *testing.T, answers []string) (*httptest.Server, *[]string) {
	t.Helper()
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/instance":
			_, _ = w.Write([]byte(`{"instance_id":"inst_TESTTESTTESTTEST","name":"Test","fingerprint":"aaaa-bbbb"}`))
		case "/api/v1/agents/sign-in/start":
			var b strings.Builder
			_ = json.NewEncoder(&b).Encode(r.Header.Get("Authorization"))
			bodies = append(bodies, b.String())
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"device_code":"dev-1","user_code":"BCDF-GHJK","verification_uri_complete":"http://example.invalid/agent-sign-in?code=BCDF-GHJK","expires_in":600,"interval":1}`))
		case "/api/v1/agents/sign-in/token":
			next := answers[0]
			answers = answers[1:]
			if next == "ok" {
				_, _ = w.Write([]byte(`{"agent":{"id":"agt_1","name":"coder","effective_abilities":["read"],"expires_at":"2027-01-01T00:00:00Z"},"token":"agent-secret"}`))
				return
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"` + next + `"}`))
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &bodies
}

func TestPollAgentSignIn_SlowDownThenApproved(t *testing.T) {
	srv, _ := agentLoginServer(t, []string{"authorization_pending", "slow_down", "ok"})
	var waits []time.Duration
	got, err := pollAgentSignIn(context.Background(), NewClient(srv.URL, ""),
		deviceStartResponse{DeviceCode: "dev-1", ExpiresIn: 600, Interval: 2}, func(d time.Duration) { waits = append(waits, d) })
	if err != nil || got.Token != "agent-secret" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if len(waits) != 3 || waits[2] != 4*time.Second {
		t.Errorf("waits = %v, want the interval doubled after slow_down", waits)
	}
}

func TestPollAgentSignIn_Denied(t *testing.T) {
	srv, _ := agentLoginServer(t, []string{"access_denied"})
	_, err := pollAgentSignIn(context.Background(), NewClient(srv.URL, ""), deviceStartResponse{DeviceCode: "dev-1", ExpiresIn: 600, Interval: 1}, func(time.Duration) {})
	if err == nil || !strings.Contains(err.Error(), "denied") {
		t.Errorf("err = %v", err)
	}
}

func TestRun_AgentsLogin_SavesOwnProfile(t *testing.T) {
	srv, bodies := agentLoginServer(t, []string{"ok"})
	home := t.TempDir()
	t.Setenv("HOME", home)
	var stdout, stderr strings.Builder
	code := runAgents("levelrail-cli-test", []string{"login", "--name", "Code Bot", "--client", "codex", "--api-url", srv.URL, "--json"}, &stdout, &stderr, envMap())
	if code != exitOK {
		t.Fatalf("exit = %d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	first, _, _ := strings.Cut(stdout.String(), "\n")
	var pending agentLoginPendingLine
	if err := json.Unmarshal([]byte(first), &pending); err != nil || pending.Event != "agent_sign_in_pending" || pending.UserCode != "BCDF-GHJK" {
		t.Errorf("pending line = %q (%v)", first, err)
	}
	if strings.Contains(stdout.String(), "agent-secret") || strings.Contains(stderr.String(), "agent-secret") {
		t.Errorf("token printed without --print-token")
	}
	if len(*bodies) != 1 || (*bodies)[0] != "\"\"\n" {
		t.Errorf("start sent a credential: %v", *bodies)
	}
	creds, err := readCredentialsFile("levelrail-cli-test", "agent-code-bot")
	if err != nil || creds.Token != "agent-secret" {
		t.Fatalf("saved = %+v, %v", creds, err)
	}
	dir, err := configDir("levelrail-cli-test")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, credentialsFileName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("credentials file mode = %v, %v", info, err)
	}
}
