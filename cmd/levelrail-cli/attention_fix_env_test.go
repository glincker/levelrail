package main

import (
	"slices"
	"strings"
	"testing"
)

// fixRun runs "attention fix" against a fake API and returns the writes it made.
func fixRun(t *testing.T, routes map[string]string, args ...string) (code int, out, errOut string, writes []string) {
	t.Helper()
	var seen []string
	url := actionServer(t, routes, &seen)
	code, out, errOut = runCLI(append([]string{"attention", "fix"}, append(args, "--api-url", url, "--token", "t")...)...)
	writes = slices.DeleteFunc(seen, func(s string) bool { return !strings.HasPrefix(s, "POST ") })
	return code, out, errOut, writes
}

const envFeed = `{"items":[{"id":"env_changed:web","kind":"env_changed","subject":"web","severity":"info","params":{"app":"web","count":"1"}},
{"id":"env_changed:bare","kind":"env_changed","subject":"bare","severity":"info"}]}`

func TestAttentionFixEnvChanged(t *testing.T) {
	routes := map[string]string{
		"GET /api/v1/attention/feed":            envFeed,
		"GET /api/v1/apps/web/pending-changes":  `{"pending":true,"changes":[{"kind":"env","keys":["SECRET_NAME"]}]}`,
		"POST /api/v1/apps/web/apply-pending":   `{}`,
		"GET /api/v1/apps/bare/pending-changes": `{}`,
	}
	code, out, errOut, writes := fixRun(t, routes, "env_changed:web", "--yes")
	if code != exitOK || !slices.Equal(writes, []string{"POST /api/v1/apps/web/apply-pending"}) || strings.Contains(out+errOut, "SECRET_NAME") {
		t.Fatalf("code %d writes %v out %q err %q", code, writes, out, errOut)
	}
	for _, args := range [][]string{{"env_changed:web"}, {"env_changed:web", "--dry-run"}, {"env_changed:bare", "--yes"}} {
		if _, _, _, writes := fixRun(t, routes, args...); len(writes) != 0 {
			t.Errorf("%v wrote %v", args, writes)
		}
	}
	routes["GET /api/v1/apps/web/pending-changes"] = `{"pending":false}`
	if code, out, _, writes := fixRun(t, routes, "env_changed:web", "--yes"); code != exitOK || len(writes) != 0 || !strings.Contains(out, "nothing is pending") {
		t.Fatalf("nothing pending: code %d writes %v out %q", code, writes, out)
	}
}
