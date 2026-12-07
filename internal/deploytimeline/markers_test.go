package deploytimeline

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestMarkersWindowKindsAndCap(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return base.Add(time.Duration(m) * time.Minute) }
	attempts := []store.DeployAttempt{
		{ID: "a", StartedAt: at(-90), Status: store.DeployAttemptStatusSucceeded},
		{ID: "b", StartedAt: at(-30), Status: store.DeployAttemptStatusSucceeded, CommitSHA: "0123456789abcdef", Author: "ana"},
		{ID: "c", StartedAt: at(-20), Status: store.DeployAttemptStatusFailed, Source: store.DeployAttemptSourceAutoRollback},
		{ID: "d", StartedAt: at(-10), Status: store.DeployAttemptStatusSucceeded, Source: store.DeployAttemptSourceRestart},
		{ID: "e", StartedAt: at(-5), Status: store.DeployAttemptStatusQueued},
	}
	got := Markers(attempts, at(-60), base, 50)
	if len(got) != 3 || got[0].DeployID != "b" || got[0].Commit != "0123456" || got[0].Actor != "ana" {
		t.Fatalf("markers = %+v", got)
	}
	if got[0].Kind != MarkerDeploy || got[1].Kind != MarkerRollback || got[2].Kind != MarkerConfig {
		t.Errorf("kinds = %s %s %s", got[0].Kind, got[1].Kind, got[2].Kind)
	}
	if capped := Markers(attempts, at(-60), base, 2); len(capped) != 2 || capped[0].DeployID != "c" {
		t.Errorf("capped = %+v", capped)
	}
}
