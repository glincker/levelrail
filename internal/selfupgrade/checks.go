package selfupgrade

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
	"time"
)

// Verdict is what a check found. The runner decides what it means, never the check.
type Verdict string

// Check verdicts.
const (
	VerdictProven       Verdict = "proven"
	VerdictInconclusive Verdict = "inconclusive"
	VerdictBad          Verdict = "bad"
)

// Check ids, stable across releases. The first six are the only ones that may stop an upgrade.
const (
	CheckAuthentic  = "release_authentic"
	CheckTargetRuns = "target_runs"
	CheckDatabase   = "database_compatible"
	CheckSafetyCopy = "safety_copy"
	CheckServer     = "server_control"
	CheckBreaking   = "breaking_ack"

	CheckRestore = "restore_check"
	CheckAgents  = "agents_reconnected"
	CheckKeyCopy = "master_key_copy"
)

// blockers is the closed list. Any check that is not on it only warns, unknown ones included.
var blockers = map[string]bool{
	CheckAuthentic: true, CheckTargetRuns: true, CheckDatabase: true,
	CheckSafetyCopy: true, CheckServer: true, CheckBreaking: true,
}

var (
	// ErrNoSafetyCopy means the database could not be copied in a form a rollback can use.
	ErrNoSafetyCopy = errors.New("no usable safety copy of the data")
	// ErrCheckInconclusive marks a check that could not finish, which proves nothing either way.
	ErrCheckInconclusive = errors.New("the check could not finish")
	// ErrAgentsMissing means the new release is healthy but not every agent is back yet.
	ErrAgentsMissing = errors.New("not every agent has reconnected")
	// ErrNoMasterKeyCopy means the restore point is complete except for the master key.
	ErrNoMasterKeyCopy = errors.New("no master key file was found to copy into the restore point; the upgrade does not change the key, but make sure you have your own copy")
)

func mayBlock(check string, v Verdict) bool { return v == VerdictBad && blockers[check] }

// Warning is a check that did not pass and did not stop the upgrade.
type Warning struct {
	Check   string  `json:"check"`
	Verdict Verdict `json:"verdict"`
	Detail  string  `json:"detail"`
}

// blockerFor names the check behind a step that stopped an upgrade before any change.
func blockerFor(step string, err error) string {
	// ref: e7aa2dac94d0
	switch {
	case errors.Is(err, ErrCancelled):
		return ""
	case errors.Is(err, ErrBreakingNotAcked):
		return CheckBreaking
	case errors.Is(err, ErrDowngrade):
		return CheckDatabase
	case errors.Is(err, syscall.ENOSPC):
		return CheckSafetyCopy
	}
	switch step {
	case StepDownload, StepChecksum, StepSignature:
		return CheckAuthentic
	case StepGuard, StepProbe:
		return CheckTargetRuns
	case StepBackup:
		return CheckSafetyCopy
	case StepMigrationCheck:
		return CheckDatabase
	case StepStop:
		return CheckServer
	}
	return ""
}

// judge returns err when a failed check must stop the upgrade and records a warning otherwise.
// Going on needs a confirmed safety copy, unless the operator gave that up with --skip-backup.
func (r *runner) judge(check string, v Verdict, err error) error {
	if mayBlock(check, v) {
		return err
	}
	if !r.a.SafetyCopy && !r.d.SkipBackup {
		return fmt.Errorf("%w, so the upgrade cannot go on past a failed check: %w", ErrNoSafetyCopy, err)
	}
	r.warnings = append(r.warnings, Warning{Check: check, Verdict: v, Detail: err.Error()})
	return nil
}

// warningSummary lists the warned checks for the audit log, or "".
func (a Attempt) warningSummary() string {
	var ids []string
	for _, s := range a.Steps {
		for _, w := range s.Warnings {
			ids = append(ids, w.Check+" "+string(w.Verdict))
		}
	}
	if len(ids) == 0 {
		return ""
	}
	return ", with warnings: " + strings.Join(ids, ", ")
}

type backupTry struct {
	info     BackupInfo
	at       time.Time
	note     string
	copyErr  error
	checkErr error
}

func (r *runner) tryBackup(ctx context.Context) (backupTry, error) {
	d := r.d
	info, err := d.Backup(ctx)
	if err != nil {
		return backupTry{}, err
	}
	t := backupTry{info: info, at: d.now()}
	if d.ConfirmBackup != nil {
		t.copyErr = d.ConfirmBackup(ctx, info.SnapshotPath)
	}
	switch {
	case d.SkipRestoreCheck:
		t.note = restoreCheckSkippedNote
	case d.VerifyBackup != nil:
		t.note, t.checkErr = d.VerifyBackup(ctx, info.SnapshotPath)
	}
	return t, nil
}

// takeBackup makes the safety copy and test-restores it, on a second copy when the first does not
// pass. A copy that cannot be used is an error; a failed test restore of a sound copy is a warning.
func (r *runner) takeBackup(ctx context.Context) (string, error) {
	t, err := r.tryBackup(ctx)
	if err != nil {
		return "", err
	}
	if (t.copyErr != nil || t.checkErr != nil) && ctx.Err() == nil {
		if again, err := r.tryBackup(ctx); err == nil && again.copyErr == nil {
			t = again
		}
	}
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	if t.copyErr != nil {
		return "", fmt.Errorf("%w: %w", ErrNoSafetyCopy, t.copyErr)
	}
	r.a.SafetyCopy = r.d.ConfirmBackup != nil
	if t.checkErr != nil {
		if err := r.judge(CheckRestore, VerdictBad, t.checkErr); err != nil {
			return "", err
		}
		t.note = "WARNING, continuing although the restore check failed: " + t.checkErr.Error()
	}
	r.a.BackupName, r.a.SnapshotPath, r.a.SnapshotAt = t.info.Name, t.info.SnapshotPath, t.at
	detail := "database snapshot " + t.info.Name
	if t.note != "" {
		detail += ", " + t.note
	}
	return detail, nil
}

// migrationTries is how often a migration test that ran out of time is run, with twice the time each.
const migrationTries = 2

// checkMigrations runs the migration test. A definite failure blocks. So does one that never ends in
// time, since the real migration would miss the health window too, but that one can be retried.
// Any other test that could not finish says nothing about the data and only warns.
func (r *runner) checkMigrations(ctx context.Context, test func(ctx context.Context) (int, error)) (string, error) {
	if r.a.SnapshotPath == "" {
		return "skipped: no snapshot to try the migrations on (--skip-backup)", nil
	}
	limit := r.limits.MigrateCheck
	if limit <= 0 {
		limit = defaultMigrateCheck
	}
	var schema int
	var err error
	for try := 1; ; try++ {
		tctx, cancel := context.WithTimeout(ctx, limit)
		started := time.Now()
		schema, err = test(tctx)
		late := err != nil && ctx.Err() == nil && errors.Is(tctx.Err(), context.DeadlineExceeded)
		cancel()
		if !late {
			r.a.MigrationTime = time.Since(started).Truncate(time.Second)
			if try > 1 {
				r.a.MigrationTime = limit
			}
			break
		}
		if try == migrationTries {
			return "", r.judge(CheckDatabase, VerdictBad, Temporary(fmt.Errorf("%w: the test did not finish within %s (%s sets the first limit)", ErrMigrationCheck, limit, EnvMigrateCheck)))
		}
		limit *= 2
		r.a.AddLog(r.d.now(), r.a.Current, fmt.Sprintf("the migration test needs more time, trying again with %s", limit))
		r.save()
	}
	switch {
	case err == nil:
		return fmt.Sprintf("snapshot migrates from %d to %d", r.a.FromSchema, schema), nil
	case ctx.Err() != nil:
		return "", context.Cause(ctx)
	case errors.Is(err, ErrDryRunUnsupported):
		return "skipped: target predates the migration dry-run, relying on the snapshot and automatic rollback", nil
	}
	verdict := VerdictBad
	if errors.Is(err, ErrCheckInconclusive) {
		verdict = VerdictInconclusive
	}
	if err := r.judge(CheckDatabase, verdict, fmt.Errorf("%w: %w", ErrMigrationCheck, err)); err != nil {
		return "", err
	}
	return "WARNING, continuing although the migration test could not finish: " + err.Error(), nil
}

// verifyHealth asks whether the new release is healthy. Agents that are slow to come back do not
// undo a release that is healthy itself.
func (r *runner) verifyHealth(ctx context.Context, window time.Duration, want VerifyExpect) (string, error) {
	detail, err := r.d.Verify(ctx, window, want)
	if errors.Is(err, ErrAgentsMissing) {
		missing := err
		if err = r.judge(CheckAgents, VerdictBad, missing); err == nil {
			return detail + ". WARNING: " + missing.Error(), nil
		}
	}
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNotHealthy, err)
	}
	return detail, nil
}

type temporaryError struct{ error }

func (e temporaryError) Unwrap() error { return e.error }

// Temporary marks err as having a cause that can pass by itself. A nil err stays nil.
func Temporary(err error) error {
	if err == nil {
		return nil
	}
	return temporaryError{err}
}

// IsTemporary reports whether running the same upgrade again can succeed with nothing else changed
// or after freeing space. Every check still runs again.
func IsTemporary(err error) bool {
	var marked temporaryError
	var network net.Error
	return errors.As(err, &marked) || errors.As(err, &network) || errors.Is(err, ErrStalled) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, syscall.ENOSPC) || errors.Is(err, ErrChecksumMismatch)
}

// retryTemporary runs fn again while it fails for a temporary reason, waiting twice as long each time.
func (r *runner) retryTemporary(ctx context.Context, fn func() (string, error)) (string, error) {
	wait := r.limits.CheckRetry
	for try := 1; ; try++ {
		detail, err := fn()
		if err == nil || !IsTemporary(err) || try >= r.limits.CheckAttempts {
			return detail, err
		}
		r.a.AddLog(r.d.now(), r.a.Current, fmt.Sprintf("try %d failed, trying again in %s: %s", try, wait, err.Error()))
		r.save()
		select {
		case <-ctx.Done():
			return "", context.Cause(ctx)
		case <-time.After(wait):
		}
		wait *= 2
	}
}
