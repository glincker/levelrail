package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestOfferProfileDefault(t *testing.T) {
	tests := []struct {
		name, answer, wantCurrent, wantText string
		terminal                            bool
	}{
		{name: "script gets the command", wantText: "lrail profile use lab"},
		{name: "declined", terminal: true, answer: "n\n", wantText: "lrail profile use lab"},
		{name: "accepted", terminal: true, answer: "y\n", wantCurrent: "lab", wantText: "now the default"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			oldAsk, oldIn := promptDefaultOK, stdinSource
			t.Cleanup(func() { promptDefaultOK, stdinSource = oldAsk, oldIn })
			promptDefaultOK = func(io.Writer) bool { return tc.terminal }
			stdinSource = strings.NewReader(tc.answer)
			if err := writeCredentialsFile(canonicalProg, defaultProfile, credentials{APIURL: "https://a.example.com", Token: "t", InstanceID: "a", ServerName: "A"}); err != nil {
				t.Fatal(err)
			}
			var errb bytes.Buffer
			offerProfileDefault("lrail", "lab", &instanceInfo{InstanceID: "b"}, &errb)
			if !strings.Contains(errb.String(), tc.wantText) || readCurrentContext("lrail") != tc.wantCurrent {
				t.Fatalf("current = %q, stderr = %q", readCurrentContext("lrail"), errb.String())
			}
		})
	}
}
