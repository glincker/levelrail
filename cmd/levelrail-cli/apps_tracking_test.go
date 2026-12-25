package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_AppsTrackingConnectReadsTheKeyFromStdin(t *testing.T) {
	var got apiclient.CreateTrackingConnectionRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(apiclient.TrackingConnection{Name: "errors", BaseURL: got.BaseURL})
	}))
	t.Cleanup(srv.Close)
	args := []string{"connect", "glitchtip", "--name", "errors", "--url", "https://e.example.com", "--shared", "--key-stdin", "--api-url", srv.URL}
	var out strings.Builder
	if code := runAppsTracking("cli", args, strings.NewReader("s3cret\n"), &out, io.Discard, envMap()); code != exitOK {
		t.Fatalf("exit = %d", code)
	}
	if got.APIKey != "s3cret" || got.Provider != "glitchtip" || !got.Shared || strings.Contains(out.String(), "s3cret") {
		t.Errorf("request = %+v, output = %q", got, out.String())
	}
	if code := runAppsTracking("cli", []string{"connect", "glitchtip", "--api-url", srv.URL}, strings.NewReader(""), io.Discard, io.Discard, envMap()); code != exitUsage {
		t.Errorf("no key exit = %d, want %d", code, exitUsage)
	}
}

func TestRun_AppsTrackingStatusAndTest(t *testing.T) {
	two := 2
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		link := apiclient.AppTrackingLink{ID: "l1", ProviderName: "GlitchTip", Connection: "errors", ProjectName: "bad\x1b[2J", Releases: []apiclient.TrackingRelease{{DeployID: "d2", Status: "sent"}, {DeployID: "d1", Status: "sent", NewErrors: &two}}}
		if r.Method == http.MethodPost {
			link.EventError = "refused"
			_ = json.NewEncoder(w).Encode(link)
			return
		}
		_ = json.NewEncoder(w).Encode(apiclient.AppTracking{Links: []apiclient.AppTrackingLink{link}})
	}))
	t.Cleanup(srv.Close)
	out, _ := runCLIExpectOK(t, []string{"apps", "tracking", "status", "web", "--api-url", srv.URL})
	if !strings.Contains(out, "2 new errors") || !strings.Contains(out, "not known") || strings.Contains(out, "\x1b") {
		t.Errorf("status = %q", out)
	}
	if code := run("cli", []string{"apps", "tracking", "test", "web", "--api-url", srv.URL}, io.Discard, io.Discard, envMap()); code != exitCheckFailed {
		t.Errorf("failed event exit = %d, want %d", code, exitCheckFailed)
	}
	if code := run("cli", []string{"apps", "tracking", "attach", "web", "gone", "--api-url", srv.URL}, io.Discard, io.Discard, envMap()); code != exitValidation {
		t.Errorf("unknown connection exit = %d, want %d", code, exitValidation)
	}
}
