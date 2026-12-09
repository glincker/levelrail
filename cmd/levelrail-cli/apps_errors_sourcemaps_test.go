package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_AppsErrorsSourceMaps(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "SECRET") {
			t.Errorf("source content was sent: %s", body)
		}
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPut:
			_, _ = w.Write([]byte(`{"release":"v1","file":"app.js","size_bytes":80}`))
		case http.MethodDelete:
			_, _ = w.Write([]byte(`{"release":"v1","deleted":1}`))
		default:
			_, _ = w.Write([]byte(`{"sourcemaps":[{"release":"v1","file":"app.js","size_bytes":80,"uploaded_ns":1}]}`))
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	m := `{"version":3,"sources":["a.ts"],"sourcesContent":["SECRET"],"names":[],"mappings":"AAAA"}`
	for name, content := range map[string]string{"app.js.map": m, "style.css.map": "x", "app.js": "x"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run1 := func(want int, args ...string) string {
		var stdout, stderr bytes.Buffer
		args = append([]string{"apps", "errors", "sourcemaps"}, append(args, "--api-url", srv.URL)...)
		if code := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); code != want {
			t.Fatalf("%v exit = %d want %d stderr=%q", args, code, want, stderr.String())
		}
		return stdout.String()
	}
	if out := run1(exitOK, "upload", "web", dir, "--release", "v1"); !strings.Contains(out, "uploaded app.js") {
		t.Errorf("upload output: %s", out)
	}
	if out := run1(exitOK, "list", "web"); !strings.Contains(out, "app.js") {
		t.Errorf("list output: %s", out)
	}
	if out := run1(exitOK, "delete", "web", "--release", "v1"); !strings.Contains(out, "deleted 1") {
		t.Errorf("delete output: %s", out)
	}
	run1(exitValidation, "delete", "web")
	want := []string{
		"PUT /api/v1/apps/web/sourcemaps?file=app.js&release=v1",
		"GET /api/v1/apps/web/sourcemaps",
		"DELETE /api/v1/apps/web/sourcemaps?release=v1",
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls = %v", calls)
	}
}
