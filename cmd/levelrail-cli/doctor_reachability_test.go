package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintReachVerdict(t *testing.T) {
	var out bytes.Buffer
	printReachVerdict(&out, "lr", "carrier_nat", "Use a tunnel")
	want := "verdict: carrier_nat\nnext: Use a tunnel\nrun: lr cloudflare-tunnel dashboard HOSTNAME --dry-run\n"
	if !strings.HasPrefix(out.String(), want) {
		t.Fatalf("out = %q", out.String())
	}
	out.Reset()
	printReachVerdict(&out, "lr", "", "")
	if out.Len() != 0 {
		t.Fatalf("old server must print nothing, got %q", out.String())
	}
}
