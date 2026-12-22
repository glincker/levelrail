package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServerLinksGrantsAndInvitation(t *testing.T) {
	var path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		path, body = r.Method+" "+r.URL.Path, string(b)
		_, _ = w.Write([]byte(`{"id":"lnk_1","state":"active","grants":[]}`))
	}))
	defer srv.Close()
	prevPrompt, prevIn := promptHidden, stdinSource
	promptHidden = func(io.Writer, string) (string, error) { return "pw", nil }
	t.Cleanup(func() { promptHidden, stdinSource = prevPrompt, prevIn })
	run := func(args ...string) int {
		path, body = "", ""
		stdinSource = strings.NewReader("the-invitation\n")
		var out, errOut bytes.Buffer
		return runServerLinks("levelrail-cli", append(args, "--api-url", srv.URL, "--token", "t"), &out, &errOut, func(string) (string, bool) { return "", false })
	}
	for _, tc := range []struct {
		name string
		args []string
		code int
		path string
		body string
	}{
		{"deploy asks by default", []string{"grants", "lnk_1", "--status", "p1", "--deploy", "web", "--deploy", "api:auto"}, exitOK, "PUT /api/v1/server-links/lnk_1/grants",
			`"grants":[{"kind":"status","target":"p1"},{"kind":"deploy-existing","target":"web","mode":"ask"},{"kind":"deploy-existing","target":"api","mode":"auto"}]`},
		{"none clears", []string{"grants", "lnk_1", "--none"}, exitOK, "PUT /api/v1/server-links/lnk_1/grants", `"grants":[]`},
		{"no flags sends nothing", []string{"grants", "lnk_1"}, exitUsage, "", ""},
		{"status asks the other server", []string{"status", "lnk_1"}, exitOK, "GET /api/v1/server-links/lnk_1/status", ""},
		{"unknown mode sends nothing", []string{"grants", "lnk_1", "--deploy", "web:always"}, exitUsage, "", ""},
		{"confirm without a terminal needs the phrase", []string{"confirm", "lnk_1"}, exitUsage, "", ""},
		{"confirm grants nothing by default", []string{"confirm", "lnk_1", "--phrase", "alpha bravo"}, exitOK, "POST /api/v1/server-links/lnk_1/confirm", `"phrase":"alpha bravo","grants":[]`},
		{"invitation from stdin", []string{"accept", "--name", "nas", "--invitation-file", "-"}, exitOK, "POST /api/v1/server-links/accept", `"invitation":"the-invitation"`},
	} {
		if code := run(tc.args...); code != tc.code || path != tc.path || !strings.Contains(body, tc.body) {
			t.Errorf("%s: exit %d, %q %s", tc.name, code, path, body)
		}
	}
}
