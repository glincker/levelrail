package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDNSProvidersHelpAndListAreOffline(t *testing.T) {
	var out, errb bytes.Buffer
	if got := run("lr", []string{"dns", "providers", "help", "namecheap"}, &out, &errb, envMap()); got != exitOK || !strings.Contains(out.String(), "allowlist") {
		t.Fatalf("help exit %d out %q err %q", got, out.String(), errb.String())
	}
	out.Reset()
	if got := run("lr", []string{"dns", "providers", "list", "--json"}, &out, &errb, envMap()); got != exitOK || !strings.Contains(out.String(), `"id": "porkbun"`) {
		t.Fatalf("list exit %d out %q", got, out.String())
	}
	if got := run("lr", []string{"dns", "providers", "help", "nope"}, &out, &errb, envMap()); got == exitOK {
		t.Fatal("unknown provider must fail")
	}
}

func TestDNSProvidersAddValidatesBeforeSaving(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key.txt")
	if err := os.WriteFile(key, []byte("user:secret:203.0.113.5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, reply string
		args        []string
		wantExit    int
		wantCalls   []string
	}{
		{"invalid is not saved", `{"ok":false,"validation":{"outcome":"ip_blocked","ok":false,"fix_hint":"allow the address"}}`, nil, exitCheckFailed, []string{"POST /api/v1/settings/dns-providers/namecheap/test"}},
		{"force saves", `{"ok":false}`, []string{"--force"}, exitOK, []string{"POST /api/v1/settings/dns-providers/namecheap/test", "PUT /api/v1/settings/dns-providers/namecheap"}},
		{"ok saves", `{"ok":true}`, nil, exitOK, []string{"POST /api/v1/settings/dns-providers/namecheap/test", "PUT /api/v1/settings/dns-providers/namecheap"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []dnsCall
			srv := dnsTestServer(t, &calls, tc.reply)
			var out, errb bytes.Buffer
			args := append([]string{"dns", "providers", "add", "namecheap", "--key-file", key, "--api-url", srv.URL}, tc.args...)
			if got := run("lr", args, &out, &errb, envMap()); got != tc.wantExit {
				t.Fatalf("exit %d want %d (stderr %q)", got, tc.wantExit, errb.String())
			}
			var seen []string
			for _, c := range calls {
				seen = append(seen, c.method+" "+c.path)
			}
			if strings.Join(seen, ",") != strings.Join(tc.wantCalls, ",") {
				t.Fatalf("calls %v want %v", seen, tc.wantCalls)
			}
			if calls[0].body["credential"] != "user:secret:203.0.113.5" {
				t.Fatalf("credential must travel in the body, got %v", calls[0].body)
			}
		})
	}
}
