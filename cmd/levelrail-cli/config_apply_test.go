package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

type configApplyServer struct {
	pending       bool
	refuseRestart bool
	stopped       bool
	calls         []string
}

func (s *configApplyServer) start(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		isRestart := strings.HasSuffix(path, "/restart") || strings.HasSuffix(path, "/apply-pending")
		switch {
		case strings.HasSuffix(path, "/pending-changes"):
			changes := []map[string]any{}
			if s.pending {
				changes = append(changes, map[string]any{"kind": "env", "keys": []string{"B"}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"pending": s.pending, "changes": changes})
		case isRestart:
			s.calls = append(s.calls, path[strings.LastIndex(path, "/")+1:])
			if s.refuseRestart {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"environment is protected"}`))
				return
			}
			_, _ = w.Write([]byte(`{}`))
		case strings.Contains(path, "revert"):
			_, _ = w.Write([]byte(`{"revision":3,"reverted_to":1,"changes":[{"kind":"env","field":"A"}],"pending_apply":true}`))
		case r.Method == http.MethodGet && path == "/api/v1/apps/web" && s.stopped:
			_, _ = w.Write([]byte(`{"name":"web","suspended":true}`))
		default:
			_, _ = w.Write([]byte(`{"name":"web","app":"web","env_var":"DATABASE_URL","field":"url","volumes":[]}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestRun_ConfigCommandsApply(t *testing.T) {
	commands := []struct {
		name string
		args []string
		flag []string
	}{
		{"env rename", []string{"apps", "env", "rename", "web", "A", "B"}, []string{"--apply"}},
		{"env restore", []string{"env", "restore", "web", "1", "--confirm", "web"}, []string{"--apply"}},
		{"revert", []string{"apps", "revert", "web", "--to", "1", "--yes"}, []string{"--apply"}},
		{"revert-to", []string{"apps", "revert-to", "web", "--time", "2h", "--apply"}, []string{"--restart"}},
		{"next cache", []string{"apps", "next-cache", "set", "web", "redis"}, []string{"--apply"}},
		{"database link", []string{"databases", "link", "db", "web"}, []string{"--apply"}},
		{"volume attach", []string{"apps", "volumes", "attach", "web", "--name", "data", "--path", "/data"}, []string{"--apply"}},
	}
	cases := []struct {
		name          string
		withFlag      bool
		pending       bool
		refuseRestart bool
		wantCalls     []string
		wantApplied   bool
	}{
		{name: "no flag only reports", pending: true},
		{name: "flag applies what is pending", withFlag: true, pending: true, wantCalls: []string{"apply-pending"}, wantApplied: true},
		{name: "flag restarts when pending misses the change", withFlag: true, wantCalls: []string{"restart"}, wantApplied: true},
		{name: "refused restart is a failure", withFlag: true, refuseRestart: true, wantCalls: []string{"restart"}},
	}
	for _, cmd := range commands {
		for _, tc := range cases {
			t.Run(cmd.name+"/"+tc.name, func(t *testing.T) {
				s := &configApplyServer{pending: tc.pending, refuseRestart: tc.refuseRestart}
				args := append(slices.Clone(cmd.args), "--api-url", s.start(t), "--json")
				if tc.withFlag {
					args = append(args, cmd.flag...)
				}
				var stdout, stderr bytes.Buffer
				code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
				if (code != exitOK) != tc.refuseRestart {
					t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
				}
				if !slices.Equal(s.calls, tc.wantCalls) {
					t.Errorf("restart calls = %v, want %v", s.calls, tc.wantCalls)
				}
				var out struct {
					Applied *bool `json:"applied"`
				}
				if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
					t.Fatalf("stdout is not one JSON value: %v: %q", err, stdout.String())
				}
				if out.Applied == nil || *out.Applied != tc.wantApplied {
					t.Errorf("stdout = %q, want applied %v", stdout.String(), tc.wantApplied)
				}
			})
		}
	}
}

func TestRun_ConfigCommandsApply_StoppedApp(t *testing.T) {
	for _, args := range [][]string{
		{"apps", "env", "rename", "web", "A", "B", "--apply"},
		{"env", "restore", "web", "1", "--confirm", "web", "--apply"},
		{"apps", "revert", "web", "--to", "1", "--yes", "--apply"},
		{"apps", "revert-to", "web", "--time", "2h", "--apply", "--restart"},
		{"apps", "next-cache", "set", "web", "redis", "--apply"},
		{"databases", "link", "db", "web", "--apply"},
		{"apps", "volumes", "attach", "web", "--name", "data", "--path", "/data", "--apply"},
	} {
		s := &configApplyServer{stopped: true}
		stdout, stderr := runCLIExpectOK(t, append(args, "--api-url", s.start(t)))
		if len(s.calls) != 0 {
			t.Errorf("%v restart calls = %v, want none", args, s.calls)
		}
		if !strings.Contains(stdout+stderr, "applies when it next starts") {
			t.Errorf("%v output = %q %q, want the next start note", args, stdout, stderr)
		}
	}
}

func TestRun_ConfigCommandsPrintApplyCommand(t *testing.T) {
	for pending, want := range map[bool]string{true: "apps apply web", false: "apps restart web"} {
		s := &configApplyServer{pending: pending}
		stdout, _ := runCLIExpectOK(t, []string{"apps", "env", "rename", "web", "A", "B", "--api-url", s.start(t)})
		if !strings.Contains(stdout, want) {
			t.Errorf("pending=%v stdout = %q, want %q", pending, stdout, want)
		}
	}
}

func TestRun_AppsRevertTo_RestartNeedsApply(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{"apps", "revert-to", "web", "--time", "2h", "--restart", "--api-url", "http://unused"}, &stdout, &stderr, envMap())
	if code != exitValidation {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
}

func TestRun_AppsHealthWritesSendRevision(t *testing.T) {
	for _, args := range [][]string{
		{"set", "web", "--probe", "readiness", "--path", "/healthz"},
		{"clear", "web", "--probe", "liveness"},
	} {
		for _, stale := range []bool{false, true} {
			var match string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodPut {
					match = r.Header.Get("If-Match")
					if stale {
						w.WriteHeader(http.StatusConflict)
						_, _ = w.Write([]byte(`{"error":"health config changed since you read it","code":"health_changed"}`))
						return
					}
				}
				_, _ = w.Write([]byte(`{"name":"web","revision":"rev1"}`))
			}))
			var stdout, stderr bytes.Buffer
			code := run("levelrail-cli-test", append(append([]string{"apps", "health"}, args...), "--api-url", srv.URL), &stdout, &stderr, envMap())
			srv.Close()
			if match != `"rev1"` {
				t.Errorf("%s If-Match = %q, want the revision read", args[0], match)
			}
			if (code != exitOK) != stale {
				t.Errorf("%s stale=%v exit = %d, stderr = %q", args[0], stale, code, stderr.String())
			}
		}
	}
}
