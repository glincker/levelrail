package rehydrate

import (
	"testing"
	"time"
)

func TestBuildOutcome(t *testing.T) {
	t.Parallel()
	ref := &BackupRef{ID: "b1", FinishedAt: testNow.Add(-time.Hour)}
	for name, c := range map[string]struct {
		item   Item
		result string
		reason string
	}{
		"restored":            {Item{Status: StatusSucceeded, Backup: ref}, ResultRecovered, ""},
		"restored earlier":    {Item{Status: StatusSkipped, Reason: ReasonAlreadyRestored}, ResultRecovered, ""},
		"restore failed":      {Item{Status: StatusFailed, Error: "boom", Backup: ref}, ResultNotRecovered, ReasonRestoreFailed},
		"cut off":             {Item{Status: StatusFailed, Error: errInterrupted, Backup: ref}, ResultUnknown, ReasonInterrupted},
		"still running":       {Item{Status: StatusRunning, Backup: ref}, ResultUnknown, ReasonInProgress},
		"no backup":           {Item{Status: StatusBlocked, Reason: ReasonNoBackup}, ResultNoBackup, ReasonNoBackup},
		"stale backup":        {Item{Status: StatusBlocked, Reason: ReasonBackupTooOld}, ResultNotRecovered, ReasonBackupTooOld},
		"files already there": {Item{Status: StatusBlocked, Reason: ReasonHasData}, ResultUnknown, ReasonHasData},
		"left out":            {Item{Status: StatusSkipped, Reason: ReasonSkippedByUser}, ResultUnknown, ReasonSkippedByUser},
		"not covered":         {Item{Status: StatusSkipped, Reason: ReasonNotCovered}, ResultUnknown, ReasonNotCovered},
		"keeps no data":       {Item{Status: StatusSkipped, Reason: ReasonNoBackupsEngine}, ResultNoData, ReasonNoBackupsEngine},
	} {
		got := BuildOutcome(Report{Mode: ModeRun, State: StatePartial, Items: []Item{c.item}}, true).Items[0]
		if got.Result != c.result || got.Reason != c.reason {
			t.Errorf("%s: got %s/%s, want %s/%s", name, got.Result, got.Reason, c.result, c.reason)
		}
	}
}

func TestBuildOutcome_PlanAndUntrustedReportClaimNothing(t *testing.T) {
	t.Parallel()
	items := []Item{{ID: "database/a", Status: StatusSucceeded}}
	if got := BuildOutcome(Report{Mode: ModePlan, Items: items}, true); got != nil {
		t.Fatalf("plan outcome = %+v, want none", got)
	}
	got := BuildOutcome(Report{Mode: ModeRun, State: StateSucceeded, Items: items}, false)
	if got.Recovered != 0 || got.Unknown != 1 || got.Items[0].Reason != ReasonBeforeRestore {
		t.Fatalf("outcome = %+v, want unknown", got)
	}
}
