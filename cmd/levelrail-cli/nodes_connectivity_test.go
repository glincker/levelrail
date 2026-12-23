package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMeshConnectivityTableShowsRTT(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"nodes":[{"id":"a","control_rtt_ms":12.3},{"id":"b"}],` +
			`"pairs":[{"a":"a","b":"b","status":"ok","a_to_b":{"state":"healthy"},"b_to_a":{"state":"healthy"}}]}`))
	}))
	defer srv.Close()
	var out, errOut bytes.Buffer
	code := runNodesConnectivity("levelrail-cli", []string{"--api-url", srv.URL, "--token", "t"}, &out, &errOut,
		func(string) (string, bool) { return "", false })
	if code != exitOK {
		t.Fatalf("exit = %d, stderr = %s", code, errOut.String())
	}
	if got := strings.Join(strings.Fields(out.String()), " "); !strings.Contains(got, "RTT A RTT B") || !strings.Contains(got, "healthy 12.3ms -") {
		t.Errorf("table = %q", out.String())
	}
}
