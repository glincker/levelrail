package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestTailscaleConnectReadsKeyFromStdin(t *testing.T) {
	var got apiclient.UpdateTailscaleRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/v1/settings/tailscale" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"mode":"container","status":"connecting","serves":[{"target":"dashboard","port":443,"url":"https://box.t.ts.net"}]}`))
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	args := []string{"connect", "--auth-key-stdin", "--tags", "tag:server", "--api-url", srv.URL}
	code := runTailscale("cli", args, &out, &errOut, func(string) (string, bool) { return "", false }, strings.NewReader("tskey-auth-kTEST-hiddenpart\n"))
	if code != exitOK || got.AuthKey != "tskey-auth-kTEST-hiddenpart" || got.Tags == nil || len(*got.Tags) != 1 {
		t.Fatalf("code %d, request %+v, stderr %s", code, got, errOut.String())
	}
	if s := out.String(); !strings.Contains(s, "https://box.t.ts.net (tailnet only)") || strings.Contains(s, "hiddenpart") {
		t.Errorf("stdout = %s", s)
	}
}
