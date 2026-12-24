package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_AppsAuditFixMemory(t *testing.T) {
	var posts []apiclient.FleetMemoryLimitsRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			var req apiclient.FleetMemoryLimitsRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode: %v", err)
			}
			posts = append(posts, req)
			res := apiclient.FleetMemoryLimitsResult{Counts: map[string]int{}}
			for _, l := range req.Limits {
				row := apiclient.FleetMemoryLimitResult{Name: l.Name, Status: "applied", MemoryBytes: l.MemoryBytes, Message: "in effect now"}
				if l.Name == "raced" {
					row.Status, row.Message = "skipped", "already has a limit"
				}
				res.Counts[row.Status]++
				res.Results = append(res.Results, row)
			}
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		_, _ = w.Write([]byte(`{"window_seconds":604800,"apps":[
			{"name":"web","editable":true,"samples":40,"history_seconds":144000,"confidence":"medium","suggested_bytes":268435456},
			{"name":"raced","editable":true,"samples":40,"suggested_bytes":268435456},
			{"name":"new","editable":true,"code":"not_enough_data","reason":"not enough data yet"}]}`))
	}))
	t.Cleanup(srv.Close)

	for _, tc := range []struct {
		name     string
		args     []string
		code     int
		wantSent string
		want     string
	}{
		{"preview", nil, exitOK, "", "nothing changed"},
		{"one app", []string{"--names", "web", "--yes"}, exitOK, "web", "web: applied 256Mi"},
		{"one skipped", []string{"--yes"}, exitAPIError, "web,raced", "raced: skipped"},
		{"no value", []string{"--names", "new", "--yes"}, exitValidation, "", "not enough data yet"},
		{"unknown app", []string{"--names", "ghost", "--yes"}, exitValidation, "", "not in the list"},
	} {
		posts = nil
		var stdout, stderr bytes.Buffer
		args := append([]string{"apps", "audit", "fix", "memory", "--api-url", srv.URL, "--token", "t"}, tc.args...)
		if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != tc.code {
			t.Errorf("%s: exit %d, want %d, stderr %s", tc.name, code, tc.code, stderr.String())
		}
		var sent []string
		for _, p := range posts {
			for _, l := range p.Limits {
				sent = append(sent, l.Name)
			}
		}
		if got := strings.Join(sent, ","); got != tc.wantSent {
			t.Errorf("%s: sent %q, want %q", tc.name, got, tc.wantSent)
		}
		if out := stdout.String() + stderr.String(); !strings.Contains(out, tc.want) {
			t.Errorf("%s: output missing %q:\n%s", tc.name, tc.want, out)
		}
	}
}
