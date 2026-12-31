package store

import (
	"testing"
	"time"
)

func TestBuildDeploymentSummaryPerDayOutcomes(t *testing.T) {
	now := time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)
	at := now.Add(-time.Hour)
	s := BuildDeploymentSummary([]DeploymentBrief{
		{Service: "a", Status: DeploymentReady, StartedAt: at},
		{Service: "a", Status: DeploymentRolledBack, StartedAt: at},
		{Service: "a", Status: DeploymentFailed, StartedAt: at},
		{Service: "a", Status: DeploymentCanceled, StartedAt: at},
	}, now, 24*time.Hour)

	today := s.PerDay[len(s.PerDay)-1]
	if today.Total != 4 || today.Succeeded != 2 || today.Failed != 1 {
		t.Fatalf("today = %+v, want total 4, succeeded 2, failed 1", today)
	}
	if first := s.PerDay[0]; first.Total != 0 || first.Date != "2026-09-13" {
		t.Fatalf("first day = %+v, want an empty 2026-09-13", first)
	}
}
