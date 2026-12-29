package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_AppsURLsShowsViaAndNextStep(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/urls" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"app":"web","running":true,"next_action":"set_apps_domain",
"addresses":[{"kind":"lan","host":"100.101.1.2","port":3333,"url":"http://100.101.1.2:3333","reachable_hint":"reachable","via":"tailnet"}]}`))
	}))
	defer srv.Close()
	out, _ := runCLIExpectOK(t, []string{"apps", "urls", "web", "--api-url", srv.URL})
	for _, want := range []string{"VIA", "tailnet", "next: set an apps base domain"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestRun_AppsURLsTemporaryAddressOff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/apps/web/urls":
			_, _ = w.Write([]byte(`{"app":"web","running":true,"next_action":"turn_on_names","addresses":[]}`))
		case "/api/v1/apps/web/auto-host":
			_, _ = w.Write([]byte(`{"enabled":false}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	out, _ := runCLIExpectOK(t, []string{"apps", "urls", "web", "--api-url", srv.URL})
	for _, want := range []string{"apps auto-host web --on", "next: turn on automatic names"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestRun_AppsURLsMarksAutomaticBackup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/apps/web/urls" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"app":"web","running":true,"addresses":[
{"kind":"domain","host":"a.example.com","url":"https://a.example.com","reachable_hint":"unknown","via":"custom_domain"},
{"kind":"domain","host":"web.203-0-113-5.sslip.io","url":"https://web.203-0-113-5.sslip.io","reachable_hint":"unknown","via":"auto_dns"}]}`))
	}))
	defer srv.Close()
	out, _ := runCLIExpectOK(t, []string{"apps", "urls", "web", "--api-url", srv.URL})
	if !strings.Contains(out, "auto_dns (backup)") {
		t.Fatalf("automatic address not marked as backup:\n%s", out)
	}
}
