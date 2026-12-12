package main

import (
	"bytes"
	"testing"
)

func TestRestorePointCommandUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"bogus"}, {"restore", "p", "rp_1"}, {"show", "p"}} {
		var out, errb bytes.Buffer
		code := runAppsProjectsRestorePoints("lr", args, &out, &errb, func(string) (string, bool) { return "", false })
		if code != exitUsage {
			t.Fatalf("args %v: code %d, want usage", args, code)
		}
	}
}
