package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPluginNetworkNoteFollowsEgressMode(t *testing.T) {
	hosts := []string{"hooks.example.com"}
	cases := []struct{ mode, want, deny string }{
		{"open", "general network access", ""},
		{"proxy", "only the listed hosts are reachable", "general network access"},
		{"", "unless plugins.egress_mode is open", "general network access"},
	}
	for _, c := range cases {
		var b bytes.Buffer
		printNetworkNote(&b, hosts, c.mode)
		if !strings.Contains(b.String(), c.want) {
			t.Fatalf("mode %q: missing %q in %q", c.mode, c.want, b.String())
		}
		if c.deny != "" && strings.Contains(b.String(), c.deny) {
			t.Fatalf("mode %q: unexpected %q in %q", c.mode, c.deny, b.String())
		}
	}
	if got := mergeHosts([]string{"a"}, []string{"b", "a"}); strings.Join(got, ",") != "a,b" {
		t.Fatalf("mergeHosts = %v", got)
	}
	var b bytes.Buffer
	printNetworkNote(&b, nil, "open")
	if b.Len() != 0 {
		t.Fatalf("note printed without hosts: %q", b.String())
	}
	if strings.Contains(outboundSummary(hosts), "not restricted") {
		t.Fatal("summary must not claim hosts are unrestricted")
	}
}
