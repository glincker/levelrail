package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

type runDBServer struct {
	mu      sync.Mutex
	tunnels []string
	reveals []string
	envKind string
	denied  bool
	// hidden is the environment id the database reports while /environments lists only e1.
	hidden string
	// appEnv overrides the environment id of the app.
	appEnv string
	// secretDB is a database only a secret variable names.
	secretDB string
	exports  int
}

func (s *runDBServer) opened() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.tunnels...)
}

func (s *runDBServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	bound := []map[string]any{
		{"key": "DATABASE_URL", "source": "database", "source_name": "main", "field": "url", "masked": true},
		{"key": "DB_HOST", "source": "database", "source_name": "main", "field": "host", "value": "db-main"},
		{"key": "DB_USER", "source": "database", "source_name": "main", "field": "username", "value": "main"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v1")
		reply := func(v any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		}
		if db, ok := strings.CutSuffix(strings.TrimPrefix(path, "/databases/"), "/tunnel"); ok {
			if s.denied {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"token lacks the required ability (needs root)"}`))
				return
			}
			s.mu.Lock()
			s.tunnels = append(s.tunnels, db)
			s.mu.Unlock()
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			c := websocket.NetConn(r.Context(), ws, websocket.MessageBinary)
			_, _ = io.Copy(c, c)
			return
		}
		switch path {
		case "/apps/web":
			appEnv := s.appEnv
			if appEnv == "" {
				appEnv = "e1"
			}
			reply(map[string]any{"name": "web", "environment_id": appEnv, "env": map[string]string{
				"ENVRUN_HELPER": "1", "DB_PORT": "5432", "CACHE": "redis://db-cache:6379/0", "SITE": "https://example.com"}})
		case "/apps/web/secrets":
			reply([]any{})
		case "/apps/web/env/bound":
			reply(bound)
		case "/databases/main/network", "/databases/cache/network", "/databases/main-dev/network", "/databases/other/network":
			env := "e1"
			if s.hidden != "" {
				env = s.hidden
			}
			reply(map[string]any{"scope": map[string]string{"environment_id": env}})
		case "/apps/web/env/export":
			s.mu.Lock()
			s.exports++
			s.mu.Unlock()
			if s.secretDB != "" {
				_, _ = w.Write([]byte("LEGACY_URL=postgres://u:p@db-" + s.secretDB + ":5432/x\n"))
			}
			_, _ = w.Write([]byte("ENVRUN_HELPER=1\nDB_PORT=5432\nDB_HOST=db-main\nDATABASE_URL=\"postgres://main:" + runSecretValue + "@db-main:5432/main\"\n"))
		case "/databases":
			if r.URL.Query().Get("environment") != "" {
				reply([]map[string]any{{"name": "main", "engine": "postgres"}})
				return
			}
			reply([]map[string]any{{"name": "main", "engine": "postgres"}, {"name": "cache", "engine": "redis"}, {"name": "main-dev", "engine": "postgres"}, {"name": "other", "engine": "postgres"}})
		case "/environments":
			reply([]map[string]any{{"id": "e1", "name": "live", "kind": s.envKind}})
		case "/databases/main/branches/main-dev":
			reply(map[string]any{"name": "main-dev", "parent": "main", "root": "main", "state": "ready"})
		case "/databases/main-dev/credentials/reveal":
			s.mu.Lock()
			s.reveals = append(s.reveals, "main-dev")
			s.mu.Unlock()
			reply(map[string]string{"database": "main-dev", "engine": "postgres", "password": "branch-fake-value"})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"branch not found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func runWithDatabases(t *testing.T, s *runDBServer, secrets bool, flags ...string) (int, string, string) {
	t.Helper()
	envRunSetup(t, nil)
	if secrets {
		if err := writeSetting("lrtest", settingEnvRunAllowSecrets, "true"); err != nil {
			t.Fatal(err)
		}
		prev := promptHidden
		promptHidden = func(io.Writer, string) (string, error) { return "typed-fake-password", nil }
		t.Cleanup(func() { promptHidden = prev })
		flags = append(flags, "--include-secrets")
	}
	return runEnvRunCLI(t, s.start(t), flags)
}

func childVar(out, key string) string {
	m := regexp.MustCompile(`(?m)^ENV ` + key + `=(.*)$`).FindStringSubmatch(out)
	if m == nil {
		return ""
	}
	return m[1]
}

func TestEnvRunWithDatabases_PlainOnly(t *testing.T) {
	s := &runDBServer{envKind: "dev"}
	code, out, errs := runWithDatabases(t, s, false, "--with-databases")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	port := childVar(out, "DB_PORT")
	if childVar(out, "DB_HOST") != "127.0.0.1" || port == "" || port == "5432" || childVar(out, "DB_USER") != "main" {
		t.Errorf("host, port or user not set for the local port:\n%s", out)
	}
	if !strings.HasPrefix(childVar(out, "CACHE"), "redis://127.0.0.1:") || childVar(out, "SITE") != "https://example.com" {
		t.Errorf("a hand written address was not handled:\n%s", out)
	}
	if strings.Contains(out, "DATABASE_URL") || !strings.Contains(errs, "withheld, add --include-secrets to pass: DATABASE_URL") {
		t.Errorf("the secret URL must be withheld and named: %s", errs)
	}
	if got := strings.Join(s.opened(), " "); got != "cache main" {
		t.Errorf("tunnels = %q, want only the databases the app uses", got)
	}
	if c, err := net.Dial("tcp", "127.0.0.1:"+port); err == nil {
		_ = c.Close()
		t.Error("the local port is still open after the command ended")
	}
}

func TestEnvRunWithDatabases_SecretsReachOnlyTheChild(t *testing.T) {
	s := &runDBServer{envKind: "dev"}
	code, out, errs := runWithDatabases(t, s, true, "--with-databases")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	want := "postgres://main:" + runSecretValue + "@127.0.0.1:" + childVar(out, "DB_PORT") + "/main"
	if got := childVar(out, "DATABASE_URL"); got != want {
		t.Errorf("DATABASE_URL = %q, want %q", got, want)
	}
	if strings.Contains(errs, runSecretValue) || strings.Contains(out, "ARGV-LEAK") {
		t.Error("a secret value left the child environment")
	}
}

func TestEnvRunWithDatabases_Branch(t *testing.T) {
	s := &runDBServer{envKind: "production"}
	code, out, errs := runWithDatabases(t, s, true, "--branch", "main-dev", "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if got := childVar(out, "DATABASE_URL"); !strings.HasPrefix(got, "postgres://main-dev:branch-fake-value@127.0.0.1:") || !strings.HasSuffix(got, "/main-dev") {
		t.Errorf("DATABASE_URL = %q", got)
	}
	if strings.Contains(strings.Join(s.opened(), " ")+" ", "main ") || strings.Contains(errs, "branch-fake-value") {
		t.Errorf("the original database was opened or the password was printed: %v", s.opened())
	}
}

func TestEnvRunWithDatabases_Refusals(t *testing.T) {
	cases := []struct {
		name  string
		srv   *runDBServer
		flags []string
		want  string
	}{
		{"production without an answer", &runDBServer{envKind: "production"}, []string{"--with-databases"}, "--yes"},
		{"unknown branch", &runDBServer{envKind: "dev"}, []string{"--branch", "nope"}, "no database of this app has a branch"},
		{"tunnel refused by the server", &runDBServer{envKind: "dev", denied: true}, []string{"--with-databases"}, "403"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, out, errs := runWithDatabases(t, c.srv, false, c.flags...)
			if code == 0 || strings.Contains(out, "ENV ") || !strings.Contains(errs, c.want) {
				t.Fatalf("exit %d, the command must not start; stderr: %s", code, errs)
			}
			if len(c.srv.opened()) != 0 {
				t.Errorf("tunnels opened: %v", c.srv.opened())
			}
		})
	}
}

func TestEnvRunWithDatabases_AsksBeforeSecretsAndForHiddenEnvironments(t *testing.T) {
	cases := []struct {
		name string
		srv  *runDBServer
		want string
	}{
		{"production", &runDBServer{envKind: "production"}, "database main in live"},
		{"database environment not listed", &runDBServer{envKind: "dev", hidden: "e9"}, "database main in an environment you cannot see"},
		{"app environment not listed", &runDBServer{envKind: "dev", appEnv: "e9"}, "app web in an environment you cannot see"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, out, errs := runWithDatabases(t, c.srv, true, "--with-databases")
			if code == 0 || strings.Contains(out, "ENV ") || !strings.Contains(errs, c.want) || !strings.Contains(errs, "--yes") {
				t.Fatalf("exit %d, want a refusal naming %q; stderr: %s", code, c.want, errs)
			}
			if c.srv.exports != 0 || len(c.srv.opened()) != 0 {
				t.Errorf("exports = %d, tunnels = %v before the question was answered", c.srv.exports, c.srv.opened())
			}
		})
	}
}

func TestEnvRunWithDatabases_SecretOnlyDatabaseIsStillFound(t *testing.T) {
	s := &runDBServer{envKind: "dev", secretDB: "other"}
	code, out, errs := runWithDatabases(t, s, true, "--with-databases")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if !strings.HasPrefix(childVar(out, "LEGACY_URL"), "postgres://u:p@127.0.0.1:") || !strings.Contains(strings.Join(s.opened(), " "), "other") {
		t.Errorf("a database named only by a secret was not opened: %v", s.opened())
	}
}

func TestEnvRunWithDatabases_RootRefusalNamesDatabasesAndWayOut(t *testing.T) {
	code, out, errs := runWithDatabases(t, &runDBServer{envKind: "dev", denied: true}, false, "--with-databases")
	if code != exitAPIError || strings.Contains(out, "ENV ") {
		t.Fatalf("exit %d, want %d and no command: %s", code, exitAPIError, errs)
	}
	for _, want := range []string{"local port to: cache, main.", "leave out --with-databases", "needs root", "root token"} {
		if !strings.Contains(errs, want) {
			t.Errorf("stderr misses %q: %s", want, errs)
		}
	}
	if strings.Contains(errs, `{"error"`) {
		t.Errorf("stderr shows the raw response: %s", errs)
	}
}
