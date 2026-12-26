package main

import (
	"strings"
	"testing"
)

func TestNotSignedInHintsThisMacOnlyForLoopback(t *testing.T) {
	setTestHome(t, t.TempDir())
	const hint = "--profile this-mac"
	local := "http://levelrail.localhost:8080"
	if msg := notSignedInFix("lrail", "default", local); strings.Contains(msg, hint) {
		t.Errorf("no this-mac login yet: %q", msg)
	}
	if err := writeCredentialsFile("lrail", "this-mac", credentials{APIURL: local, Token: "tok_secret"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		profile, url string
		want         bool
	}{
		{"default", local, true},
		{"default", "http://127.0.0.1:8080", true},
		{"default", "https://x.example", false},
		{"this-mac", local, false},
	} {
		msg := notSignedInFix("lrail", c.profile, c.url)
		if strings.Contains(msg, hint) != c.want || strings.Contains(msg, "tok_secret") {
			t.Errorf("%s %s: %q", c.profile, c.url, msg)
		}
	}
}
