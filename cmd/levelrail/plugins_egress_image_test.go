package main

import "testing"

func TestDefaultEgressImage(t *testing.T) {
	for v, want := range map[string]string{
		"v1.8.0":            "ghcr.io/glincker/levelrail:1.8.0",
		"v1.8.0-3-gabc1234": "",
		"v1.8.0-dev.2":      "",
		"dev":               "",
	} {
		if got := defaultEgressImage(v); got != want {
			t.Errorf("defaultEgressImage(%q) = %q, want %q", v, got, want)
		}
	}
}
