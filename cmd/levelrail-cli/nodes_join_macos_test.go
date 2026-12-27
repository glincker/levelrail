package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_NodesJoinMacOSCommand(t *testing.T) {
	const mac = "brew install example/agent\nAPP_JOIN_TOKEN=tok agent"
	for _, tc := range []struct {
		name, macos string
	}{
		{"feature on", mac},
		{"feature off", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeJSONResp(w, http.StatusCreated, apiclient.CreateNodeJoinTokenResponse{Token: "tok", JoinCommands: &apiclient.JoinCommands{
					Docker: "docker run agent", Binary: "sudo agent", MacOS: tc.macos,
				}})
			}))
			defer srv.Close()
			stdout, _ := runCLIExpectOK(t, []string{"nodes", "join-token", "--api-url", srv.URL})
			on := tc.macos != ""
			for _, want := range []string{mac, "press Ctrl-C and run: brew services start "} {
				if strings.Contains(stdout, want) != on {
					t.Errorf("stdout contains %q = %v, want %v: %q", want, !on, on, stdout)
				}
			}
		})
	}
}
