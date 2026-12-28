package selfupgrade

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/glincker/levelrail/kit/semver"
)

// DefaultHealthTimeout bounds how long a new release may take to become
// healthy before the previous binary and data are put back.
const DefaultHealthTimeout = 90 * time.Second

// DefaultRollbackHealthFloor is the least time a restored previous release
// gets to boot, migrate and answer, whatever --timeout the new release got.
const DefaultRollbackHealthFloor = 60 * time.Second

// ProbeInfo is what a downloaded binary reports about itself.
type ProbeInfo struct {
	Version string
	Schema  int
}

// BackupInfo names the pre-upgrade restore point.
type BackupInfo struct {
	Name         string
	SnapshotPath string
}

// Deps are the host operations Apply drives. Tests fake them; the host
// command wires real ones (HTTPS, cosign, systemd, sqlite, filesystem).
type Deps struct {
	BinaryPath string
	WorkDir    string
	Asset      string
	Journal    *Journal
	Log        *slog.Logger
	Now        func() time.Time

	Fetch     func(ctx context.Context, tag, asset, dir string) (Fetched, error)
	VerifySig func(ctx context.Context, checksumsPath, bundlePath string) (string, error)
	Probe     func(ctx context.Context, binary string) (ProbeInfo, error)
	DBSchema  func(ctx context.Context) (int, error)
	Backup    func(ctx context.Context) (BackupInfo, error)
	// SkipBackup lets a failed Backup continue with no snapshot: the binary
	// still rolls back, the database does not. Set only by an explicit operator flag.
	SkipBackup bool
	// SkipRestoreCheck takes the backup but does not test-restore it; a failed backup still stops.
	SkipRestoreCheck bool
	// Container words a rollback for an image instead of a binary.
	Container bool
	// Engine delivers the optional decision engine for the target; its failures never fail the upgrade.
	Engine      EngineUpdater
	MigrateTest func(ctx context.Context, binary, snapshotPath string) (int, error)
	Stop        func(ctx context.Context) error
	Start       func(ctx context.Context) error
	WaitHealthy func(ctx context.Context, timeout time.Duration) error
	// ConfirmBackup proves the snapshot is complete and readable, so a rollback can use it. Without
	// it no failed check is ever downgraded to a warning.
	ConfirmBackup func(ctx context.Context, snapshotPath string) error
	// VerifyBackup test-restores the snapshot into a scratch copy. A failure only warns. Optional.
	VerifyBackup func(ctx context.Context, snapshotPath string) (string, error)
	// RestorePoint keeps the snapshot, keys, binary and unit file as a restore point
	// and returns its id. A failure blocks, except ErrNoMasterKeyCopy, which comes with
	// a valid id and warns. Optional.
	RestorePoint func(ctx context.Context, a Attempt, snapshotPath string) (string, error)
	// AgentsOnline counts connected agents before the stop, for Verify. Optional.
	AgentsOnline func(ctx context.Context) (int, error)
	// Verify judges the new release inside the health window. When nil,
	// WaitHealthy alone decides.
	Verify func(ctx context.Context, window time.Duration, want VerifyExpect) (string, error)
	// SoakProbe answers one health check while the soak window runs. Optional.
	SoakProbe    func(ctx context.Context) error
	SoakInterval time.Duration
	// RestoreUnit puts a saved unit file back and reloads the service manager.
	RestoreUnit func(ctx context.Context, savedPath string) error
	// RestoreDB puts the snapshot in place of the live database and returns
	// where the replaced database was kept.
	RestoreDB func(ctx context.Context, snapshotPath string) (string, error)
	// Limits bound progress and liveness; the zero value uses the defaults.
	Limits      Limits
	WriteMarker func(ctx context.Context, a Attempt) error
	ClearMarker func()
	Audit       func(ctx context.Context, detail string) error
}

// VerifyExpect is what a healthy new release must show.
type VerifyExpect struct {
	// Schema is the database schema head of the new release.
	Schema int
	// AgentsOnline is how many agents were connected before the upgrade.
	AgentsOnline int
}

// Request is one upgrade the operator asked for.
type Request struct {
	ID             string
	CurrentVersion string
	TargetVersion  string
	Initiator      string
	Breaking       []Breaking
	Acked          []string
	HealthTimeout  time.Duration
	// SoakWindow is how long the new release must stay healthy before the
	// upgrade settles. Zero skips the soak.
	SoakWindow time.Duration
}

// Apply runs the upgrade: guard, download, verify, back up, migration dry
// run, swap, restart, health check, and rollback on failure. Nothing on the
// host changes before the stop step. err is nil only on success.
func Apply(ctx context.Context, d Deps, req Request) (Attempt, error) {
	if req.HealthTimeout <= 0 {
		req.HealthTimeout = DefaultHealthTimeout
	}
	a := Attempt{
		ID: req.ID, FromVersion: req.CurrentVersion, ToVersion: req.TargetVersion, Initiator: req.Initiator,
		Outcome: OutcomeRunning, Acked: req.Acked, FromSchema: -1, ToSchema: -1, StartedAt: d.now(), Steps: []StepRecord{},
	}
	r := &runner{d: d, a: &a, healthTimeout: req.HealthTimeout}
	limits := d.Limits
	if limits.Heartbeat <= 0 {
		limits = DefaultLimits()
	}
	ctx, endRun := r.begin(ctx, limits)
	defer endRun()
	if err := r.step(StepGuard, func() (string, error) {
		detail, err := guard(req)
		if err != nil {
			return detail, withNextStep(err, nextStepGuard)
		}
		return detail, r.readFromSchema(ctx)
	}); err != nil {
		return r.refuseOrCancel(err)
	}
	var fetched Fetched
	if err := r.step(StepDownload, func() (string, error) {
		var err error
		fetched, err = d.Fetch(ctx, req.TargetVersion, d.Asset, d.WorkDir)
		return d.Asset + " " + req.TargetVersion, err
	}); err != nil {
		return r.cleanFail(StepDownload, err)
	}
	defer func() { _ = os.RemoveAll(d.WorkDir) }()
	if err := r.step(StepChecksum, func() (string, error) {
		return "sha256 matches checksums.txt", VerifyChecksum(fetched.BinaryPath, fetched.ChecksumsPath, d.Asset)
	}); err != nil {
		return r.refuseOrCancel(err)
	}
	if err := r.step(StepSignature, func() (string, error) {
		detail, err := r.retryTemporary(ctx, func() (string, error) { return d.VerifySig(ctx, fetched.ChecksumsPath, fetched.BundlePath) })
		return detail, withNextStep(err, nextStepSignature)
	}); err != nil {
		return r.refuseOrCancel(err)
	}
	var probe ProbeInfo
	if err := r.step(StepProbe, func() (string, error) {
		var err error
		probe, err = d.Probe(ctx, fetched.BinaryPath)
		if err != nil {
			return "", err
		}
		a.ToSchema = probe.Schema
		if probe.Version != req.TargetVersion {
			return "", fmt.Errorf("%w: asked for %s, binary says %s", ErrVersionMismatch, req.TargetVersion, probe.Version)
		}
		if a.FromSchema > probe.Schema {
			return "", fmt.Errorf("%w: database is at schema %d, %s supports %d. Use rollback to go back to an older release", ErrDowngrade, a.FromSchema, probe.Version, probe.Schema)
		}
		return fmt.Sprintf("%s, schema %d", probe.Version, probe.Schema), nil
	}); err != nil {
		return r.refuseOrCancel(err)
	}
	if err := r.step(StepBackup, func() (string, error) {
		detail, err := r.takeBackup(ctx)
		if err != nil && (!d.SkipBackup || ctx.Err() != nil) {
			return "", fmt.Errorf("%w. Nothing was changed; fix the cause, then choose Retry on Settings > Updates (--skip-backup on the host upgrades without a restore point)", err)
		}
		if err != nil {
			detail = "no database snapshot (--skip-backup)"
		}
		detail += ", previous binary kept"
		a.PrevBinary = d.BinaryPath + ".prev"
		if err := copyExecutable(d.BinaryPath, a.PrevBinary); err != nil {
			return "", fmt.Errorf("keep previous binary: %w", err)
		}
		if d.AgentsOnline != nil {
			if n, err := d.AgentsOnline(ctx); err == nil {
				a.AgentsBefore = n
			}
		}
		if d.RestorePoint != nil && a.SnapshotPath != "" {
			id, err := d.RestorePoint(ctx, a, a.SnapshotPath)
			if errors.Is(err, ErrNoMasterKeyCopy) {
				detail += ", WARNING: " + err.Error()
				err = r.judge(CheckKeyCopy, VerdictInconclusive, err)
			}
			if err != nil {
				return "", fmt.Errorf("keep restore point: %w", err)
			}
			a.RestorePointID = id
			detail += ", restore point " + id
		}
		return detail, nil
	}); err != nil {
		return r.cleanFail(StepBackup, err)
	}
	if err := r.step(StepMigrationCheck, func() (string, error) {
		return r.checkMigrations(ctx, func(ctx context.Context) (int, error) { return d.MigrateTest(ctx, fetched.BinaryPath, a.SnapshotPath) })
	}); err != nil {
		return r.cleanFail(StepMigrationCheck, err)
	}

	d.stageEngine(ctx, req.TargetVersion)
	d.audit(ctx, "self-upgrade "+a.FromVersion+" -> "+a.ToVersion+" started, backup "+a.BackupName)
	if err := r.step(StepStop, func() (string, error) { return "", d.Stop(ctx) }); err != nil {
		_ = d.Start(context.WithoutCancel(ctx))
		return r.cleanFail(StepStop, err)
	}
	if err := r.step(StepSwap, func() (string, error) {
		if err := swapBinary(fetched.BinaryPath, d.BinaryPath); err != nil {
			return "", err
		}
		a.SwappedBinary = true
		if d.WriteMarker != nil {
			if err := d.WriteMarker(ctx, a); err != nil {
				d.log().Warn("upgrade context marker not written", slog.String("attempt", a.ID), slog.String("error", err.Error()))
			}
		}
		d.installEngine()
		return "binary replaced", nil
	}); err != nil {
		// The new release never ran, so it cannot have changed the data.
		r.dataUntouched = true
		return r.rollbackAndFinish(ctx, StepSwap, err)
	}
	if err := r.step(StepStart, func() (string, error) { return "", d.Start(ctx) }); err != nil {
		return r.rollbackAndFinish(ctx, StepStart, err)
	}
	if err := r.step(StepHealth, func() (string, error) {
		if d.Verify != nil {
			return r.verifyHealth(ctx, a.HealthWindow(req.HealthTimeout), VerifyExpect{Schema: probe.Schema, AgentsOnline: a.AgentsBefore})
		}
		if err := d.WaitHealthy(ctx, a.HealthWindow(req.HealthTimeout)); err != nil {
			return "", fmt.Errorf("%w: %w", ErrNotHealthy, err)
		}
		return "healthz and readyz answered", nil
	}); err != nil {
		return r.rollbackAndFinish(ctx, StepHealth, err)
	}
	if req.SoakWindow > 0 && d.SoakProbe != nil {
		if err := r.step(StepSoak, func() (string, error) {
			return soak(ctx, req.SoakWindow, d.SoakInterval, d.SoakProbe)
		}); err != nil {
			return r.rollbackAndFinish(ctx, StepSoak, err)
		}
	}
	a.Outcome, a.FinishedAt = OutcomeSucceeded, d.now()
	r.save()
	d.audit(ctx, "self-upgrade "+a.FromVersion+" -> "+a.ToVersion+" succeeded"+a.warningSummary())
	_ = os.Remove(a.PrevBinary)
	d.commitEngine()
	return a, nil
}

// Recover finishes an attempt whose host command died mid-way: closes one that
// never stopped the service, rolls back one that did, confirms a healthy one.
func Recover(ctx context.Context, d Deps, a Attempt, healthTimeout time.Duration) (Attempt, error) {
	if healthTimeout <= 0 {
		healthTimeout = DefaultHealthTimeout
	}
	r := &runner{d: d, a: &a, healthTimeout: healthTimeout}
	stopped := false
	healthy := false
	for _, s := range a.Steps {
		if s.Name == StepStop && s.Status == StatusOK {
			stopped = true
		}
		if s.Name == StepHealth && s.Status == StatusOK {
			healthy = true
		}
	}
	interrupted := errors.New("host command was interrupted")
	// Steps holds finished steps only, so the one in flight when the host died is Current.
	step := a.Current
	if step == "" {
		step = a.lastStep()
	}
	a.Current = ""
	switch {
	case healthy:
		d.commitEngine()
		a.Outcome, a.FinishedAt = OutcomeSucceeded, d.now()
		r.save()
		return a, nil
	case !stopped:
		_ = d.Start(ctx)
		a.Steps = append(a.Steps, StepRecord{Name: StepRollback, Status: StatusSkipped, Detail: "interrupted before the service was stopped, nothing to undo", At: d.now()})
		a.Outcome, a.FailedStep, a.Error, a.FinishedAt = OutcomeFailed, step, interrupted.Error(), d.now()
		r.save()
		return a, interrupted
	}
	return r.rollbackAndFinish(ctx, step, interrupted)
}

// CheckTarget is the tag and version-order part of the guard, shared with dry runs.
func CheckTarget(current, target string) error {
	if !ValidTag(target) {
		return fmt.Errorf("refusing unsafe release tag %q", target)
	}
	if cmp, ok := semver.Compare(target, current); ok {
		switch {
		case cmp == 0:
			return fmt.Errorf("already running %s", current)
		case cmp < 0:
			return fmt.Errorf("%w: %s is older than the running %s. Use rollback to return to an older release", ErrDowngrade, target, current)
		}
	}
	return nil
}

// readFromSchema records the schema a rollback compares against, so an upgrade never starts without it.
func (r *runner) readFromSchema(ctx context.Context) error {
	schema, err := r.d.DBSchema(ctx)
	if err != nil {
		return withNextStep(fmt.Errorf("cannot read the database schema: %w", err), nextStepSchema)
	}
	r.a.FromSchema = schema
	return nil
}

func guard(req Request) (string, error) {
	if err := CheckTarget(req.CurrentVersion, req.TargetVersion); err != nil {
		return "", err
	}
	if missing := MissingAcks(req.Breaking, req.Acked); len(missing) > 0 {
		return "", AckError(missing)
	}
	return fmt.Sprintf("%s to %s, %d breaking change(s) acknowledged", req.CurrentVersion, req.TargetVersion, len(req.Breaking)), nil
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d Deps) log() *slog.Logger {
	if d.Log != nil {
		return d.Log
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func (d Deps) audit(ctx context.Context, detail string) {
	if d.Audit == nil {
		return
	}
	if err := d.Audit(ctx, detail); err != nil {
		d.log().Warn("self-upgrade audit entry failed", slog.String("error", err.Error()))
	}
}
