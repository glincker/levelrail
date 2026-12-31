package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeVEXFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "vex.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestScanExceptions_ImportAddsNotAffected(t *testing.T) {
	pinClock(t)
	srv := newExServer(t)
	file := writeVEXFile(t, `{"@context":"https://openvex.dev/ns/v0.2.0","statements":[
		{"vulnerability":{"name":"CVE-2026-2"},"status":"not_affected","impact_statement":"code not reachable"},
		{"vulnerability":{"name":"CVE-2026-3"},"status":"affected"},
		{"vulnerability":{"name":"CVE-2026-4"},"status":"not_affected"},
		{"vulnerability":{"name":"CVE-2026-4"},"status":"under_investigation"}]}`)
	code, _, errOut := runSC(t, "apps", "scan", "exceptions", "import", "web", file, "--api-url", srv.URL, "--owner", "dana", "--expires", "2026-12-20")
	if code != exitOK {
		t.Fatalf("%d %q", code, errOut)
	}
	if len(srv.calls) != 1 || !strings.Contains(srv.bodies[0], `"vuln_id":"CVE-2026-2"`) || !strings.Contains(srv.bodies[0], `"reason":"code not reachable"`) {
		t.Fatalf("calls %v bodies %v", srv.calls, srv.bodies)
	}
}

func TestScanExceptions_ImportRefusesBadInput(t *testing.T) {
	pinClock(t)
	const head = `{"@context":"https://openvex.dev/ns/v0.2.0","statements":[{"vulnerability":{"name":"CVE-2026-2"},"status":"not_affected","impact_statement":"r"},`
	tests := map[string]string{
		"not json":            `nope`,
		"not openvex":         `{"statements":[]}`,
		"later has no reason": head + `{"vulnerability":{"name":"CVE-2026-5"},"status":"not_affected"}]}`,
		"later has no name":   head + `{"status":"not_affected","impact_statement":"r"}]}`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			srv := newExServer(t)
			code, _, _ := runSC(t, "apps", "scan", "exceptions", "import", "web", writeVEXFile(t, body), "--api-url", srv.URL, "--owner", "o", "--expires", "30d")
			if code == exitOK || len(srv.calls) != 0 {
				t.Fatalf("code %d calls %v", code, srv.calls)
			}
		})
	}
}
