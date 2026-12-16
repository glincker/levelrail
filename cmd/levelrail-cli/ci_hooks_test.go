package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func ciServer(t *testing.T, calls *[]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*calls = append(*calls, r.Method+" "+r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/hooks/deploy/h1/good":
			_, _ = w.Write([]byte(`{"queued":true}`))
		case "/api/v1/hooks/deploy/h1/bad":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		case "/api/v1/heartbeat/tok/fail":
			w.WriteHeader(http.StatusNoContent)
		case "/api/v1/database-migrations/lint":
			_, _ = w.Write([]byte(`{"dialect":"postgres","findings":[{"kind":"lock","severity":"high","line":3,"message":"locks table","safer":"use concurrently"}],"truncated":false}`))
		case "/api/v1/preflight":
			_, _ = w.Write([]byte(`{"status":"fail","checks":[{"id":"image","name":"Image","status":"fail","reason":"missing"}]}`))
		case "/api/v1/projects/p1/supply-chain-policy":
			_, _ = w.Write([]byte(`{"project_id":"p1","policy":"warn","gate":"warn","set":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
}

func runCIHookCLI(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run("cli", args, &out, &errb, envMap())
	return code, out.String(), errb.String()
}

func TestCIHooks(t *testing.T) {
	var calls []string
	srv := ciServer(t, &calls)
	defer srv.Close()
	tmp := t.TempDir() + "/m.sql"
	if err := os.WriteFile(tmp, []byte("ALTER TABLE t ADD INDEX i (a);"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		wantCall string
	}{
		{"deploy hook ok", []string{"hook", "deploy", "h1", "good"}, exitOK, "queued", "POST /api/v1/hooks/deploy/h1/good"},
		{"deploy hook bad secret exits non-zero", []string{"hook", "deploy", "h1", "bad"}, exitAPIError, "", "POST /api/v1/hooks/deploy/h1/bad"},
		{"deploy hook missing secret", []string{"hook", "deploy", "h1"}, exitValidation, "", ""},
		{"heartbeat signal", []string{"heartbeat", "tok", "--signal", "fail"}, exitOK, "heartbeat: ok", "POST /api/v1/heartbeat/tok/fail"},
		{"lint finds risk", []string{"lint-migration", tmp}, exitCheckFailed, "locks table", "POST /api/v1/database-migrations/lint"},
		{"preflight fails", []string{"preflight", "--image", "x:1"}, preflightFailExit, "preflight: fail", "POST /api/v1/preflight"},
		{"preflight needs a target", []string{"preflight"}, exitValidation, "", ""},
		{"policy get", []string{"supply-chain", "policy", "get", "p1"}, exitOK, "warn", "GET /api/v1/projects/p1/supply-chain-policy"},
		{"policy set rejects junk", []string{"supply-chain", "policy", "set", "p1", "loud"}, exitValidation, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls = nil
			args := append(tc.args, "--api-url", srv.URL)
			if tc.args[0] != "hook" && tc.args[0] != "heartbeat" {
				args = append(args, "--token", "t")
			}
			code, out, errs := runCIHookCLI(args...)
			if code != tc.wantCode {
				t.Fatalf("exit %d want %d (out=%q err=%q)", code, tc.wantCode, out, errs)
			}
			if !strings.Contains(out, tc.wantOut) {
				t.Errorf("stdout %q lacks %q", out, tc.wantOut)
			}
			joined := strings.Join(calls, "\n")
			if tc.wantCall == "" && joined != "" {
				t.Errorf("unexpected calls: %s", joined)
			}
			if !strings.Contains(joined, tc.wantCall) {
				t.Errorf("calls %q lack %q", joined, tc.wantCall)
			}
		})
	}
}
