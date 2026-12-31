package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBulkActionsReportEachItem(t *testing.T) {
	var writes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writes = append(writes, r.URL.Path)
			if strings.Contains(r.URL.Path, "/bad/") || strings.Contains(r.URL.Path, "/previews/8/") {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte(`{"id":"b1"}`))
			return
		}
		switch r.URL.Path {
		case "/api/v1/databases":
			_, _ = w.Write([]byte(`[{"name":"ok","backup_target_id":"t"},{"name":"bare"},{"name":"bad","backup_target_id":"t"}]`))
		case "/api/v1/apps/web/previews":
			_, _ = w.Write([]byte(`[{"pr_number":7},{"pr_number":8}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cases := []struct {
		name   string
		args   []string
		fails  bool
		writes int
		want   []string
	}{
		{"back up all", []string{"backups", "trigger", "--all"}, true, 2, []string{"ok: started", "bare: skipped (no backup target)", "bad: failed"}},
		{"teardown preview only", []string{"apps", "previews", "teardown", "web", "--all"}, false, 0, []string{"pr #7: would remove", "add --yes"}},
		{"teardown all", []string{"apps", "previews", "teardown", "web", "--all", "--yes"}, true, 2, []string{"pr #7: removed", "pr #8: failed"}},
	}
	for _, tc := range cases {
		writes = nil
		var out, errb bytes.Buffer
		code := run("levelrail-cli-test", append(tc.args, "--api-url", srv.URL), &out, &errb, envMap())
		if (code != 0) != tc.fails || len(writes) != tc.writes {
			t.Errorf("%s: code %d writes %v err %q", tc.name, code, writes, errb.String())
		}
		for _, want := range tc.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%s: output %q missing %q", tc.name, out.String(), want)
			}
		}
	}
}
