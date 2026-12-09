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

func TestScriptedReadVerbs(t *testing.T) {
	img := filepath.Join(t.TempDir(), "p.jpg")
	tests := []struct {
		name string
		args []string
		want string // method and request URI
		body string
		out  string
	}{
		{"env revisions", []string{"env", "revisions", "web", "--limit", "5"}, "GET /api/v1/apps/web/env/revisions?limit=5", `{"revisions":[{"rev":2,"actor":"ci","names":["A"]}]}`, "ci"},
		{"env revisions diff", []string{"env", "revisions", "diff", "web", "1", "2"}, "GET /api/v1/apps/web/env/revisions/diff?from=1&to=2", `{"from":1,"to":2,"added":["NEW"]}`, "+ NEW"},
		{"preview history", []string{"preview", "history", "web"}, "GET /api/v1/apps/web/preview/history", `[{"deployment_id":"d1","status":"ok"}]`, "d1"},
		{"preview image", []string{"preview", "image", "web", "d1", "--file", img}, "GET /api/v1/apps/web/deployments/d1/preview", "jpegbytes", "saved"},
		{"databases notes get", []string{"databases", "notes", "db"}, "GET /api/v1/databases/db/notes", `{"description":"orders"}`, "orders"},
		{"databases notes set", []string{"databases", "notes", "db", "--description", "x"}, "PUT /api/v1/databases/db/notes", `{"description":"x"}`, "x"},
		{"functions capture get", []string{"functions", "capture", "fn"}, "GET /api/v1/functions/fn/capture", `{"enabled":false}`, "off"},
		{"functions capture on", []string{"functions", "capture", "fn", "on"}, "PUT /api/v1/functions/fn/capture", `{"enabled":true}`, "on"},
		{"pipelines get", []string{"pipelines", "get", "web", "ci"}, "GET /api/v1/apps/web/pipelines/ci", `{"name":"ci","yaml":"jobs: {}"}`, "jobs: {}"},
		{"email log get", []string{"email", "log", "get", "e1"}, "GET /api/v1/settings/email/deliveries/e1", `{"id":"e1","status":"failed","error":"refused"}`, "refused"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Method + " " + r.URL.RequestURI()
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			args := append(tc.args, "--api-url", srv.URL, "--token", "t")
			code := run("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false })
			if code != exitOK || got != tc.want || !strings.Contains(stdout.String(), tc.out) {
				t.Fatalf("code %d, request %q, stdout %q, stderr %q", code, got, stdout.String(), stderr.String())
			}
		})
	}
	data, err := os.ReadFile(img) //nolint:gosec // path under t.TempDir
	if err != nil || string(data) != "jpegbytes" {
		t.Fatalf("image file = %q, %v", data, err)
	}
}
