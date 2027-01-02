package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStatusPagePagesCommands(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(body)))
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`[{"id":"sp_1","slug":"acme","title":"Acme"}]`))
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = w.Write([]byte(`{"id":"sp_1","slug":"acme","public_path":"/public/status/p/acme"}`))
		}
	}))
	defer srv.Close()
	env := func(string) (string, bool) { return "", false }
	for _, args := range [][]string{
		{"pages", "add", "--slug", "acme", "--enable"},
		{"pages", "set", "acme", "--remove-password"},
		{"pages", "components", "acme", "--none"},
		{"pages", "delete", "acme"},
	} {
		var out, errOut bytes.Buffer
		args = append(args, "--api-url", srv.URL, "--token", "t")
		if code := runStatusPage("levelrail", args, &out, &errOut, env); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, errOut.String())
		}
	}
	got := strings.Join(calls, "\n")
	for _, want := range []string{
		`POST /api/v1/status-page/pages {"slug":"acme","enabled":true}`,
		`PUT /api/v1/status-page/pages/sp_1 {"password":""}`,
		`PUT /api/v1/status-page/pages/sp_1/components {"component_ids":[]}`,
		`DELETE /api/v1/status-page/pages/sp_1`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}
