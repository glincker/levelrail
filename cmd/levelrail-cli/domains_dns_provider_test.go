package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestDNSConnectCredentialFileErrorHidesPath(t *testing.T) {
	// A token pasted where the file name belongs must not be printed.
	const pasted = "dop_v1_pasted_token"
	for _, path := range []string{pasted, filepath.Join(t.TempDir(), pasted)} {
		var out, errb bytes.Buffer
		args := []string{"domains", "dns-connect", "set", "--provider", "digitalocean", "--credential-file", path}
		if got := run("lr", args, &out, &errb, envMap()); got == exitOK {
			t.Fatal("unreadable credential file must fail")
		}
		if all := out.String() + errb.String(); strings.Contains(all, pasted) || !strings.Contains(all, "read credential file") {
			t.Errorf("output = %q", all)
		}
	}
}
