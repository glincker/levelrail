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
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/functions/fn/route":
			_, _ = io.WriteString(w, `{"routes":[]}`)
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

func TestFunctionsDeployChecksIdleBeforeCreating(t *testing.T) {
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
	abilities = []string{"write", "deploy"}
	if code := deploy("2m"); code == exitOK || created {
		t.Fatalf("idle under the server minimum must be refused before create: code %d created %v", code, created)
	}
}

func TestRun_FunctionsDeleteWarnsWhenTheRouteStays(t *testing.T) {
	for _, tc := range []struct {
		name        string
		routeStatus int
		wantWarning bool
	}{
		{name: "removal failed", routeStatus: http.StatusInternalServerError, wantWarning: true},
		{name: "nothing to remove", routeStatus: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/functions/fn/route" {
					w.WriteHeader(tc.routeStatus)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(api.Close)

			var stdout, stderr bytes.Buffer
			code := run("levelrail-cli-test", []string{"functions", "delete", "fn", "--token", "t", "--api-url", api.URL}, &stdout, &stderr, envMap())
			if code != exitOK || !strings.Contains(stdout.String(), "deleted") {
				t.Fatalf("delete = %d %q %q", code, stdout.String(), stderr.String())
			}
			warned := strings.Contains(stderr.String(), "levelrail-cli-test domains forwarders remove")
			if warned != tc.wantWarning {
				t.Errorf("warning = %v, want %v: %q", warned, tc.wantWarning, stderr.String())
			}
		})
	}
}

func TestRun_FunctionsDeleteNamesTheRoutesAnUndoLeavesOut(t *testing.T) {
	for name, tc := range map[string]struct {
		deleteStatus int
		want         bool
	}{
		"removed":        {http.StatusNoContent, true},
		"removal failed": {http.StatusInternalServerError, false},
	} {
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet:
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"routes":[{"domain":"api.example.com","path":"/hi"}]}`)
			case r.URL.Path == "/api/v1/functions/fn/route":
				w.WriteHeader(tc.deleteStatus)
			default:
				w.WriteHeader(http.StatusNoContent)
			}
		}))
		var stdout, stderr bytes.Buffer
		code := run("levelrail-cli-test", []string{"functions", "delete", "fn", "--token", "t", "--api-url", api.URL}, &stdout, &stderr, envMap())
		api.Close()
		got := strings.Contains(stderr.String(), "removed route: api.example.com/hi") && strings.Contains(stderr.String(), "undo of this delete does not bring routes back")
		if code != exitOK || got != tc.want {
			t.Errorf("%s: delete = %d, routes named = %v, want %v: %q", name, code, got, tc.want, stderr.String())
		}
	}
}

func TestRun_FunctionsDeleteKeepsRoutesUntilTheAppIsGone(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantCode int
		want     []string
	}{
		{name: "parked", status: http.StatusAccepted, body: `{"pending_approval":{"id":"ap1"}}`, wantCode: exitAPIError, want: []string{"app"}},
		{name: "refused", status: http.StatusForbidden, body: `{"error":"protected"}`, wantCode: -1, want: []string{"app"}},
		{name: "deleted", status: http.StatusNoContent, wantCode: exitOK, want: []string{"app", "route"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodDelete {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if r.URL.Path == "/api/v1/functions/fn/route" {
					calls = append(calls, "route")
					w.WriteHeader(http.StatusNoContent)
					return
				}
				calls = append(calls, "app")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(api.Close)

			var stdout, stderr bytes.Buffer
			code := run("levelrail-cli-test", []string{"functions", "delete", "fn", "--token", "t", "--api-url", api.URL}, &stdout, &stderr, envMap())
			if tc.wantCode >= 0 && code != tc.wantCode || tc.wantCode < 0 && code == exitOK {
				t.Fatalf("delete = %d %q %q", code, stdout.String(), stderr.String())
			}
			if strings.Join(calls, ",") != strings.Join(tc.want, ",") {
				t.Errorf("calls = %v, want %v", calls, tc.want)
			}
			if tc.name == "parked" && !strings.Contains(stdout.String(), "waits for approval ap1") {
				t.Errorf("parked delete not reported: %q", stdout.String())
			}
		})
	}
}

func TestRun_FunctionsDeleteJSONIsParseable(t *testing.T) {
	for name, pending := range map[string]bool{"removed": false, "teardown pending": true} {
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if pending && r.Method == http.MethodDelete && r.URL.Path != "/api/v1/functions/fn/route" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusAccepted)
				_, _ = io.WriteString(w, `{"status":"teardown_pending","error":"node offline"}`)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		var stdout, stderr bytes.Buffer
		code := run("levelrail-cli-test", []string{"functions", "delete", "fn", "--json", "--token", "t", "--api-url", api.URL}, &stdout, &stderr, envMap())
		api.Close()
		var got struct {
			Deleted bool `json:"deleted"`
			Pending bool `json:"teardown_pending"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || code != exitOK || !got.Deleted || got.Pending != pending {
			t.Errorf("%s: delete = %d %q %q (%v)", name, code, stdout.String(), stderr.String(), err)
		}
	}
}
