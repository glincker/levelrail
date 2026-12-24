package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsErrorsWhy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/errors/fp1/suspects" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"fingerprint":"fp1","matched_by":"time","deploy":{"deploy_id":"dep-2","image":"web:2","live":true},
			"previous":{"deploy_id":"dep-1"},"commits_total":1,"commits":[{"sha":"bbbbbbbbbbbb","summary":"fix: total","likely":true,"files":["src/total.ts"]}],
			"notes":[{"code":"x","message":"something is missing"}],"markdown":"## Error in web\n"}`))
	}))
	defer srv.Close()
	exec := func(extra ...string) string {
		var stdout, stderr bytes.Buffer
		args := append([]string{"apps", "errors", "why", "web", "fp1", "--api-url", srv.URL}, extra...)
		if code := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); code != exitOK {
			t.Fatalf("exit = %d stderr=%q", code, stderr.String())
		}
		return stdout.String()
	}
	out := exec()
	for _, want := range []string{"likely introduced in deploy dep-2", "likely  bbbbbbb  fix: total", "changes src/total.ts", "something is missing", "apps deploys rollback-to web dep-1"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if out := exec("--markdown"); out != "## Error in web\n" {
		t.Errorf("markdown = %q", out)
	}
}
