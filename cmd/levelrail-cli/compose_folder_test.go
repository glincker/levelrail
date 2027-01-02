package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func composeProject(t *testing.T) string {
	t.Helper()
	return writeDeployDir(t, map[string]string{
		"compose.yaml":   "services:\n  web:\n    build: .\n",
		"Dockerfile":     "FROM scratch",
		".env":           "TOKEN=hunter2",
		"certs/tls.key":  "hunter2",
		"deploy/values":  "MODE=hunter2",
		"deploy/alt.yml": "services: {}\n",
	})
}

// uploadedNames reads the multipart body the way the server does.
func uploadedNames(t *testing.T, r *http.Request) (request string, names []string) {
	t.Helper()
	mr, err := r.MultipartReader()
	if err != nil {
		t.Error(err)
		return "", nil
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return request, names
		}
		if err != nil {
			t.Error(err)
			return request, names
		}
		if part.FormName() == "request" {
			b, _ := io.ReadAll(part)
			request = string(b)
			continue
		}
		gz, err := gzip.NewReader(part)
		if err != nil {
			t.Error(err)
			return request, names
		}
		tr := tar.NewReader(gz)
		for h, err := tr.Next(); err == nil; h, err = tr.Next() {
			names = append(names, h.Name)
		}
	}
}

func TestComposeDeployFolder(t *testing.T) {
	dir := composeProject(t)
	var request, path string
	var names, contentTypes []string
	reply := `{"log":"step 1/1"}` + "\n{}\n" + `{"done":true,"status":200,"body":{"app_id":"shop","revision":1,"services":[{"name":"shop-web","image":"shop-web:abc"}]}}` + "\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		contentTypes = append(contentTypes, r.Header.Get("Content-Type"))
		request, names = uploadedNames(t, r)
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	deploy := func() (int, string, string) {
		var stdout, stderr bytes.Buffer
		args := []string{"compose", "deploy", "shop", "--dir", dir, "--env-file", filepath.Join(dir, "deploy", "values"), "--yes", "--api-url", srv.URL}
		return run("lr", args, &stdout, &stderr, envMap()), stdout.String(), stderr.String()
	}

	code, stdout, stderr := deploy()
	if code != exitOK || path != "/api/v1/apps/shop/compose/upload" || !strings.Contains(stdout, "shop: revision 1") || !strings.Contains(stderr, "step 1/1") {
		t.Fatalf("exit %d, path %q, stdout %q, stderr %q", code, path, stdout, stderr)
	}
	if want := []string{"Dockerfile", "compose.yaml", "deploy/alt.yml"}; !slices.Equal(names, want) {
		t.Fatalf("uploaded %v, want %v", names, want)
	}
	if request != `{"compose_path":"compose.yaml","variables":{"MODE":"hunter2"}}` {
		t.Fatalf("request = %s", request)
	}
	if strings.Contains(stdout+stderr, "hunter2") {
		t.Fatalf("a value was printed: %q %q", stdout, stderr)
	}

	// An approval held for a request only releases an identical retry.
	reply = `{"done":true,"status":422,"body":{"error":"secret scan blocked"}}` + "\n"
	code, _, stderr = deploy()
	if code == exitOK || !strings.Contains(stderr, "secret scan blocked") {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if contentTypes[0] != contentTypes[1] {
		t.Fatalf("boundary changed between identical uploads: %v", contentTypes)
	}

	reply = `{"log":"step 1/1"}` + "\n"
	if code, _, stderr = deploy(); code == exitOK || !strings.Contains(stderr, "connection ended") {
		t.Fatalf("cut stream: exit %d, stderr %q", code, stderr)
	}
}

func TestComposeDeployFolderSendsNothing(t *testing.T) {
	dir := composeProject(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/compose/preview" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"valid":true,"services":[]}`))
	}))
	defer srv.Close()
	tests := []struct {
		name string
		args []string
		exit int
		want string
	}{
		{"dry run", []string{"--dir", dir, "--dry-run"}, exitOK, "held back: .env, certs/tls.key"},
		{"compose file that is held back", []string{"--dir", dir, "-f", ".env"}, exitValidation, "no compose file to send"},
		{"compose file outside", []string{"--dir", dir, "-f", "../compose.yaml"}, exitValidation, "no compose file to send"},
		{"profiles", []string{"--dir", dir, "--profile-name", "debug"}, exitValidation, "do not work with --dir"},
		{"missing folder", []string{"--dir", filepath.Join(dir, "nope")}, exitValidation, "not a directory"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run("lr", append([]string{"compose", "deploy", "shop", "--api-url", srv.URL}, tt.args...), &stdout, &stderr, envMap())
			if code != tt.exit || !strings.Contains(stderr.String(), tt.want) {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}
