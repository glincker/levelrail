package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_ParityWave5Verbs(t *testing.T) {
	dir := t.TempDir()
	proc := filepath.Join(dir, "Procfile")
	if err := os.WriteFile(proc, []byte("web: node server.js\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name       string
		args       []string
		wantMethod string
		wantPath   string
		wantBody   string
	}{
		{"draft show", []string{"projects", "canvas-draft-show", "p1"}, http.MethodGet, "/api/v1/projects/p1/canvas-draft", ""},
		{"draft discard", []string{"projects", "canvas-draft-discard", "p1", "--yes"}, http.MethodDelete, "/api/v1/projects/p1/canvas-draft", ""},
		{"config plan", []string{"import", "config-plan", "--procfile", proc, "--stack", "blog"}, http.MethodPost, "/api/v1/imports/config/plan", `"Procfile":"web: node server.js\n"`},
		{"favorites", []string{"me", "template-favorites"}, http.MethodGet, "/api/v1/me/preferences/template-favorites", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotMethod, gotPath, gotBody string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				buf := new(bytes.Buffer)
				_, _ = buf.ReadFrom(r.Body)
				gotMethod, gotPath, gotBody = r.Method, r.URL.Path, buf.String()
				_, _ = w.Write([]byte(`{}`))
			}))
			defer srv.Close()
			args := append(append([]string{}, tc.args...), "--api-url", srv.URL, "--token", "tok")
			var stdout, stderr bytes.Buffer
			if code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != 0 {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			if gotMethod != tc.wantMethod || gotPath != tc.wantPath {
				t.Fatalf("got %s %s", gotMethod, gotPath)
			}
			if tc.wantBody != "" && !strings.Contains(gotBody, strings.ReplaceAll(tc.wantBody, "\n", `\n`)) {
				t.Fatalf("body %q lacks %q", gotBody, tc.wantBody)
			}
		})
	}
}
