package main

import (
	"slices"
	"strings"
	"testing"
)

func TestAttentionFixAddressAndDrain(t *testing.T) {
	routes := map[string]string{
		"GET /api/v1/attention/feed":          `{"items":[{"id":"app_address_broken:f1","kind":"app_address_broken","subject":"web","severity":"warning"},{"id":"node_drain_stopped:n1","kind":"node_drain_stopped","subject":"n1","severity":"warning","params":{"name":"edge"}}]}`,
		"POST /api/v1/apps/web/addresses/fix": `{"plan_hash":"h","items":[{"status":"planned","finding":{"key":"API_URL","current":{"host":"localhost","port":80},"new":{"host":"api","port":80}}}]}`,
		"POST /api/v1/nodes/n1/uncordon":      `{"id":"n1"}`,
	}
	for name, tc := range map[string]struct {
		id    string
		extra []string
		posts int
		ok    bool
		shown string
	}{
		// The address plan is itself a POST with dry_run.
		"address needs yes": {"app_address_broken:f1", nil, 1, false, "API_URL"},
		"address dry run":   {"app_address_broken:f1", []string{"--dry-run"}, 1, true, "API_URL"},
		"address yes":       {"app_address_broken:f1", []string{"--yes"}, 2, true, "API_URL"},
		"drain needs yes":   {"node_drain_stopped:n1", nil, 0, false, "edge"},
		"drain dry run":     {"node_drain_stopped:n1", []string{"--dry-run"}, 0, true, "edge"},
		"drain yes":         {"node_drain_stopped:n1", []string{"--yes"}, 1, true, "edge"},
	} {
		t.Run(name, func(t *testing.T) {
			var seen []string
			url := actionServer(t, routes, &seen)
			args := append([]string{"attention", "fix", tc.id, "--api-url", url, "--token", "t"}, tc.extra...)
			code, _, errOut := runCLI(args...)
			posts := len(slices.DeleteFunc(slices.Clone(seen), func(s string) bool { return !strings.HasPrefix(s, "POST ") }))
			if posts != tc.posts || (code == exitOK) != tc.ok {
				t.Fatalf("code %d posts %d err %q", code, posts, errOut)
			}
			if !strings.Contains(errOut, tc.shown) {
				t.Fatalf("plan missing: %q", errOut)
			}
		})
	}
}
