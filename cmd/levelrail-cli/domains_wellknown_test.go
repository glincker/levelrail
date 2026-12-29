package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_DomainsWellKnownSet_RendersSecurityTxt(t *testing.T) {
	var gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.Method + " " + r.URL.Path
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.DomainWellKnownResource{Domain: "app.example.com", Files: []apiclient.DomainWellKnownFile{{Kind: "security.txt", Content: "x", URL: "https://app.example.com/.well-known/security.txt"}}})
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"domains", "well-known", "set", "web", "app.example.com", "security.txt", "--contact", "sec@example.com", "--api-url", srv.URL})
	if gotPath != "PUT /api/v1/apps/web/domains/app.example.com/well-known/security.txt" {
		t.Errorf("request = %q", gotPath)
	}
	if !strings.Contains(gotBody, "Contact: mailto:sec@example.com") || !strings.Contains(gotBody, "Expires: ") {
		t.Errorf("body = %q, want a rendered security.txt", gotBody)
	}
	if !strings.Contains(stdout, "security.txt: 1 bytes") {
		t.Errorf("stdout = %q", stdout)
	}
}
