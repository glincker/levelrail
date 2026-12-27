package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type sandboxServer struct {
	status  string
	list    string
	deleted []string
}

func (s *sandboxServer) start(t *testing.T) string {
	t.Helper()
	old := sandboxPollInterval
	sandboxPollInterval = time.Millisecond
	t.Cleanup(func() { sandboxPollInterval = old })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		id := strings.TrimPrefix(r.URL.Path, "/api/v1/sandboxes/")
		switch {
		case r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":"sbx_1","name":"try","status":"building","apps":["web-try"]}`))
		case r.URL.Path == "/api/v1/sandboxes":
			_, _ = w.Write([]byte(s.list))
		case !strings.HasPrefix(id, "sbx_"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		case r.Method == http.MethodDelete:
			s.deleted = append(s.deleted, id)
			w.WriteHeader(http.StatusNoContent)
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "name": "try", "status": s.status, "apps": []string{"web-try"}})
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func runSandboxCLI(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", append([]string{"sandboxes"}, args...), &stdout, &stderr, envMap())
	return code, stdout.String(), stderr.String()
}

func TestSandboxTTLFlag(t *testing.T) {
	for in, want := range map[string]int{"7200": 7200, "2h": 7200, "90m": 5400, "0": 0, "-5": 0, "500ms": 0, "-1h": 0, "soon": 0} {
		got := 0
		err := sandboxTTLFlag{&got}.Set(in)
		if got != want || (err == nil) != (want > 0) {
			t.Errorf("Set(%q) = %d, %v, want %d", in, got, err, want)
		}
	}
}

func TestSandboxCreateWait(t *testing.T) {
	for _, tc := range []struct {
		status, timeout string
		want            int
	}{
		{"ready", "5s", exitOK},
		{"failed", "5s", exitDeployFailed},
		{"expired", "5s", exitDeployFailed},
		{"building", "30ms", exitDeployTimeout},
	} {
		t.Run(tc.status, func(t *testing.T) {
			url := (&sandboxServer{status: tc.status}).start(t)
			code, stdout, stderr := runSandboxCLI("create", "--app", "web", "--ref", "main", "--wait", "--timeout", tc.timeout, "--json", "--api-url", url)
			if code != tc.want {
				t.Fatalf("exit = %d, want %d (stderr=%q)", code, tc.want, stderr)
			}
			if strings.Count(stdout, `"id"`) != 1 {
				t.Errorf("stdout = %q, want one document", stdout)
			}
			if hint := strings.Contains(stderr, "apps deploys list web-try"); hint != (tc.status == "failed") {
				t.Errorf("stderr = %q, hint = %v", stderr, hint)
			}
		})
	}
}

func TestSandboxRemoveByName(t *testing.T) {
	for _, tc := range []struct {
		name, ref, list string
		want            int
		deleted         string
	}{
		{"unique name", "try", `[{"id":"sbx_1","name":"try"},{"id":"sbx_2","name":"try-two"}]`, exitOK, "sbx_1"},
		{"by id", "sbx_9", `[]`, exitOK, "sbx_9"},
		{"ambiguous", "try", `[{"id":"sbx_1","name":"try"},{"id":"sbx_2","name":"try"}]`, exitValidation, ""},
		{"partial", "tr", `[{"id":"sbx_1","name":"try"}]`, -1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &sandboxServer{status: "ready", list: tc.list}
			url := s.start(t)
			code, _, stderr := runSandboxCLI("rm", tc.ref, "--api-url", url)
			if tc.want >= 0 && code != tc.want || tc.want < 0 && code == exitOK {
				t.Fatalf("exit = %d (stderr=%q)", code, stderr)
			}
			if got := strings.Join(s.deleted, ","); got != tc.deleted {
				t.Errorf("deleted = %q, want %q", got, tc.deleted)
			}
			if tc.name == "ambiguous" && !strings.Contains(stderr, "sbx_1, sbx_2") {
				t.Errorf("stderr = %q, want both ids", stderr)
			}
		})
	}
}

func TestSandboxListColumns(t *testing.T) {
	s := &sandboxServer{list: `[{"id":"sbx_1","name":"try","expires_at":"2000-01-01T00:00:00Z","urls":["https://a.example.com","https://b.example.com"]}]`}
	url := s.start(t)
	code, stdout, stderr := runSandboxCLI("list", "--api-url", url)
	if code != exitOK {
		t.Fatalf("exit = %d (stderr=%q)", code, stderr)
	}
	for _, want := range []string{"URL", "expired", "https://a.example.com +1"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want %q", stdout, want)
		}
	}
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	if got := sandboxTimeLeft("2030-01-01T02:10:00Z", now); got != "2h10m left" {
		t.Errorf("time left = %q", got)
	}
}
