package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_NetworkMeshAddresses(t *testing.T) {
	list := apiclient.AgentAddresses{
		Current: "cp.example.com", Target: "cp.example.com:9443", EnvVar: "APP_CONTROL_PLANE_ADDR",
		Old: []apiclient.AgentOldAddress{{Address: "203.0.113.10", Using: []string{"alpha"}, Confirm: "c0nf"}},
		Servers: []apiclient.AgentAddressServer{
			{ID: "a", Name: "alpha", State: "old", Address: "203.0.113.10", Command: "sudo move-it\nsecond line"},
			{ID: "b", Name: "beta", State: "offline"},
		},
	}
	tests := []struct {
		name    string
		args    []string
		want    int
		wantOut string
		wantErr string
		wantReq string
	}{
		{name: "list", args: []string{"addresses"}, wantOut: "sudo move-it\nsecond line", wantReq: "GET /api/v1/mesh/agent-addresses"},
		{name: "add", args: []string{"addresses", "add", "203.0.113.10"}, wantOut: "never connected", wantReq: "POST /api/v1/mesh/agent-addresses"},
		{name: "forget sends no confirmation", args: []string{"addresses", "forget", "203.0.113.10"}, wantReq: "DELETE /api/v1/mesh/agent-addresses/203.0.113.10"},
		{name: "forced forget names the servers", args: []string{"addresses", "forget", "203.0.113.10", "--force"}, wantErr: "alpha", wantReq: "DELETE /api/v1/mesh/agent-addresses/203.0.113.10?confirm=c0nf"},
		{name: "forget without a host", args: []string{"addresses", "forget"}, want: exitUsage},
		{name: "unknown", args: []string{"addresses", "frobnicate"}, want: exitUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var last string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				last = r.Method + " " + r.URL.RequestURI()
				_ = json.NewEncoder(w).Encode(list)
			}))
			defer srv.Close()
			var stdout, stderr bytes.Buffer
			args := append([]string{"network", "mesh"}, tt.args...)
			if got := run("levelrail-cli-test", append(args, "--api-url", srv.URL), &stdout, &stderr, envMap()); got != tt.want {
				t.Fatalf("exit = %d, want %d; stderr %s", got, tt.want, stderr.String())
			}
			if !strings.Contains(stdout.String(), tt.wantOut) || !strings.Contains(stderr.String(), tt.wantErr) {
				t.Errorf("stdout %q stderr %q", stdout.String(), stderr.String())
			}
			if last != tt.wantReq {
				t.Errorf("last request = %q, want %q", last, tt.wantReq)
			}
		})
	}
}
