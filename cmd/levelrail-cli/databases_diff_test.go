package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDatabasesDiffSQLAndExitCode(t *testing.T) {
	body := `{"database":"prod","with":"staging","summary":{"added":0,"removed":1,"changed":0},"changes":[{"object":"table","kind":"removed","schema":"public","name":"old","data_loss":true}],"sql":"DROP TABLE x;\n"}`
	var method, uri string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, uri = r.Method, r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	diff := func(extra ...string) (string, int) {
		var out, errOut bytes.Buffer
		code := run("levelrail-cli-test", append([]string{"databases", "diff", "prod", "staging", "--api-url", srv.URL}, extra...), &out, &errOut, envMap())
		return out.String(), code
	}
	out, code := diff()
	if code != exitOK || !strings.Contains(out, "- table public.old  (data loss)") {
		t.Fatalf("plain = %d %q", code, out)
	}
	if method != http.MethodGet || uri != "/api/v1/databases/prod/schema-compare?with=staging" {
		t.Fatalf("request = %s %s", method, uri)
	}
	if out, code = diff("--sql", "--exit-code"); code != exitSchemaDiffers || !strings.HasPrefix(out, "DROP TABLE x;") {
		t.Fatalf("sql = %d %q", code, out)
	}
	body = `{"database":"prod","with":"staging","summary":{},"changes":[],"sql":""}`
	if _, code = diff("--exit-code"); code != exitOK {
		t.Fatalf("equal schemas = %d", code)
	}
}
