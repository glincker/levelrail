package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestRun_DatabasesAppLogins(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.RequestURI())
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"name":"shop","password":"pw-once"}`)
	}))
	defer srv.Close()
	old := stdinSource
	defer func() { stdinSource = old }()
	stdinSource = strings.NewReader("wrong\n")

	stdout, _ := runCLIExpectOK(t, []string{"databases", "users", "app-login-create", "db", "shop", "--api-url", srv.URL})
	if !strings.Contains(stdout, "pw-once") {
		t.Errorf("stdout = %q, want the password", stdout)
	}
	var out, errOut strings.Builder
	if code := run("levelrail-cli", []string{"databases", "users", "app-login-delete", "db", "shop", "--api-url", srv.URL}, &out, &errOut, func(string) (string, bool) { return "", false }); code == exitOK {
		t.Error("delete without the typed name succeeded")
	}
	runCLIExpectOK(t, []string{"databases", "users", "app-login-delete", "db", "shop", "--confirm", "shop", "--api-url", srv.URL})

	want := []string{"POST /api/v1/databases/db/app-logins", "DELETE /api/v1/databases/db/app-logins/shop?confirm=shop"}
	if !slices.Equal(got, want) {
		t.Errorf("requests = %v, want %v", got, want)
	}
}
