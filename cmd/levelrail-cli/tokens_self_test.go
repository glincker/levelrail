package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokensRevokeSelfUsesBearerOnly(t *testing.T) {
	var gotMethod, gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)

	var stdout, stderr bytes.Buffer
	args := []string{"tokens", "revoke", "--self", "--token", "tok", "--api-url", srv.URL}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d (stderr=%q)", got, stderr.String())
	}
	if gotMethod != http.MethodDelete || gotPath != "/api/v1/auth/tokens/self" || gotAuth != "Bearer tok" {
		t.Errorf("request = %s %s auth %q", gotMethod, gotPath, gotAuth)
	}
	stderr.Reset()
	args = []string{"tokens", "revoke", "--self", "abc", "--token", "tok", "--api-url", srv.URL}
	if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitValidation {
		t.Errorf("--self with an id: exit = %d, want %d", got, exitValidation)
	}
}
