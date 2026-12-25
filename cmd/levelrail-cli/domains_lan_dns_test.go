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

func TestDomainsLANDNSConnect(t *testing.T) {
	var got apiclient.LANDNSConnect
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		res := apiclient.LANDNSResult{DryRun: !got.Confirm, Plan: apiclient.LANDNSPlan{Hash: "h1", Add: []apiclient.LANDNSRecord{{Name: "web.home.arpa", Value: "10.0.0.5"}}, NewZones: []string{"web.home.arpa"}, Pending: []apiclient.LANDNSHeld{{Name: "web.home.arpa", App: "web"}}}}
		if got.Confirm {
			res.Run = &apiclient.LANDNSRun{Error: "server stopped answering"}
		}
		_ = json.NewEncoder(w).Encode(res)
	}))
	defer srv.Close()
	run := func(extra ...string) (int, string) {
		var out, errOut bytes.Buffer
		args := append([]string{"connect", "http://10.0.0.2", "--kind", "pihole", "--credential-stdin", "--api-url", srv.URL}, extra...)
		code := runDomainsLANDNS("cli", args, strings.NewReader("fake-credential\n"), &out, &errOut, func(string) (string, bool) { return "", false })
		return code, out.String() + errOut.String()
	}
	code, out := run()
	if code != exitOK || got.Confirm || got.Credential != "fake-credential" || !strings.Contains(out, "--plan-hash h1") || !strings.Contains(out, "create the zone web.home.arpa") || !strings.Contains(out, "approve web.home.arpa from app web") || strings.Contains(out, "fake-credential") {
		t.Errorf("preview: %d %+v %s", code, got.LANDNSConfirm, out)
	}
	if code, out = run("--plan-hash", "h1"); code == exitOK || !got.Confirm || got.PlanHash != "h1" || !strings.Contains(out, "server stopped answering") {
		t.Errorf("a failed run must exit non-zero: %d %s", code, out)
	}
}
