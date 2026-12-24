package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTokensRevokeSingleDryRunSendsNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("dry run sent %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()
	var out, errb bytes.Buffer
	code := runTokensRevoke("lr", []string{"abc", "--dry-run", "--json", "--api-url", srv.URL, "--token", "t"}, &out, &errb, noEnv, strings.NewReader(""))
	var got struct {
		DryRun bool   `json:"dry_run"`
		Method string `json:"method"`
		Path   string `json:"path"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("code=%d stdout=%q stderr=%q: %v", code, out.String(), errb.String(), err)
	}
	if code != exitOK || !got.DryRun || got.Method != http.MethodDelete || got.Path != "/api/v1/auth/tokens/abc" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out.String(), errb.String())
	}
}
