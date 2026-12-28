package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_TokensRevoke_RefusalShowsServerReason(t *testing.T) {
	const reason = "a token can only revoke itself; use a signed-in session to revoke others"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"` + reason + `"}`))
	}))
	t.Cleanup(srv.Close)
	env := func(k string) (string, bool) {
		switch k {
		case envLevelrailToken:
			return "env-tok", true
		case "CI":
			return "true", true
		}
		return "", false
	}
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{"tokens", "revoke", "tok_1", "--api-url", srv.URL}, &stdout, &stderr, env)
	if code == exitOK || !strings.Contains(stderr.String(), reason) {
		t.Fatalf("code = %d stderr = %q, want the refusal reason", code, stderr.String())
	}
}

func TestErrorNextStepForForeignServerDoesNotNameTheAppsList(t *testing.T) {
	for _, msg := range []string{
		"server returned 404: 404 page not found",
		"server returned 404: <html><title>404 Not Found</title></html>",
		`server returned 404: {"message":"Not Found"}`,
		"server returned 404: Not Found",
		"server returned 404: (empty response body)",
	} {
		got := errorNextStepFor(http.StatusNotFound, msg)
		if strings.Contains(got, "apps list") || !strings.Contains(got, "--api-url") {
			t.Errorf("%q: next = %q", msg, got)
		}
	}
	if got := errorNextStepFor(http.StatusNotFound, "server returned 404: app not found"); !strings.Contains(got, "apps list") {
		t.Errorf("missing app: next = %q", got)
	}
}
