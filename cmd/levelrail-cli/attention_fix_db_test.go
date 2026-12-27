package main

import (
	"slices"
	"strings"
	"testing"
)

func TestAttentionFixDatabasePatches(t *testing.T) {
	routes := map[string]string{
		"GET /api/v1/attention/feed":            `{"items":[{"id":"db_security_updates:databases","kind":"db_security_updates","subject":"databases","severity":"warning","params":{"names":"pg,old"}}]}`,
		"GET /api/v1/databases/pg/upgrades":     `{"version":"16.1","policy":{"revert_on_failure":true},"advice":{"targets":[{"version":"16.4","kind":"patch","security":true},{"version":"17.0","kind":"major","security":true}]}}`,
		"GET /api/v1/databases/old/upgrades":    `{"version":"12.1","advice":{"targets":[{"version":"17.0","kind":"major","security":true}]}}`,
		"POST /api/v1/databases/pg/upgrade-now": `{"id":"run1"}`,
	}
	for name, tc := range map[string]struct {
		extra []string
		posts int
		ok    bool
	}{
		"needs yes": {nil, 0, false},
		"dry run":   {[]string{"--dry-run"}, 0, true},
		"yes":       {[]string{"--yes"}, 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			url := actionServer(t, routes, &seen)
			args := append([]string{"attention", "fix", "db_security_updates:databases", "--api-url", url, "--token", "t"}, tc.extra...)
			code, _, errOut := runCLI(args...)
			posts := len(slices.DeleteFunc(slices.Clone(seen), func(s string) bool { return !strings.HasPrefix(s, "POST ") }))
			if posts != tc.posts || (code == exitOK) != tc.ok {
				t.Fatalf("code %d posts %d err %q", code, posts, errOut)
			}
			if !strings.Contains(errOut, "pg: 16.1 to 16.4") || !strings.Contains(errOut, "old: skipped") {
				t.Fatalf("plan missing: %q", errOut)
			}
		})
	}
}
