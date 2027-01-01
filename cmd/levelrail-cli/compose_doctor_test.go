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

func TestComposeDoctorPrintsCodeServiceAndFix(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"valid":false,"services":[],"findings":[{"code":"build","service":"web","message":"no source","blocking":true,"fixes":[{"id":"use_image","label":"Use a prebuilt image"}]}]}`))
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.WriteFile(file, []byte("services:\n  web:\n    build: .\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	code := runComposeDoctor("cli", []string{file, "--api-url", srv.URL, "--token", "t"}, &out, &errOut, env)
	if code != exitValidation {
		t.Fatalf("code %d, err %q", code, errOut.String())
	}
	for _, want := range []string{"[build] web: no source", "fix use_image: Use a prebuilt image"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %q omits %q", out.String(), want)
		}
	}
}
