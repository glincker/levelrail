package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintDomainCheckNext(t *testing.T) {
	var out bytes.Buffer
	printDomainCheckNext(&out, "lr", "web", domainCheckResource{
		Domain: "shop.example.com", Verdict: "not_found", ExpectedIPv4: []string{"203.0.113.5"},
	})
	for _, want := range []string{"next: create record A shop.example.com 203.0.113.5\n", "next: lr domains fix-dns web shop.example.com\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output = %q, want %q", out.String(), want)
		}
	}

	out.Reset()
	printDomainCheckNext(&out, "lr", "web", domainCheckResource{Domain: "shop.example.com", Verdict: "dns_ready"})
	if out.Len() != 0 {
		t.Errorf("good verdict printed %q", out.String())
	}
}
