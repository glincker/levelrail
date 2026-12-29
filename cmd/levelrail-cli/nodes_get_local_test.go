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

func TestRun_NodesGet_ControlPlaneWithoutRecord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/api/v1/nodes/") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"node not found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode([]apiclient.DeployTargetGroup{{Kind: "local", Nodes: []apiclient.DeployTargetNode{{Name: "cp", IsLocal: true, Status: "online"}}}})
	}))
	defer srv.Close()

	var out, errOut bytes.Buffer
	if got := run("levelrail-cli-test", []string{"nodes", "get", "local", "--api-url", srv.URL}, &out, &errOut, envMap()); got != exitOK {
		t.Fatalf("exit %d %q", got, errOut.String())
	}
	if !strings.Contains(out.String(), "cp (local)") {
		t.Errorf("output = %q", out.String())
	}
	if got := run("levelrail-cli-test", []string{"nodes", "get", "nope", "--api-url", srv.URL}, &out, &errOut, envMap()); got == exitOK {
		t.Error("an unknown node must still fail")
	}
}
