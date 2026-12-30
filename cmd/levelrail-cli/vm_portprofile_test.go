package main

import "testing"

func TestProfileOnPort(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://levelrail.localhost:18080/": true,
		"http://127.0.0.1:18080":            true,
		"http://levelrail.localhost:9999":   false,
		"https://server.example:18080":      false,
		"":                                  false,
	} {
		if got := profileOnPort(raw, 18080); got != want {
			t.Errorf("profileOnPort(%q) = %v", raw, got)
		}
	}
}
