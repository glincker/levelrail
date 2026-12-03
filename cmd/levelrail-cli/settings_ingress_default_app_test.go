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

func TestSettingsIngressDefaultApp(t *testing.T) {
	var method string
	var req apiclient.DefaultAppRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/settings/ingress/default-app" {
			t.Errorf("path = %s", r.URL.Path)
		}
		method = r.Method
		if r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&req)
		}
		_ = json.NewEncoder(w).Encode(apiclient.DefaultAppResource{App: "web", Routed: true, URLs: []string{"http://203.0.113.7"}})
	}))
	defer srv.Close()
	none := func(string) (string, bool) { return "", false }
	run := func(args ...string) (int, string) {
		var stdout, stderr bytes.Buffer
		code := runSettingsIngress("lr", append(args, "--api-url", srv.URL, "--token", "t"), &stdout, &stderr, none)
		return code, stdout.String() + stderr.String()
	}
	code, out := run("default-app", "set", "web", "--confirm-weakening")
	if code != exitOK || method != http.MethodPut || req.App != "web" || !req.ConfirmWeakening || !strings.Contains(out, "http://203.0.113.7") {
		t.Fatalf("set: code %d method %s req %+v out %q", code, method, req, out)
	}
	if code, out = run("default-app", "clear"); code != exitOK || method != http.MethodDelete {
		t.Fatalf("clear: code %d method %s out %q", code, method, out)
	}
	if code, out = run("default-app"); code != exitOK || method != http.MethodGet {
		t.Fatalf("show: code %d method %s out %q", code, method, out)
	}
	var stdout, stderr bytes.Buffer
	if code = runSettingsIngress("lr", []string{"default-app", "set"}, &stdout, &stderr, none); code != exitUsage {
		t.Fatalf("set without a name: code %d", code)
	}
}
