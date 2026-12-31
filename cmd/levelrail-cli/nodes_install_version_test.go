package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAgentReleaseVersionPinsTheInstaller(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		want       string
	}{
		{"release", `{"current_version":"2.1.0"}`, http.StatusOK, "v2.1.0"},
		{"prefixed rc", `{"current_version":"v2.1.0-rc.1"}`, http.StatusOK, "v2.1.0-rc.1"},
		{"dev", `{"current_version":"dev"}`, http.StatusOK, ""},
		{"commit build", `{"current_version":"v2.1.0-4-gabc1234"}`, http.StatusOK, ""},
		{"shell text", `{"current_version":"2.1.0;id"}`, http.StatusOK, ""},
		{"unreadable", `{}`, http.StatusForbidden, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			got := agentReleaseVersion(apiClientFromFlags("lr", srv.URL, "t", "", envMap()))
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			var out bytes.Buffer
			printInstallAgentScript(&out, apiclient.CreateNodeJoinTokenResponse{Token: "tok", ControlPlaneAddr: "cp:9443"}, installAgentOpts{Version: got})
			if pinned := strings.Contains(out.String(), "--version "); pinned != (tc.want != "") {
				t.Fatalf("--version present = %v in %q", pinned, out.String())
			}
		})
	}
}

func TestAgentReleaseVersionGivesUpOnAHangingServer(t *testing.T) {
	old := agentVersionTimeout
	agentVersionTimeout = 50 * time.Millisecond
	t.Cleanup(func() { agentVersionTimeout = old })
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)

	done := make(chan string, 1)
	go func() { done <- agentReleaseVersion(apiClientFromFlags("lr", srv.URL, "t", "", envMap())) }()
	select {
	case got := <-done:
		if got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("agentReleaseVersion did not time out")
	}
}
