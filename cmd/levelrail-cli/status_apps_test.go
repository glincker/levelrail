package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestStatusAppShowsRunningCommitBesideFailedDeploy(t *testing.T) {
	now := time.Now()
	web := appResource{Name: "web", Image: "r/web:1", FallbackURL: "http://web.test", Status: &apiclient.AppStatusSummary{Label: "Healthy", Variant: "success"}}
	api := appResource{Name: "api", Image: "r/api:1", Status: &apiclient.AppStatusSummary{Label: "Crashed", Variant: "destructive"}}
	srv := routeServer(t, map[string]any{
		"GET /api/v1/apps":     []appResource{web, api},
		"GET /api/v1/apps/web": web,
		"GET /api/v1/deployments": apiclient.DeploymentList{Items: []apiclient.DeploymentResource{
			{ID: "dep_2", App: "web", Status: "failed", Reason: "build failed", CommitSHA: "bbbbbbbbbb", StartedAt: now.Add(-time.Hour)},
			{ID: "dep_1", App: "web", Status: "ready", IsLive: true, CommitSHA: "aaaaaaaaaa", Branch: "main", StartedAt: now.Add(-3 * time.Hour)},
		}},
	}, nil)

	out, _ := runCLIExpectOK(t, cliArgs(srv, "status", "web"))
	for _, want := range []string{"Healthy", "aaaaaaa on main", "failed 1h ago, commit bbbbbbb", "build failed", "http://web.test", "apps diagnose web --fix", "deploys why dep_2"} {
		if !strings.Contains(out, want) {
			t.Errorf("status web misses %q:\n%s", want, out)
		}
	}

	out, _ = runCLIExpectOK(t, cliArgs(srv, "status", "--apps", "--json"))
	var rows []statusAppRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].App != "api" || rows[1].Commit != "aaaaaaaaaa" || rows[1].LastDeploy.ID != "dep_2" {
		t.Errorf("rows = %+v, want the failed app first and the live commit on web", rows)
	}
	for _, r := range rows {
		if !strings.HasSuffix(r.NextCommand, "apps diagnose "+r.App+" --fix") {
			t.Errorf("%s next_command = %q", r.App, r.NextCommand)
		}
	}
}
