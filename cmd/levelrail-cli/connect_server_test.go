package main

import (
	"bufio"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestChoosePinFailsClosed(t *testing.T) {
	seen := strings.Repeat("a", 64)
	other := strings.Repeat("b", 64)
	const url = "https://panel.example.com"
	tests := []struct {
		name       string
		flag       string
		saved      string
		root       string
		signed     bool
		public     bool
		terminal   bool
		answer     string
		want       string
		wantFailed bool
	}{
		{name: "public", public: true},
		{name: "flag matches", flag: seen, want: seen},
		{name: "flag mismatch", flag: other, public: true, wantFailed: true},
		{name: "flag malformed", flag: "abc", wantFailed: true},
		{name: "saved pin matches", saved: seen, want: seen},
		{name: "saved pin changed", saved: other, public: true, terminal: true, answer: "y\n", wantFailed: true},
		{name: "saved root signed it", root: "cm9vdA==", signed: true},
		{name: "saved root did not sign it", root: "cm9vdA==", public: true, terminal: true, answer: "y\n", wantFailed: true},
		{name: "untrusted without terminal", wantFailed: true},
		{name: "untrusted declined", terminal: true, answer: "n\n", wantFailed: true},
		{name: "untrusted confirmed", terminal: true, answer: "y\n", want: seen},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := choosePin("cli", connectOptions{url: url, fingerprint: tc.flag, interactive: tc.terminal, yes: true},
				credentials{APIURL: url, TLSFingerprint: tc.saved, TLSRoot: tc.root},
				&apiclient.ServerCertificate{Fingerprint: seen, PublicTrusted: tc.public, RootTrusted: tc.signed},
				bufio.NewReader(strings.NewReader(tc.answer)), io.Discard)
			if (err != nil) != tc.wantFailed || got != tc.want {
				t.Fatalf("choosePin = %q, %v", got, err)
			}
			if err != nil && strings.Contains(err.Error(), seen) {
				t.Fatalf("the refusal prints the new fingerprint to paste back: %v", err)
			}
		})
	}
}

func TestConnectURL(t *testing.T) {
	for in, want := range map[string]string{
		"panel.example.com":         "https://panel.example.com",
		"http://127.0.0.1:8080/":    "http://127.0.0.1:8080",
		"https://u:p@panel.example": "",
		"ftp://panel.example.com":   "",
		"https://panel.example?a=1": "",
	} {
		got, err := connectURL(in)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("connectURL(%q) = %q, %v", in, got, err)
		}
	}
}
