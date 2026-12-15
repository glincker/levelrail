package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_DatabasesExtensions(t *testing.T) {
	var gotMethod, gotURI string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotURI = r.Method, r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"database":"pg","extensions":[{"name":"vector","default_version":"0.8.0","installed":true,"installed_version":"0.8.0","comment":"vector type"}],"name":"vector","installed_version":"0.8.0"}`))
	}))
	t.Cleanup(srv.Close)

	stdout, _ := runCLIExpectOK(t, []string{"databases", "extensions", "list", "pg", "--api-url", srv.URL})
	if gotMethod != http.MethodGet || !strings.Contains(stdout, "vector") {
		t.Errorf("list = %s %q", gotMethod, stdout)
	}
	runCLIExpectOK(t, []string{"databases", "extensions", "enable", "pg", "vector", "--api-url", srv.URL})
	if gotMethod != http.MethodPut || gotURI != "/api/v1/databases/pg/extensions/vector" {
		t.Errorf("enable = %s %s", gotMethod, gotURI)
	}
	var out, errb strings.Builder
	if code := run("levelrail-cli-test", []string{"databases", "extensions", "disable", "pg", "vector", "--api-url", srv.URL}, &out, &errb, envMap()); code != exitUsage {
		t.Fatalf("disable without --yes exit = %d", code)
	}
	runCLIExpectOK(t, []string{"databases", "extensions", "disable", "pg", "vector", "--cascade", "--yes", "--api-url", srv.URL})
	if gotMethod != http.MethodDelete || gotURI != "/api/v1/databases/pg/extensions/vector?cascade=true" {
		t.Errorf("disable = %s %s", gotMethod, gotURI)
	}
}
