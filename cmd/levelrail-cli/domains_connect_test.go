package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func runDomainsConnectCLI(t *testing.T, h http.HandlerFunc, args ...string) (int, string, string) {
	t.Helper()
	srv := httptest.NewServer(h)
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	full := append([]string{"domains", "connect"}, args...)
	full = append(full, "--api-url", srv.URL)
	code := run("levelrail-cli-test", full, &stdout, &stderr, envMap())
	return code, stdout.String(), stderr.String()
}

func dcHandler(t *testing.T, dnsOK bool, conflict bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/dns/connect/start"):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if conflict && body["confirm"] != true {
				writePD(w, http.StatusConflict, map[string]any{"needs_confirm": true, "kind": "app", "conflicts": []map[string]string{{"type": "A", "name": "app.example.com", "value": "198.51.100.9"}}})
				return
			}
			writePD(w, 200, map[string]any{"url": "https://signer.example.net/dc/start?x=1", "provider_name": "Fake DNS", "kind": body["kind"]})
		case strings.HasSuffix(r.URL.Path, "/dns/connect/status"):
			writePD(w, 200, map[string]any{"enabled": true, "available": true, "dns_ok": dnsOK})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}
}

func TestDomainsConnectPrintsURLWhenNoBrowser(t *testing.T) {
	old := openBrowserFunc
	openBrowserFunc = func(context.Context, string) error { return http.ErrNotSupported }
	defer func() { openBrowserFunc = old }()
	code, out, errOut := runDomainsConnectCLI(t, dcHandler(t, true, false), "app.example.com")
	if code != exitOK || !strings.Contains(out, "https://signer.example.net/dc/start?x=1") || !strings.Contains(out, "DNS check passed") {
		t.Fatalf("exit %d out=%q err=%q", code, out, errOut)
	}
}

func TestDomainsConnectTimeoutExitsNonZero(t *testing.T) {
	code, out, errOut := runDomainsConnectCLI(t, dcHandler(t, false, false), "app.example.com", "--no-open", "--timeout", "1s")
	if code != exitCheckFailed || !strings.Contains(out, "https://signer.example.net") || !strings.Contains(errOut, "did not pass") {
		t.Fatalf("exit %d out=%q err=%q", code, out, errOut)
	}
}

func TestDomainsConnectConflictAndJSON(t *testing.T) {
	code, _, errOut := runDomainsConnectCLI(t, dcHandler(t, true, true), "app.example.com", "--no-open")
	if code == exitOK || !strings.Contains(errOut, "198.51.100.9") || !strings.Contains(errOut, "--confirm") {
		t.Fatalf("exit %d err=%q", code, errOut)
	}
	code, out, _ := runDomainsConnectCLI(t, dcHandler(t, true, true), "app.example.com", "--confirm", "--json")
	var got domainsConnectResult
	if code != exitOK || json.Unmarshal([]byte(out), &got) != nil || !got.DNSOK || got.URL == "" {
		t.Fatalf("json exit %d out=%q", code, out)
	}
}
