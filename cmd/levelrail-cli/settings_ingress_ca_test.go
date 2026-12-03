package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestSettingsIngressCA(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/settings/ingress/ca-root" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(apiclient.IngressCARootResource{Certificate: "PEMBODY\n", SHA256Fingerprint: "AB:CD", Subject: "Local CA"})
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "ca.crt")
	var stdout, stderr bytes.Buffer
	code := runSettingsIngress("lr", []string{"ca", "--out", file, "--api-url", srv.URL, "--token", "t"}, &stdout, &stderr, func(string) (string, bool) { return "", false })
	if code != exitOK || !strings.Contains(stdout.String(), "AB:CD") {
		t.Fatalf("code %d out %q err %q", code, stdout.String(), stderr.String())
	}
	b, err := os.ReadFile(file) //nolint:gosec // temp file written by this test
	if err != nil || string(b) != "PEMBODY\n" {
		t.Fatalf("file %q %v", b, err)
	}
}
