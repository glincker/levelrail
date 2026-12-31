package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestProjectsDrillWaitExitsByResult(t *testing.T) {
	for status, want := range map[string]int{"passed": exitOK, "failed": exitCheckFailed, "interrupted": exitCheckFailed} {
		srv := routeServer(t, map[string]any{
			"POST /api/v1/projects/p1/drills": map[string]any{"id": "d1"},
			"GET /api/v1/projects/p1/drills/d1": map[string]any{"id": "d1", "status": status, "not_proven": 1, "items": []any{
				map[string]any{"kind": "app", "name": "worker", "state": "not_proven", "reason_code": "no_health_check"},
			}},
		}, nil)
		var out, errOut bytes.Buffer
		got := run("levelrail-cli-test", cliArgs(srv, "projects", "drill", "p1", "--wait"), &out, &errOut, envMap())
		if got != want {
			t.Errorf("%s: exit %d, want %d (%s)", status, got, want, errOut.String())
		}
		for _, s := range []string{"not known yet", "no health check", "apps health set worker", "not covered"} {
			if !strings.Contains(out.String(), s) {
				t.Errorf("%s: output missing %q:\n%s", status, s, out.String())
			}
		}
	}
}
