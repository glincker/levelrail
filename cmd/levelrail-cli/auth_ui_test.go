package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthUICommands(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		_, _ = w.Write([]byte(`{"mode":"home","layout":{"v":1}}`))
	}))
	defer srv.Close()
	for _, args := range [][]string{
		{"mode", "set", "--api-url", srv.URL, "--token", "t", "home"},
		{"mode", "reset", "--api-url", srv.URL, "--token", "t"},
		{"layout", "set", "--api-url", srv.URL, "--token", "t", "--file", "-"},
		{"layout", "get", "--api-url", srv.URL, "--token", "t", "--json"},
	} {
		var out, errOut bytes.Buffer
		if code := runAuthUI("cli", args, &out, &errOut, func(string) (string, bool) { return "", false }, strings.NewReader(`{"v":1}`)); code != exitOK {
			t.Fatalf("%v = %d %s", args, code, errOut.String())
		}
	}
	want := "PUT /api/v1/me/preferences/ui-mode,DELETE /api/v1/me/preferences/ui-mode,PUT /api/v1/me/preferences/layout,GET /api/v1/me/preferences/layout"
	if strings.Join(got, ",") != want {
		t.Errorf("calls = %v", got)
	}
}
