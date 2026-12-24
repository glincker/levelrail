package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

type undrainServer struct {
	current map[string]string // "kind/name" -> node it is on now
	fail    string            // resource whose move rolls back
	writes  []string
}

func (s *undrainServer) start(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		parts := strings.Split(path, "/")
		var out any
		switch {
		case r.Method == http.MethodPost:
			s.writes = append(s.writes, path)
			if path == "nodes/nd_1/uncordon" {
				out = apiclient.NodeResource{ID: "nd_1", Schedulable: true}
				break
			}
			status := "succeeded"
			if parts[1] == s.fail {
				status = "rolled_back"
			}
			out = apiclient.NodeMoveResource{ID: "back_" + parts[1], Status: status}
		case path == "nodes/nd_1/drains":
			move := func(id, kind, name, status string) apiclient.NodeMoveResource {
				return apiclient.NodeMoveResource{ID: id, Kind: kind, Resource: name, FromNodeID: "nd_1", ToNodeID: "nd_2", Status: status}
			}
			out = []apiclient.NodeDrainResource{{ID: "dr_1", NodeID: "nd_1", Status: "succeeded", Moves: []apiclient.NodeMoveResource{
				move("mv_web", "app", "web", "succeeded"),
				move("mv_gone", "app", "elsewhere", "succeeded"),
				move("mv_bad", "app", "rolled", "rolled_back"),
				move("mv_db", "database", "main", "succeeded"),
			}}}
		case path == "nodes/nd_1":
			out = apiclient.NodeResource{ID: "nd_1"}
		case path == "node-moves":
			out = []apiclient.NodeMoveResource{}
		case strings.HasSuffix(path, "/move/preview"):
			// The server refuses any move onto a cordoned node until it is reopened.
			p := apiclient.MovePreview{FromNodeID: s.current[parts[0]+"/"+parts[1]], ToNodeID: "nd_1", Allowed: slices.Contains(s.writes, "nodes/nd_1/uncordon")}
			if !p.Allowed {
				p.Refusal = "no eligible node: node one is cordoned"
			}
			out = p
		default:
			t.Errorf("unexpected request %s %s", r.Method, path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func newUndrainServer() *undrainServer {
	return &undrainServer{current: map[string]string{"apps/web": "nd_2", "apps/elsewhere": "nd_3", "databases/main": "nd_2"}}
}

func TestRun_NodesUndrain_PlanChangesNothing(t *testing.T) {
	s := newUndrainServer()
	stdout, _ := runCLIExpectOK(t, []string{"nodes", "undrain", "nd_1", "--bring-back", "--dry-run", "--api-url", s.start(t)})
	for _, want := range []string{"cordoned -> open", "moved again since the drain, now on nd_3", "--yes --plan "} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout = %q, want %q", stdout, want)
		}
	}
	if strings.Contains(stdout, "rolled") || strings.Index(stdout, "main") > strings.Index(stdout, "web") {
		t.Errorf("stdout = %q, want failed moves left out and databases first", stdout)
	}
	if len(s.writes) != 0 {
		t.Errorf("writes = %v, want none", s.writes)
	}
}

func TestRun_NodesUndrain_BringBack(t *testing.T) {
	s := newUndrainServer()
	runCLIExpectOK(t, []string{"nodes", "undrain", "nd_1", "--bring-back", "--yes", "--api-url", s.start(t)})
	want := []string{"nodes/nd_1/uncordon", "databases/main/move", "apps/web/move"}
	if !slices.Equal(s.writes, want) {
		t.Errorf("writes = %v, want %v", s.writes, want)
	}
}

func TestRun_NodesUndrain_Refusals(t *testing.T) {
	cases := []struct {
		name  string
		args  []string
		fail  string
		wrote []string
		want  string
	}{
		{name: "no terminal and no --yes", want: "pass --yes"},
		{name: "stale plan", args: []string{"--yes", "--plan", "000000000000"}, want: "the plan changed"},
		{name: "stops at the first failed move", args: []string{"--yes"}, fail: "main", want: "ended rolled_back",
			wrote: []string{"nodes/nd_1/uncordon", "databases/main/move"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newUndrainServer()
			s.fail = tc.fail
			args := append([]string{"nodes", "undrain", "nd_1", "--bring-back", "--api-url", s.start(t)}, tc.args...)
			var stdout, stderr bytes.Buffer
			if code := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); code == exitOK {
				t.Fatalf("exit = ok, want a failure (stdout=%q)", stdout.String())
			}
			if !strings.Contains(stderr.String(), tc.want) {
				t.Errorf("stderr = %q, want %q", stderr.String(), tc.want)
			}
			if !slices.Equal(s.writes, tc.wrote) {
				t.Errorf("writes = %v, want %v", s.writes, tc.wrote)
			}
		})
	}
}
