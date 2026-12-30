package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInvitesCreateRefusesAndSendsNothing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runInvites("levelrail-cli", []string{"create", "--email", "a@x.test", "--role", "viewer", "--api-url", srv.URL, "--token", "t"}, &out, &errOut, func(string) (string, bool) { return "", false })
	if code == exitOK {
		t.Errorf("code = %d, want a failure", code)
	}
	for _, want := range []string{"Settings, Users", "teams invites create"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("stderr %q does not name %q", errOut.String(), want)
		}
	}
}
