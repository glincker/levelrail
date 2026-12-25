package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBareInvocation(t *testing.T) {
	setTestHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	old, oldCI := homeIsTerminal, forceCI
	defer func() { homeIsTerminal, forceCI = old, oldCI }()
	forceCI = false

	rejected := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer rejected.Close()

	cases := []struct {
		name     string
		tty      bool
		env      map[string]string
		wantCode int
		want     string
	}{
		{name: "script keeps usage", wantCode: exitUsage},
		{name: "signed out", tty: true, wantCode: exitOK, want: "not signed in"},
		{name: "rejected token", tty: true, wantCode: exitOK, want: "login",
			env: map[string]string{"APP_API_URL": rejected.URL, "APP_API_TOKEN": "t"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			homeIsTerminal = func(io.Writer) bool { return tc.tty }
			var out, errOut strings.Builder
			lookup := func(k string) (string, bool) { v, ok := tc.env[k]; return v, ok }
			if got := run("levelrail-cli", nil, &out, &errOut, lookup); got != tc.wantCode {
				t.Fatalf("exit = %d, want %d, stderr %q", got, tc.wantCode, errOut.String())
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Errorf("stdout = %q, want %q", out.String(), tc.want)
			}
		})
	}
}
