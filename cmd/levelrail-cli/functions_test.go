package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_FunctionsDeployListInvokeDelete(t *testing.T) {
	var fnSrv *httptest.Server
	var created appResource
	var sleepBody, invokeBody, invokeMethod string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/apps":
			_ = json.NewDecoder(r.Body).Decode(&created)
			created.FallbackURL = fnSrv.URL
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(created)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/auth/whoami":
			_ = json.NewEncoder(w).Encode(map[string]any{"abilities": []string{"write", "deploy"}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/sleep":
			_ = json.NewEncoder(w).Encode(map[string]any{"apps": []any{}, "idle_limits": map[string]int{"min_minutes": 5, "max_minutes": 10080, "default_minutes": 10}})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/apps/fn/sleep":
			b, _ := io.ReadAll(r.Body)
			sleepBody = string(b)
			_ = json.NewEncoder(w).Encode(map[string]any{"enabled": true, "idle_minutes": 10, "hold_requests": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/functions":
			_ = json.NewEncoder(w).Encode(map[string]any{"functions": []map[string]any{{"name": "fn", "image": "x:1", "idle_minutes": 10, "url": fnSrv.URL, "invocations": 4, "p95_ms": 120}}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps/fn/sleep":
			_ = json.NewEncoder(w).Encode(map[string]any{"enabled": true, "idle_minutes": 10, "hold_requests": true})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps/plain/sleep":
			_ = json.NewEncoder(w).Encode(map[string]any{"enabled": false})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/apps/fn":
			_ = json.NewEncoder(w).Encode(appResource{Name: "fn", FallbackURL: fnSrv.URL})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/functions/fn/route":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/apps/fn":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(api.Close)
	fnSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/done", http.StatusTemporaryRedirect)
			return
		}
		b, _ := io.ReadAll(r.Body)
		invokeMethod, invokeBody = r.Method, string(b)
		_, _ = w.Write([]byte("hello"))
	}))
	t.Cleanup(fnSrv.Close)

	call := func(args ...string) (string, int) {
		var stdout, stderr bytes.Buffer
		args = append(args, "--token", "t", "--api-url", api.URL)
		code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
		return stdout.String(), code
	}

	out, code := call("functions", "deploy", "fn", "--image", "x:1", "--port", "9000", "--idle", "15m", "--env", "A=1")
	if code != exitOK || !strings.Contains(out, "deployed") {
		t.Fatalf("deploy = %d %q", code, out)
	}
	if created.Name != "fn" || created.Port != 9000 || created.Env["A"] != "1" {
		t.Errorf("created app = %+v", created)
	}
	if sleepBody != `{"hold_requests":true,"idle_minutes":15}` {
		t.Errorf("sleep body = %s, want idle 15 with hold on", sleepBody)
	}

	if out, code := call("functions", "list"); code != exitOK || !strings.Contains(out, "fn") || strings.Contains(out, "plain") {
		t.Fatalf("list = %d %q, want only the function", code, out)
	}

	if out, code := call("functions", "invoke", "fn", "--path", "/start", "--method", "POST", "--data", "payload"); code != exitOK || out != "hello" {
		t.Fatalf("invoke = %d %q", code, out)
	}
	if invokeMethod != http.MethodPost || invokeBody != "payload" {
		t.Errorf("a 307 must replay the POST with its body, got %s %q", invokeMethod, invokeBody)
	}

	if _, code := call("functions", "delete", "fn"); code != exitOK {
		t.Fatalf("delete = %d", code)
	}
}

func TestFunctionsStarterWritesFilesAndRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	runIn := func(args ...string) int {
		var stdout, stderr bytes.Buffer
		return run("levelrail-cli-test", args, &stdout, &stderr, envMap())
	}
	if code := runIn("functions", "init", "node", dir); code != exitOK {
		t.Fatalf("init = %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "index.js")); err != nil {
		t.Fatal(err)
	}
	if code := runIn("functions", "init", "node", dir); code != exitUsage {
		t.Fatalf("second init = %d, want usage error", code)
	}
	if code := runIn("functions", "init", "ruby", dir); code != exitUsage {
		t.Fatalf("unknown runtime = %d, want usage error", code)
	}
}

func TestFunctionsDeployChecksAbilitiesAndIdleBeforeCreating(t *testing.T) {
	abilities := []string{"write"}
	var created bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/auth/whoami":
			_ = json.NewEncoder(w).Encode(map[string]any{"abilities": abilities})
		case r.URL.Path == "/api/v1/sleep":
			_ = json.NewEncoder(w).Encode(map[string]any{"apps": []any{}, "idle_limits": map[string]int{"min_minutes": 5, "max_minutes": 60, "default_minutes": 10}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/apps":
			created = true
			w.WriteHeader(http.StatusBadRequest)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(api.Close)
	deploy := func(idle string) int {
		var stdout, stderr bytes.Buffer
		args := []string{"functions", "deploy", "fn", "--image", "x:1", "--idle", idle, "--token", "t", "--api-url", api.URL}
		code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
		return code
	}
	if code := deploy("10m"); code == exitOK || created {
		t.Fatalf("a token without deploy must stop before create: code %d created %v", code, created)
	}
	abilities = []string{"write", "deploy"}
	if code := deploy("2m"); code == exitOK || created {
		t.Fatalf("idle under the server minimum must be refused before create: code %d created %v", code, created)
	}
}
