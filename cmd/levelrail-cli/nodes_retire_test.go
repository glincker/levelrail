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

// retireServer is a control plane with one node, nd_1. Writes are recorded in order.
type retireServer struct {
	local, own, oldServer bool
	items                 []map[string]any
	drainStatus           string
	// left is on the server once the drain is done.
	left        []apiclient.RetireVolume
	unverified  string
	destroyFail bool
	destroySlow bool
	keepRecord  bool

	cordoned, destroyed, removed bool
	writes                       []string
}

func (s *retireServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	if r.Method != http.MethodGet {
		s.writes = append(s.writes, r.Method+" "+path)
	}
	drain := map[string]any{"id": "dr1", "node_id": "nd_1", "status": "running"}
	switch r.Method + " " + path {
	case "GET nodes/nd_1":
		if s.removed {
			reply(404, map[string]string{"error": "node not found"})
			return
		}
		reply(200, map[string]any{"id": "nd_1", "name": "web-1", "is_local": s.local, "schedulable": !s.cordoned})
	case "GET nodes/nd_1/drain-plan":
		moves := 0
		for _, it := range s.items {
			if it["target_node"] != nil {
				moves++
			}
		}
		out := map[string]any{"node_id": "nd_1", "items": s.items, "moves": moves, "stays": len(s.items) - moves}
		if !s.oldServer {
			c := apiclient.NodeRetireCheck{Unverified: s.unverified}
			if s.cordoned {
				c.Volumes = s.left
			}
			if !s.own {
				c.CloudServer = &apiclient.RetireCloudServer{ProvisionID: "npv_1", Provider: "hetzner", Name: "web-1", ServerID: "srv-1", Gone: s.destroyed}
			}
			out["retire"] = c
		}
		reply(200, out)
	case "POST nodes/nd_1/drain":
		s.cordoned = true
		reply(202, drain)
	case "GET node-drains/dr1":
		if drain["status"] = s.drainStatus; s.drainStatus == "succeeded" {
			s.items = nil
		}
		reply(200, drain)
	case "GET node-provisions":
		rows := []map[string]any{}
		if !s.own {
			status := "ready"
			if s.destroyed {
				status = "destroyed"
			}
			rows = append(rows, map[string]any{"id": "npv_1", "provider": "hetzner", "name": "web-1", "node_id": "nd_1", "status": status})
		}
		reply(200, rows)
	case "DELETE node-provisions/npv_1":
		if q := r.URL.Query(); q.Get("retire_node") != "nd_1" || q.Get("server_id") != "srv-1" || q.Has("force") {
			reply(400, map[string]string{"error": "wrong conditions " + r.URL.RawQuery})
			return
		}
		if s.destroyFail {
			reply(502, map[string]string{"error": "the provider could not delete the server, retry the destroy"})
			return
		}
		if s.destroySlow {
			reply(202, map[string]any{"id": "npv_1", "status": "destroying"})
			return
		}
		s.destroyed, s.removed = true, !s.keepRecord
		reply(200, map[string]any{"id": "npv_1", "status": "destroyed"})
	case "DELETE nodes/nd_1":
		if s.keepRecord {
			reply(409, map[string]string{"error": "spread cleanup pending"})
			return
		}
		s.removed = true
		w.WriteHeader(http.StatusNoContent)
	default:
		reply(404, map[string]string{"error": "unexpected " + r.Method + " " + path})
	}
}

func (s *retireServer) run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	srv := httptest.NewServer(s)
	defer srv.Close()
	var out, errBuf bytes.Buffer
	args = append([]string{"nodes", "retire", "nd_1", "--poll-interval", "1ms", "--api-url", srv.URL}, args...)
	code = run("levelrail-cli-test", args, &out, &errBuf, envMap())
	return code, out.String(), errBuf.String()
}

func (s *retireServer) apply(t *testing.T) (code int, stdout, stderr string) {
	t.Helper()
	_, out, _ := s.run(t, "--json")
	var plan nodeRetirePlan
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("plan %q: %v", out, err)
	}
	if len(s.writes) != 0 && !s.cordoned {
		t.Fatalf("showing the plan wrote %v", s.writes)
	}
	s.writes = nil
	return s.run(t, "--apply", "--confirm", "web-1", "--plan", plan.PlanID)
}

func moving(name string) map[string]any {
	return map[string]any{"kind": "app", "name": name, "target_node": map[string]string{"id": "nd_2", "name": "web-2"}}
}

func TestNodesRetire(t *testing.T) {
	const drain, destroy, remove = "POST nodes/nd_1/drain", "DELETE node-provisions/npv_1", "DELETE nodes/nd_1"
	stays := map[string]any{"kind": "model", "name": "llm", "reason": "models cannot be moved"}
	tests := []struct {
		name   string
		srv    retireServer
		code   int
		writes []string
		want   string
	}{
		{"cloud server", retireServer{items: []map[string]any{moving("shop")}, drainStatus: "succeeded"}, exitOK, []string{drain, destroy}, "server srv-1 is destroyed"},
		{"own server", retireServer{own: true, drainStatus: "succeeded"}, exitOK, []string{drain, remove}, "still runs and may still be billed"},
		{"unlisted volumes are named", retireServer{drainStatus: "succeeded"}, exitOK, []string{drain, destroy}, "destroyed with the server: volumes whose name does not start with app- or db- (such as dbcopy-"},
		{"item stays", retireServer{items: []map[string]any{stays}}, exitValidation, nil, "models cannot be moved"},
		{"not checked", retireServer{unverified: "agent offline"}, exitValidation, nil, "agent offline"},
		{"failed move", retireServer{items: []map[string]any{moving("shop")}, drainStatus: "failed"}, exitAPIError, []string{drain}, "ended as failed"},
		{"old copy left", retireServer{items: []map[string]any{moving("shop")}, drainStatus: "succeeded", left: []apiclient.RetireVolume{{Name: "app-shop-data", MovedFrom: "app/shop"}}}, exitAPIError, []string{drain}, "volumes-orphaned-cleanup --node nd_1 --names app-shop-data"},
		{"provider fails", retireServer{drainStatus: "succeeded", destroyFail: true}, exitAPIError, []string{drain, destroy}, "may still run and be billed"},
		{"provider is slow", retireServer{drainStatus: "succeeded", destroySlow: true}, exitAPIError, []string{drain, destroy}, "nodes provisions destroy npv_1"},
		{"record stays", retireServer{drainStatus: "succeeded", keepRecord: true}, exitAPIError, []string{drain, destroy, remove}, "its cloud server is destroyed, but its record could not be removed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := tc.srv.apply(t)
			if code != tc.code || !strings.Contains(stdout+stderr, tc.want) {
				t.Errorf("exit = %d, want %d with %q\nstdout %s\nstderr %s", code, tc.code, tc.want, stdout, stderr)
			}
			if !slices.Equal(tc.srv.writes, tc.writes) {
				t.Errorf("writes = %v, want %v", tc.srv.writes, tc.writes)
			}
		})
	}
}

func TestNodesRetireContinuesAfterAPartialRun(t *testing.T) {
	s := &retireServer{drainStatus: "succeeded", destroyFail: true}
	if code, _, stderr := s.apply(t); code != exitAPIError || !strings.Contains(stderr, "nodes retire nd_1 --apply") {
		t.Fatalf("exit = %d, stderr %s", code, stderr)
	}
	s.destroyFail, s.keepRecord = false, true
	if code, _, stderr := s.apply(t); code != exitAPIError {
		t.Fatalf("exit = %d, stderr %s", code, stderr)
	}
	s.keepRecord = false
	if code, _, stderr := s.apply(t); code != exitOK || !slices.Equal(s.writes, []string{"DELETE nodes/nd_1"}) {
		t.Fatalf("exit = %d, writes %v, stderr %s", code, s.writes, stderr)
	}
	if code, stdout, _ := s.run(t); code != exitOK || !strings.Contains(stdout, "already retired") {
		t.Fatalf("exit = %d, stdout %s", code, stdout)
	}
}

func TestNodesRetireNeedsConfirmationOfThisPlan(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"--apply"},
		{"--apply", "--confirm", "web-1"},
		{"--apply", "--confirm", "web-1", "--plan", "0000000000000000"},
		{"--confirm", "web-1"},
		{"--apply", "--dry-run"},
	} {
		s := &retireServer{drainStatus: "succeeded"}
		if code, _, _ := s.run(t, args...); len(s.writes) != 0 || (len(args) > 0) != (code != exitOK) {
			t.Errorf("%v: exit = %d, writes = %v", args, code, s.writes)
		}
	}
	for _, s := range []*retireServer{{local: true}, {oldServer: true}} {
		if code, _, _ := s.run(t, "--apply"); code != exitValidation || len(s.writes) != 0 {
			t.Errorf("%+v: exit = %d", s, code)
		}
	}
	var stderr bytes.Buffer
	if err := askNodeName("web-1", strings.NewReader("web-2\n"), &stderr); err == nil {
		t.Error("a wrong name was accepted")
	}
	if err := askNodeName("web-1", strings.NewReader("web-1\n"), &stderr); err != nil {
		t.Errorf("the right name was refused: %v", err)
	}
}

func TestNodesDeleteWarnsAboutACloudServer(t *testing.T) {
	srv := httptest.NewServer(&retireServer{})
	defer srv.Close()
	_, stderr := runCLIExpectOK(t, []string{"nodes", "delete", "nd_1", "--api-url", srv.URL})
	if !strings.Contains(stderr, "still runs") || !strings.Contains(stderr, "nodes provisions destroy npv_1") {
		t.Errorf("stderr = %q", stderr)
	}
}
