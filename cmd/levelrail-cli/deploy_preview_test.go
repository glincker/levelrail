package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func previewServer(t *testing.T, dir, status, reason string, sent *map[string]any) *httptest.Server {
	t.Helper()
	app := "/api/v1/apps/" + filepath.Base(dir)
	row := map[string]any{"branch": "try-1", "source": "local", "slug": "local-try-1-abc123", "status": status, "status_reason": reason, "url": "https://preview.example.test"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + app:
			_ = json.NewEncoder(w).Encode(map[string]any{"name": filepath.Base(dir)})
		case "POST " + app + "/uploads":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"hash": strings.Repeat("ab", 32), "file_count": 3})
		case "POST " + app + "/branch-deploys/local":
			_ = json.NewDecoder(r.Body).Decode(sent)
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"slug": row["slug"], "status": "deploying"})
		case "GET " + app + "/branch-deploys":
			_ = json.NewEncoder(w).Encode(map[string]any{"deploys": []any{row}})
		default:
			// A preview must never create, update or build the app itself.
			if r.Method != http.MethodGet {
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			}
			http.Error(w, `{"error":"not found"}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestDeployPreview(t *testing.T) {
	for _, tc := range []struct {
		status, reason string
		wantCode       int
	}{
		{"active", "", exitOK},
		{"failed", "build failed: exit 1", exitDeployNotHealthy},
	} {
		t.Run(tc.status, func(t *testing.T) {
			dir := writeDeployDir(t, appDirFiles)
			var sent map[string]any
			srv := previewServer(t, dir, tc.status, tc.reason, &sent)
			code, out, errOut := runDeployCLI([]string{"deploy", dir, "--preview=try-1", "--yes", "--api-url", srv.URL, "--token", "tok"}, nil)
			if code != tc.wantCode {
				t.Fatalf("exit = %d, want %d, stderr = %s", code, tc.wantCode, errOut)
			}
			if sent["name"] != "try-1" || sent["upload_hash"] != strings.Repeat("ab", 32) {
				t.Fatalf("request = %v", sent)
			}
			if tc.status == "active" && strings.TrimSpace(out) != "https://preview.example.test" {
				t.Fatalf("stdout = %q, want only the URL", out)
			}
			if !strings.Contains(errOut, tc.reason) || !strings.Contains(errOut, "branch-deploys delete") {
				t.Fatalf("stderr = %s", errOut)
			}
		})
	}
}

func TestDeployPreview_RefusesFlagsThatChangeTheApp(t *testing.T) {
	dir := writeDeployDir(t, appDirFiles)
	code, _, errOut := runDeployCLI([]string{"deploy", dir, "--preview", "--env", "A=1", "--yes", "--api-url", "http://127.0.0.1:1"}, nil)
	if code == exitOK || !strings.Contains(errOut, "--env") {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
}

func TestDefaultPreviewName(t *testing.T) {
	dir := writeDeployDir(t, map[string]string{"Dockerfile": "FROM scratch"})
	env := func(k string) (string, bool) { return "Dana Q", k == "USER" }
	if got := defaultPreviewName(dir, env); !strings.HasPrefix(got, "Dana-Q/") || previewNameInvalid.MatchString(got) {
		t.Fatalf("name = %q", got)
	}
}
