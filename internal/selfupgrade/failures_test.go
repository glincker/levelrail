package selfupgrade

import "testing"

func TestClassifyFailure(t *testing.T) {
	cases := []struct{ step, reason, cause, primary string }{
		{StepDownload, "write: no space left on device", CauseDiskFull, FixActionCleanup},
		{StepDownload, "dial tcp: lookup x: no such host", CauseNetwork, FixActionRetry},
		{StepHealth, "unhealthy after 60s", CauseNotHealthy, FixActionRollback},
		{StepHealth, "dial tcp 127.0.0.1:8080: connect: connection refused", CauseNotHealthy, FixActionRollback},
		{StepSoak, "context deadline exceeded (Client.Timeout)", CauseNotHealthy, FixActionRollback},
		{StepChecksum, "mismatch", CauseChecksum, FixActionRetry},
		{StepSignature, "bad", CauseSignature, FixActionNone},
		{StepMigrationCheck, "newer schema", CauseMigration, FixActionRetry},
		{"weird", "???", CauseUnknown, FixActionRetry},
	}
	for _, c := range cases {
		got := ClassifyFailure(c.step, c.reason)
		if got.Cause != c.cause || got.Primary != c.primary {
			t.Errorf("%s/%q: got %s/%s want %s/%s", c.step, c.reason, got.Cause, got.Primary, c.cause, c.primary)
		}
	}
}

// The database is untouched until the new release runs, so a restore would only drop newer writes.
func TestClassifyFailure_NothingChangedIsNeverRollbackable(t *testing.T) {
	steps := []string{StepGuard, StepDownload, StepChecksum, StepSignature, StepProbe, StepBackup, StepMigrationCheck, StepStop, StepSwap}
	reasons := []string{"boom", "no space left on device", "connection refused", "snapshot did not restore cleanly"}
	for _, step := range steps {
		for _, reason := range reasons {
			if got := ClassifyFailure(step, reason); got.Rollbackable || got.Primary == FixActionRollback {
				t.Errorf("%s/%q: offers rollback: %+v", step, reason, got)
			}
		}
	}
	if got := ClassifyFailure(StepMigrationCheck, "boom"); !got.Retryable || got.Primary != FixActionRetry {
		t.Errorf("migration check: %+v, want a retry", got)
	}
}
