package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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

func TestDeployPreview_AppShapes(t *testing.T) {
	const appYAML = "version: 1\nservices:\n  web:\n    build: {type: dockerfile}\n    port: 8080\n  api:\n    build: {type: dockerfile}\n    port: 9090\n"
	for _, tc := range []struct {
		name, wantType string
		files          map[string]string
		args           []string
	}{
		{"compose", "", map[string]string{"compose.yaml": "services:\n  web:\n    image: nginx:1.27\n"}, nil},
		{"app.yaml with two services", "", map[string]string{"app.yaml": appYAML, "Dockerfile": "FROM scratch\n"}, nil},
		{"folder that is not recognized", "", map[string]string{"notes.txt": "hi"}, nil},
		{"static", "static", map[string]string{"index.html": "hi"}, []string{"--static"}},
		{"dockerfile", "dockerfile", appDirFiles, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeDeployDir(t, tc.files)
			var sent map[string]any
			srv := previewServer(t, dir, "active", "", &sent)
			args := append([]string{"deploy", dir, "--preview=try-1", "--yes", "--api-url", srv.URL, "--token", "tok"}, tc.args...)
			if code, out, errOut := runDeployCLI(args, nil); code != exitOK || strings.TrimSpace(out) != "https://preview.example.test" {
				t.Fatalf("exit = %d, stdout = %q, stderr = %s", code, out, errOut)
			}
			if build, _ := sent["build"].(map[string]any); build["type"] != tc.wantType {
				t.Fatalf("build = %v, want type %q", sent["build"], tc.wantType)
			}
		})
	}
}

// An app of several services answers 404 on its own name and is found through its group.
func TestDeployPreview_GroupedAppAndUnknownApp(t *testing.T) {
	for _, known := range []bool{true, false} {
		dir := writeDeployDir(t, map[string]string{"compose.yaml": "services:\n  web:\n    image: nginx:1.27\n"})
		var sent map[string]any
		inner := previewServer(t, dir, "active", "", &sent)
		app := "/api/v1/apps/" + filepath.Base(dir)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == app, r.URL.Path == app+"/group" && !known:
				http.Error(w, `{"error":"app not found"}`, http.StatusNotFound)
			case r.URL.Path == app+"/group":
				_, _ = w.Write([]byte(`{"services":[]}`))
			default:
				inner.Config.Handler.ServeHTTP(w, r)
			}
		}))
		code, _, errOut := runDeployCLI([]string{"deploy", dir, "--preview=try-1", "--yes", "--api-url", srv.URL, "--token", "tok"}, nil)
		srv.Close()
		if known && (code != exitOK || sent["name"] != "try-1") {
			t.Fatalf("grouped app: exit = %d, sent = %v, stderr = %s", code, sent, errOut)
		}
		if !known && (code == exitOK || sent != nil || !strings.Contains(errOut, "does not exist yet")) {
			t.Fatalf("unknown app: exit = %d, sent = %v, stderr = %s", code, sent, errOut)
		}
	}
}

func TestDeployPreview_Zip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my-site")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("index.html")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("hi"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+".zip", buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	srv := previewServer(t, dir, "active", "", &sent)
	code, _, errOut := runDeployCLI([]string{"deploy", dir + ".zip", "--preview=try-1", "--yes", "--api-url", srv.URL, "--token", "tok"}, nil)
	if build, _ := sent["build"].(map[string]any); code != exitOK || build["type"] != "static" {
		t.Fatalf("exit = %d, sent = %v, stderr = %s", code, sent, errOut)
	}
}

func TestPreviewImages(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []string
		ok   bool
	}{
		{"one image", []string{"ghcr.io/acme/web:1"}, true},
		{"one per service", []string{"web=ghcr.io/acme/web:1", "api=ghcr.io/acme/api:1"}, true},
		{"two plain images", []string{"a:1", "b:1"}, false},
		{"plain then named", []string{"a:1", "web=b:1"}, false},
		{"named then plain", []string{"web=b:1", "a:1"}, false},
		{"same service twice", []string{"web=a:1", "web=b:1"}, false},
		{"no service name", []string{"=a:1"}, false},
		{"no image", []string{"web="}, false},
	} {
		var p previewImages
		var err error
		for _, v := range tc.in {
			if err = p.Set(v); err != nil {
				break
			}
		}
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok = %v", tc.name, err, tc.ok)
		}
	}
}

func TestAppsPreviewsCreate_SendsImagePerService(t *testing.T) {
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(previewEnvironmentResource{PRNumber: 7, PreviewAppID: "shop-pr-7", Status: "active"})
	}))
	defer srv.Close()
	runCLIExpectOK(t, []string{"apps", "previews", "create", "shop", "--pr", "7", "--image", "web=img:1", "--image", "api=img:2", "--api-url", srv.URL})
	images, _ := sent["images"].(map[string]any)
	if _, single := sent["image"]; single || len(images) != 2 || images["web"] != "img:1" || images["api"] != "img:2" {
		t.Fatalf("request = %v", sent)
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

func TestPrintPreviewResultNoURL(t *testing.T) {
	for _, note := range []string{"", "no URL: no service has a domain"} {
		var stdout, stderr bytes.Buffer
		printPreviewResult(&stdout, &stderr, "lr", previewDeployResult{App: "web", Name: "try", Status: "active", Note: note})
		if !strings.Contains(stderr.String(), "lr settings ingress set --apps-base-domain") {
			t.Errorf("note %q: stderr = %q, want the command", note, stderr.String())
		}
	}
}
