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

// databaseRetireServer answers the report from use, and records every write in order.
type databaseRetireServer struct {
	use, note, backup string
	oldServer         bool
	stopRefused       bool
	planID            string
	writes            []string
	stopBody          map[string]string
}

func (s *databaseRetireServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	if r.Method != http.MethodGet {
		s.writes = append(s.writes, r.Method+" "+path)
	}
	run := map[string]string{"id": "b1", "status": "running"}
	switch r.Method + " " + path {
	case "GET unused-report":
		rep := map[string]any{"databases": []any{}, "databases_kept": []any{}, "databases_note": s.note}
		switch {
		case s.oldServer:
			rep = map[string]any{"total": 0}
		case s.use != "":
			rep["databases_kept"] = []any{map[string]any{"name": "old", "uses": []any{map[string]string{"code": "x", "detail": s.use}}}}
		case s.note == "":
			rep["databases"] = []any{map[string]any{"name": "old", "engine": "postgres", "version": "16", "quiet_days": 30, "backup_target_id": "t1", "plan_id": s.planID}}
		}
		reply(200, rep)
	case "POST databases/old/backups":
		reply(202, run)
	case "GET databases/old/backups":
		// An older good run must not count as this one.
		run["status"] = s.backup
		reply(200, []map[string]string{run, {"id": "b0", "status": "succeeded"}})
	case "PUT databases/old/backups/b1/pin":
		reply(200, map[string]string{})
	case "POST databases/old/stop":
		_ = json.NewDecoder(r.Body).Decode(&s.stopBody)
		if s.stopRefused {
			reply(409, map[string]string{"error": "not stopped, the database may be in use"})
			return
		}
		reply(200, map[string]any{"name": "old", "suspended": true})
	default:
		reply(404, map[string]string{"error": "not found"})
	}
}

func runDatabaseRetireCLI(t *testing.T, s *databaseRetireServer, args ...string) (code int, plan databaseRetirePlan, output string) {
	t.Helper()
	srv := httptest.NewServer(s)
	defer srv.Close()
	var out, errOut bytes.Buffer
	code = run("levelrail-cli-test", append([]string{"databases", "retire", "old", "--json", "--api-url", srv.URL}, args...), &out, &errOut, func(k string) (string, bool) { return "1ms", k == exportPollEnv })
	_ = json.Unmarshal(out.Bytes(), &plan)
	return code, plan, out.String() + errOut.String()
}

func TestDatabasesRetireBacksUpThenStops(t *testing.T) {
	s := &databaseRetireServer{planID: "p1", backup: "succeeded"}
	code, plan, output := runDatabaseRetireCLI(t, s, "--dry-run")
	if code != exitOK || plan.PlanID == "" || len(s.writes) != 0 {
		t.Fatalf("dry run: exit = %d, plan = %+v, writes = %v, output = %s", code, plan, s.writes, output)
	}
	code, plan, output = runDatabaseRetireCLI(t, s, "--confirm", "old", "--plan", plan.PlanID)
	want := []string{"POST databases/old/backups", "PUT databases/old/backups/b1/pin", "POST databases/old/stop"}
	if code != exitOK || !plan.Stopped || !slices.Equal(s.writes, want) {
		t.Fatalf("exit = %d, plan = %+v, writes = %v, output = %s", code, plan, s.writes, output)
	}
	if s.stopBody["unused_plan_id"] != "p1" || s.stopBody["backup_id"] != "b1" || !strings.Contains(plan.Start, "databases start old") {
		t.Fatalf("stop body = %v, start = %q", s.stopBody, plan.Start)
	}
}

func TestDatabasesRetireRefuses(t *testing.T) {
	confirmed := func(t *testing.T) []string {
		_, plan, _ := runDatabaseRetireCLI(t, &databaseRetireServer{planID: "p1"}, "--dry-run")
		return []string{"--confirm", "old", "--plan", plan.PlanID}
	}
	for name, tc := range map[string]struct {
		server     databaseRetireServer
		want       string
		wantWrites int
	}{
		"in use":              {databaseRetireServer{use: "apps use it: web"}, "apps use it: web", 0},
		"apps hidden":         {databaseRetireServer{note: "You cannot see every app"}, "cannot see every app", 0},
		"old server":          {databaseRetireServer{oldServer: true}, "upgrade it first", 0},
		"changed since shown": {databaseRetireServer{planID: "p2"}, "not the current plan", 0},
		"backup failed":       {databaseRetireServer{planID: "p1", backup: "failed"}, "was not stopped", 1},
		"used meanwhile":      {databaseRetireServer{planID: "p1", backup: "succeeded", stopRefused: true}, "may be in use", 3},
	} {
		t.Run(name, func(t *testing.T) {
			code, plan, output := runDatabaseRetireCLI(t, &tc.server, confirmed(t)...)
			if code == exitOK || plan.Stopped || !strings.Contains(output, tc.want) || len(tc.server.writes) != tc.wantWrites {
				t.Fatalf("exit = %d, writes = %v, output = %s", code, tc.server.writes, output)
			}
		})
	}
	s := &databaseRetireServer{planID: "p1"}
	if code, _, output := runDatabaseRetireCLI(t, s); code == exitOK || len(s.writes) != 0 {
		t.Fatalf("without confirmation: exit = %d, writes = %v, output = %s", code, s.writes, output)
	}
}
