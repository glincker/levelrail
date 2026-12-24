package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func recoverServer(testStatus int, posts *[]string) *httptest.Server {
	row := func(id, target, status, at string) string {
		return `{"id":"` + id + `","target_id":"` + target + `","status":"` + status + `","started_at":"` + at + `"}`
	}
	old, newer := "2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z"
	lists := map[string]string{
		"/api/v1/databases/broken/backups":                row("b1", "bkt_1", "failed", newer),
		"/api/v1/databases/healthy/backups":               row("h2", "bkt_1", "succeeded", newer) + "," + row("h1", "bkt_1", "failed", old),
		"/api/v1/databases/busy/backups":                  row("r1", "bkt_1", "running", newer),
		"/api/v1/databases/elsewhere/backups":             row("e1", "bkt_2", "failed", newer),
		"/api/v1/apps/web/volumes/data/backups":           row("new", "bkt_1", "failed", newer),
		"/api/v1/apps/web/compose-db-services/pg/backups": row("c1", "bkt_1", "succeeded", newer),
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case path == "/api/v1/backup-targets/bkt_1/test":
			w.WriteHeader(testStatus)
			if testStatus != http.StatusNoContent {
				_, _ = io.WriteString(w, `{"error":"access denied"}`)
			}
		case r.Method == http.MethodPost:
			*posts = append(*posts, path)
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, row("new", "bkt_1", "running", "2026-12-03T00:00:00Z"))
		case path == "/api/v1/backups/coverage":
			_, _ = io.WriteString(w, `{"resources":[{"kind":"database","name":"broken"},{"kind":"database","name":"healthy"},{"kind":"database","name":"busy"},{"kind":"database","name":"elsewhere"},{"kind":"volume","app_name":"web","name":"data"}]}`)
		case path == "/api/v1/apps":
			_, _ = io.WriteString(w, `[{"name":"web"}]`)
		case path == "/api/v1/apps/web/compose-db-services":
			_, _ = io.WriteString(w, `[{"service":"pg"}]`)
		case path == "/api/v1/databases/broken/backups" && len(*posts) > 0:
			_, _ = io.WriteString(w, "["+row("new", "bkt_1", "succeeded", "2026-12-03T00:00:00Z")+"]")
		case path == "/api/v1/apps/web/volumes/data/backups" && len(*posts) > 1:
			_, _ = io.WriteString(w, "["+row("new", "bkt_1", "failed", "2026-12-03T00:00:00Z")+"]")
		default:
			_, _ = io.WriteString(w, "["+lists[path]+"]")
		}
	}))
}

func TestRun_BackupTargetsRecover(t *testing.T) {
	broken, volume := "/api/v1/databases/broken/backups", "/api/v1/apps/web/volumes/data/backups"
	for name, tc := range map[string]struct {
		test  int
		extra []string
		exit  int
		posts []string
		want  []string
	}{
		"dry run detects only newest failures on the target": {http.StatusNoContent, []string{"--dry-run"}, exitOK, nil, []string{"broken", "web/data", "planned"}},
		"reruns each and one failure does not hide others":   {http.StatusNoContent, nil, exitDeployFailed, []string{broken, volume}, []string{"succeeded", "failed", "app-volume-backups list web data"}},
		"refuses while the target test fails":                {http.StatusBadGateway, nil, exitAPIError, nil, []string{"nothing was started"}},
	} {
		t.Run(name, func(t *testing.T) {
			var posts []string
			srv := recoverServer(tc.test, &posts)
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			args := append([]string{"backup-targets", "recover", "bkt_1", "--api-url", srv.URL}, tc.extra...)
			got := run("levelrail", args, &stdout, &stderr, envMap())
			out := stdout.String() + stderr.String()
			if got != tc.exit {
				t.Fatalf("exit = %d, want %d; %s", got, tc.exit, out)
			}
			if !slices.Equal(posts, tc.posts) {
				t.Fatalf("started = %v, want %v", posts, tc.posts)
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q: %s", w, out)
				}
			}
			for _, no := range []string{"healthy", "busy", "elsewhere"} {
				if strings.Contains(stdout.String(), no) {
					t.Errorf("output names %q: %s", no, stdout.String())
				}
			}
		})
	}
}
