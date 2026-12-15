package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestRun_ParityVerbs(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantMethod string
		wantPath   string
		wantOut    string
	}{
		{"compose restart", []string{"apps", "compose-service", "restart", "web", "api"}, http.MethodPost, "/api/v1/apps/web/compose/services/api/restart", "restart requested"},
		{"compose stop", []string{"apps", "compose-service", "stop", "web", "api"}, http.MethodPost, "/api/v1/apps/web/compose/services/api/stop", "stop requested"},
		{"pin", []string{"app-volume-backups", "pin", "web", "data", "bkh_1"}, http.MethodPut, "/api/v1/apps/web/volumes/data/backups/bkh_1/pin", "pinned backup"},
		{"unpin", []string{"app-volume-backups", "unpin", "web", "data", "bkh_1"}, http.MethodDelete, "/api/v1/apps/web/volumes/data/backups/bkh_1/pin", "unpinned backup"},
		{"keys", []string{"databases", "keys", "pg"}, http.MethodGet, "/api/v1/databases/pg/keys", ""},
		{"branch caps", []string{"databases", "branch-capabilities", "pg"}, http.MethodGet, "/api/v1/databases/pg/branch-capabilities", ""},
		{"restore preview", []string{"databases", "restore-preview", "pg", "--backup-id", "b1"}, http.MethodGet, "/api/v1/databases/pg/restore-preview", ""},
		{"pending set", []string{"databases", "pending-settings", "set", "pg", "--version", "16"}, http.MethodPut, "/api/v1/databases/pg/pending-settings", "updated pending settings"},
		{"rotate key", []string{"apps", "vitals", "rotate-key", "web"}, http.MethodPost, "/api/v1/apps/web/vitals/rotate-key", "rotated web vitals key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, gotPath, gotMethod := newNoContentEchoServer(t)
			defer srv.Close()
			stdout, _ := runCLIExpectOK(t, append(tc.args, "--api-url", srv.URL))
			if *gotMethod != tc.wantMethod || !strings.HasSuffix(*gotPath, tc.wantPath) && *gotPath != tc.wantPath {
				t.Errorf("request = %s %s, want %s %s", *gotMethod, *gotPath, tc.wantMethod, tc.wantPath)
			}
			if !strings.Contains(stdout, tc.wantOut) {
				t.Errorf("stdout = %q, want %q", stdout, tc.wantOut)
			}
		})
	}
}
