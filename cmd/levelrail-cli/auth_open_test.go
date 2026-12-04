package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthOpen(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/auth/sign-in-links" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"url":"https://dash.example.com/login#session_link=one-time","expires_in":120,"abilities":["read"]}`))
	}))
	defer srv.Close()
	var opened string
	openBrowserFunc = func(_ context.Context, u string) error { opened = u; return nil }
	t.Cleanup(func() { openBrowserFunc = openBrowser })

	stdout, _ := runCLIExpectOK(t, []string{"auth", "open", "--api-url", srv.URL})
	if !strings.HasSuffix(opened, "#session_link=one-time") || strings.Contains(stdout, "one-time") {
		t.Fatalf("opened = %q, stdout = %q", opened, stdout)
	}
	for _, flag := range []string{"--json", "--print"} {
		opened = ""
		stdout, _ = runCLIExpectOK(t, []string{"auth", "open", "--api-url", srv.URL, flag})
		if opened != "" || !strings.Contains(stdout, "#session_link=one-time") {
			t.Fatalf("%s: opened = %q, stdout = %q", flag, opened, stdout)
		}
	}
}
