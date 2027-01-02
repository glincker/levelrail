package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestStatusAppShowsInstantUndo(t *testing.T) {
	for _, tt := range []struct {
		name string
		fact *apiclient.InstantUndoStatus
		want string
	}{
		{name: "ready", fact: &apiclient.InstantUndoStatus{Ready: true}, want: "Instant undo ready"},
		{name: "not ready says why", fact: &apiclient.InstantUndoStatus{Reason: "the app writes to volumes"}, want: "not ready, the app writes to volumes"},
		{name: "older server stays quiet"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := routeServer(t, map[string]any{
				"GET /api/v1/apps/web":    appResource{Name: "web", Image: "r/web:1", InstantUndo: tt.fact},
				"GET /api/v1/deployments": apiclient.DeploymentList{},
			}, nil)
			out, _ := runCLIExpectOK(t, cliArgs(srv, "status", "web"))
			got := strings.Join(strings.Fields(out), " ")
			if tt.want == "" {
				if strings.Contains(got, "Instant undo") {
					t.Errorf("status web shows instant undo without the fact:\n%s", out)
				}
			} else if !strings.Contains(got, tt.want) {
				t.Errorf("status web misses %q:\n%s", tt.want, out)
			}
		})
	}
}
