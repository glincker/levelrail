package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

// databaseSwitchServer holds which database each "app:VAR" points at. Restarts give an app a new container.
type databaseSwitchServer struct {
	mu       sync.Mutex
	links    map[string]string
	engine   string
	restore  string
	instance string // of "restored"
	schedule string // of "main"
	pending  map[string]bool
	broken   string // app whose deploys fail while it points at "restored"
	restarts map[string]int
	writes   []string
}

func newDatabaseSwitchServer() *databaseSwitchServer {
	return &databaseSwitchServer{
		links:  map[string]string{"api:DATABASE_URL": "main", "web:DATABASE_URL": "main", "web:OTHER_URL": "restored"},
		engine: "postgres", restore: "succeeded", instance: "i1", pending: map[string]bool{}, restarts: map[string]int{},
	}
}

func (s *databaseSwitchServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	part := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")
	kind, name, rest := part[0], part[1], strings.Join(part[2:], "/")
	if r.Method != http.MethodGet && rest != "apply-pending" {
		s.writes = append(s.writes, r.Method+" "+name+"/"+rest)
	}
	if kind == "databases" {
		switch {
		case rest == "":
			db := map[string]string{"name": name, "engine": "postgres", "version": "16", "instance_id": "i0", "backup_schedule": s.schedule}
			if name == "restored" {
				db["engine"], db["instance_id"], db["backup_schedule"] = s.engine, s.instance, ""
			}
			reply(200, db)
		case rest == "status":
			reply(200, []map[string]string{{"Type": "Ready", "Status": "True"}})
		case rest == "clone-restores" && name == "main":
			reply(200, []map[string]string{{"new_database_name": "restored", "status": s.restore}})
		case rest == "clone-restores":
			reply(200, []string{})
		case r.Method == http.MethodGet:
			links := []apiclient.DatabaseLink{}
			for _, key := range []string{"api:DATABASE_URL", "web:DATABASE_URL", "web:OTHER_URL"} {
				if app, envVar, _ := strings.Cut(key, ":"); s.links[key] == name {
					links = append(links, apiclient.DatabaseLink{App: app, EnvVar: envVar, Field: "url", Kind: "connection"})
				}
			}
			reply(200, map[string]any{"links": links})
		default:
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			key := req["app"] + ":" + req["env_var"]
			if s.links[key] != req["replaces"] {
				reply(409, map[string]string{"error": "changed"})
				return
			}
			s.links[key] = name
			reply(200, map[string]any{"env_var": req["env_var"], "database_name": name})
		}
		return
	}
	id := fmt.Sprintf("d%d", s.restarts[name])
	switch rest {
	case "":
		reply(200, map[string]string{"name": name})
	case "compose":
		reply(404, map[string]string{"error": "not found"})
	case "pending-changes":
		reply(200, map[string]any{"pending": s.pending[name], "changes": []any{}})
	case "apply-pending":
		reply(202, map[string]string{})
	case "status":
		reply(200, map[string]any{"conditions": []map[string]string{{"Type": "Ready", "Status": "True"}}})
	case "restart":
		s.restarts[name]++
		reply(200, map[string]string{"name": name})
	case "deploys/latest", "deploys/" + id:
		outcome := "healthy"
		if name == s.broken && s.links[name+":DATABASE_URL"] == "restored" {
			outcome = "failed"
		}
		reply(200, map[string]string{"id": id, "outcome": outcome})
	case "containers":
		reply(200, []map[string]string{{"name": name + "-" + id, "state": "running"}})
	default:
		reply(404, map[string]string{"error": "not found"})
	}
}

func runDatabaseSwitchCLI(t *testing.T, s *databaseSwitchServer, args ...string) (code int, plan databaseSwitchPlan, stderr string) {
	t.Helper()
	srv := httptest.NewServer(s)
	defer srv.Close()
	var out, errOut bytes.Buffer
	code = run("levelrail-cli-test", append([]string{"databases", "switch", "main", "restored", "--json", "--api-url", srv.URL}, args...), &out, &errOut, envMap())
	_ = json.Unmarshal(out.Bytes(), &plan)
	return code, plan, errOut.String()
}

func TestDatabasesSwitchMovesAppsAndPrintsTheWayBack(t *testing.T) {
	s := newDatabaseSwitchServer()
	code, plan, stderr := runDatabaseSwitchCLI(t, s, "--dry-run")
	if code != exitOK || plan.PlanID == "" || len(plan.Apps) != 2 || len(s.writes) != 0 {
		t.Fatalf("dry run: exit = %d, plan = %+v, writes = %v, stderr = %s", code, plan, s.writes, stderr)
	}
	code, plan, stderr = runDatabaseSwitchCLI(t, s, "--confirm", "restored", "--plan", plan.PlanID, "--profile", "my lab", "--token", "tok-hidden")
	if code != exitOK || s.links["api:DATABASE_URL"] != "restored" || s.links["web:DATABASE_URL"] != "restored" {
		t.Fatalf("exit = %d, links = %v, stderr = %s", code, s.links, stderr)
	}
	if plan.Apps[0].State != switchStateMoved || s.restarts["api"] != 1 || s.restarts["web"] != 1 {
		t.Errorf("result = %+v, restarts = %v", plan.Apps, s.restarts)
	}
	// OTHER_URL was on the restored database before, so going back must not name it.
	want := "levelrail-cli-test databases switch restored main --app api:DATABASE_URL --app web:DATABASE_URL"
	rest, ok := strings.CutPrefix(plan.GoBack, want+" --api-url http://127.0.0.1:")
	if !ok || !strings.HasSuffix(rest, " --profile 'my lab'") || strings.Contains(plan.GoBack+stderr, "tok-hidden") {
		t.Errorf("go back = %q, want %q plus the server flags and no token", plan.GoBack, want)
	}
	if got := goBackFlags("https://user:pw@lab.example.com", ""); !slices.Equal(got, []string{"--api-url", "https://lab.example.com"}) {
		t.Errorf("server flags = %q, want the URL without its credentials", got)
	}
}

func TestDatabasesSwitchRefusals(t *testing.T) {
	tests := map[string]struct {
		change func(*databaseSwitchServer)
		args   []string
		want   string
	}{
		"no confirmation":      {nil, nil, "--dry-run"},
		"confirm without plan": {nil, []string{"--confirm", "restored"}, "needs --plan"},
		"wrong name":           {nil, []string{"--confirm", "main", "--plan", "PLAN"}, "does not match"},
		"link changed":         {func(s *databaseSwitchServer) { s.links["api:DATABASE_URL"] = "third" }, []string{"--confirm", "restored", "--plan", "PLAN"}, "not the current plan"},
		"recreated database":   {func(s *databaseSwitchServer) { s.instance = "i2" }, []string{"--confirm", "restored", "--plan", "PLAN"}, "not the current plan"},
		"new warning":          {func(s *databaseSwitchServer) { s.schedule = "0 3 * * *" }, []string{"--confirm", "restored", "--plan", "PLAN"}, "not the current plan"},
		"other engine":         {func(s *databaseSwitchServer) { s.engine = "mysql" }, []string{"--confirm", "restored", "--plan", "PLAN"}, "same engine"},
		"restore running":      {func(s *databaseSwitchServer) { s.restore = "running" }, []string{"--confirm", "restored", "--plan", "PLAN"}, "is running"},
		"pending app":          {func(s *databaseSwitchServer) { s.pending["web"] = true }, []string{"--app", "web", "--dry-run"}, "saved changes"},
		"app not linked":       {nil, []string{"--app", "ghost", "--dry-run"}, "not linked"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			s := newDatabaseSwitchServer()
			_, plan, _ := runDatabaseSwitchCLI(t, s, "--dry-run")
			if tc.change != nil {
				tc.change(s)
			}
			args := slices.Clone(tc.args)
			if i := slices.Index(args, "PLAN"); i >= 0 {
				args[i] = plan.PlanID
			}
			code, _, stderr := runDatabaseSwitchCLI(t, s, args...)
			if code != exitValidation || !strings.Contains(stderr, tc.want) || len(s.writes) != 0 {
				t.Fatalf("exit = %d, writes = %v, stderr = %q, want a refusal with %q", code, s.writes, stderr, tc.want)
			}
		})
	}
}

func TestDatabasesSwitchPutsAFailedAppBackAndStops(t *testing.T) {
	s := newDatabaseSwitchServer()
	s.broken = "api"
	_, plan, _ := runDatabaseSwitchCLI(t, s, "--dry-run")
	code, plan, stderr := runDatabaseSwitchCLI(t, s, "--confirm", "restored", "--plan", plan.PlanID)
	if code != exitDeployFailed || s.links["api:DATABASE_URL"] != "main" || s.links["web:DATABASE_URL"] != "main" {
		t.Fatalf("exit = %d, links = %v, stderr = %s", code, s.links, stderr)
	}
	if s.restarts["api"] != 2 || s.restarts["web"] != 0 || plan.GoBack != "" {
		t.Errorf("restarts = %v, go back = %q, want api restarted back and web untouched", s.restarts, plan.GoBack)
	}
	if plan.Apps[0].State != switchStateFailed || !strings.Contains(plan.Apps[0].Error, "set back to") || plan.Apps[1].State != switchStateNotStarted {
		t.Errorf("result = %+v", plan.Apps)
	}
}
