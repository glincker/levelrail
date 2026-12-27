package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_BackupTargetsMoveAtomic(t *testing.T) {
	cases := []struct {
		name      string
		args      []string
		probe     string
		wantCode  int
		wantPosts int
		wantOut   string
	}{
		{name: "dry run", args: []string{"--dry-run"}, wantCode: exitOK, wantPosts: 1, wantOut: "would move: database orders"},
		{name: "apply sends the shown plan", args: []string{"--yes"}, wantCode: exitOK, wantPosts: 2, wantOut: "moved: database orders"},
		{name: "failed probe changes nothing", args: []string{"--yes"}, probe: "bad credentials", wantCode: exitValidation, wantPosts: 1},
		{name: "no first backup", args: []string{"--yes", "--backup-now"}, wantCode: exitValidation, wantPosts: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var posts []apiclient.MoveBackupTargetRequest
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /api/v1/backup-targets/old":
					_, _ = io.WriteString(w, `{"id":"old","name":"old","provider":"aws"}`)
				case "GET /api/v1/backup-targets/new":
					_, _ = io.WriteString(w, `{"id":"new","name":"new","provider":"r2"}`)
				case "POST /api/v1/backup-targets/old/move":
					var req apiclient.MoveBackupTargetRequest
					_ = json.NewDecoder(r.Body).Decode(&req)
					posts = append(posts, req)
					_ = json.NewEncoder(w).Encode(apiclient.BackupTargetMove{DryRun: req.DryRun, PlanHash: "h1", ProbeError: tc.probe, Databases: []string{"orders"}})
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
			}))
			defer srv.Close()

			var stdout, stderr bytes.Buffer
			args := append([]string{"backup-targets", "move", "old", "new", "--atomic", "--api-url", srv.URL}, tc.args...)
			code := run("levelrail-cli-test", args, &stdout, &stderr, envMap())

			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d, stderr = %q", code, tc.wantCode, stderr.String())
			}
			if len(posts) != tc.wantPosts {
				t.Fatalf("posts = %+v, want %d", posts, tc.wantPosts)
			}
			if len(posts) == 2 && (posts[1].DryRun || posts[1].PlanHash != "h1" || posts[1].To != "new") {
				t.Errorf("apply = %+v, want the plan hash of the dry run", posts[1])
			}
			if !strings.Contains(stdout.String(), tc.wantOut) {
				t.Errorf("stdout = %q, want %q", stdout.String(), tc.wantOut)
			}
		})
	}
}
