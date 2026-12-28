package api

import "testing"

func TestDeployFindSummaryAndPromotions(t *testing.T) {
	entries := []deployFindEntry{
		{App: "web-staging", ProjectID: "p", Environment: "staging", EnvironmentID: "e1", State: deployFindLive},
		{App: "web-prod", ProjectID: "p", Environment: "production", EnvironmentID: "e2", State: deployFindNotHere},
	}
	attachDeployFindPromotions(entries)
	if got := entries[0].PromoteTo; len(got) != 1 || got[0].App != "web-prod" {
		t.Fatalf("promote_to = %+v", got)
	}
	if got, want := deployFindSummary(entries), "live in staging, not in production"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
}
