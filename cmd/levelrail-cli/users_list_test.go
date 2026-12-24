package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestPrintUsersTableStateAndLastSignIn(t *testing.T) {
	last := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	var out bytes.Buffer
	printUsersTable(&out, []userResource{
		{ID: "user_off", Disabled: true, MustChangePassword: true},
		{ID: "user_due", MustChangePassword: true},
		{ID: "user_ok", LastLoginAt: &last},
	})
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	want := [][]string{{"STATE", "LAST SIGN-IN"}, {"disabled", "never"}, {"password change due", "never"}, {"active", "2026-03-04"}}
	if len(lines) != len(want) {
		t.Fatalf("lines = %d, want %d:\n%s", len(lines), len(want), out.String())
	}
	for i, fields := range want {
		for _, f := range fields {
			if !strings.Contains(lines[i], f) {
				t.Errorf("line %d = %q, want it to contain %q", i, lines[i], f)
			}
		}
	}
}
