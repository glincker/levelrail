package selfupgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// ContainerSteps is the order a container upgrade runs in. The signed index
// names the image digest, so the signature comes before the download.
var ContainerSteps = []string{
	StepSignature, StepDownload, StepProbe, StepBackup, StepMigrationCheck, StepStop, StepSwap, StepStart, StepHealth,
}

// ErrNoHelper means the image cannot finish an upgrade it was asked to take over.
var ErrNoHelper = errors.New("the new image cannot replace a running container")

// ErrRollbackRetry means the previous container is not back yet and the attempt
// is still running: the caller must run SwitchContainer again.
var ErrRollbackRetry = errors.New("rollback not finished, it will be tried again")

// ErrBusy refuses an upgrade while another one is unfinished.
var ErrBusy = errors.New("another upgrade is running or did not finish")

// errOldDown marks a rollback that stopped before the previous release was started.
var errOldDown = errors.New("previous release not started")

// ContainerPrepareDeps are the operations the running control plane does
// before it hands over. Nothing here changes the running container.
type ContainerPrepareDeps struct {
	Deps
	// CheckDisk refuses when the data volume is too full. Optional.
	CheckDisk func() error
	// ResolveImage verifies the signed index of a release and returns the image digest it names.
	ResolveImage func(ctx context.Context, tag string) (digest, detail string, err error)
	// Pull fetches the image by digest, so the engine checks its content.
	Pull func(ctx context.Context, digest string, report func(Progress)) error
	// ProbeImage runs the new image isolated and reports what it is.
	ProbeImage func(ctx context.Context) (ProbeInfo, error)
	// MigrateImage tries the new image's migrations on a copy of the snapshot.
	MigrateImage func(ctx context.Context, snapshotPath string) (int, error)
	// Handoff starts the detached helper that finishes attempt a.
	Handoff func(ctx context.Context, a Attempt) error
}

// PrepareContainer runs every step that is safe while the old container still
// serves, then starts the helper. On success the attempt is still running and
// belongs to the helper.
func PrepareContainer(ctx context.Context, d ContainerPrepareDeps, req Request) (Attempt, error) {
	// ref: c7d01400414e
	a := Attempt{
		ID: req.ID, FromVersion: req.CurrentVersion, ToVersion: req.TargetVersion, Initiator: req.Initiator,
		Outcome: OutcomeRunning, Acked: req.Acked, FromSchema: -1, ToSchema: -1, StartedAt: d.now(), Steps: []StepRecord{},
	}
	r := &runner{d: d.Deps, a: &a, healthTimeout: req.HealthTimeout}
	if out, err := r.prepareContainer(ctx, d, req); err != nil {
		return out, err
	}
	d.audit(ctx, "container upgrade "+a.FromVersion+" -> "+a.ToVersion+" started, backup "+a.BackupName)
	// From here the helper owns the journal, so nothing is saved after a successful start.
	if err := d.Handoff(ctx, a); err != nil {
		return r.cleanFail(StepStop, fmt.Errorf("start the upgrade helper: %w. Nothing was changed", err))
	}
	return a, nil
}

func (r *runner) prepareContainer(ctx context.Context, d ContainerPrepareDeps, req Request) (Attempt, error) {
	a := r.a
	ctx, end := r.begin(ctx, orDefaultLimits(d.Limits))
	defer end()
	if err := r.step(StepGuard, func() (string, error) {
		if d.CheckDisk != nil {
			if err := d.CheckDisk(); err != nil {
				return "", err
			}
		}
		return guard(req)
	}); err != nil {
		return r.refuseOrCancel(err)
	}
	schema, err := d.DBSchema(ctx)
	if err == nil {
		a.FromSchema = schema
	}
	var digest string
	if err := r.step(StepSignature, func() (detail string, err error) {
		digest, detail, err = d.ResolveImage(ctx, req.TargetVersion)
		return detail, err
	}); err != nil {
		return r.refuseOrCancel(err)
	}
	if err := r.step(StepDownload, func() (string, error) {
		return "image " + digest, d.Pull(ctx, digest, r.onProgress)
	}); err != nil {
		return r.cleanFail(StepDownload, err)
	}
	if err := r.step(StepProbe, func() (string, error) {
		probe, err := d.ProbeImage(ctx)
		if err != nil {
			return "", err
		}
		a.ToSchema = probe.Schema
		if probe.Version != req.TargetVersion {
			return "", fmt.Errorf("%w: asked for %s, image says %s", ErrVersionMismatch, req.TargetVersion, probe.Version)
		}
		if a.FromSchema > probe.Schema {
			return "", fmt.Errorf("%w: database is at schema %d, %s supports %d", ErrDowngrade, a.FromSchema, probe.Version, probe.Schema)
		}
		return fmt.Sprintf("%s, schema %d", probe.Version, probe.Schema), nil
	}); err != nil {
		return r.refuseOrCancel(err)
	}
	if err := r.step(StepBackup, func() (string, error) { return r.backupDatabase(ctx) }); err != nil {
		return r.cleanFail(StepBackup, err)
	}
	if err := r.step(StepMigrationCheck, func() (string, error) {
		if a.SnapshotPath == "" {
			return "skipped: no snapshot to try the migrations on (--skip-backup)", nil
		}
		got, err := d.MigrateImage(ctx, a.SnapshotPath)
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrMigrationCheck, err)
		}
		return fmt.Sprintf("snapshot migrates from %d to %d", a.FromSchema, got), nil
	}); err != nil {
		return r.cleanFail(StepMigrationCheck, err)
	}
	if d.Journal != nil && d.Journal.CancelRequested(a.ID) {
		return r.cleanFail(StepMigrationCheck, ErrCancelled)
	}
	return *a, nil
}

// backupDatabase takes and proves the control plane backup. The archive of the
// whole volume follows once the service is stopped.
func (r *runner) backupDatabase(ctx context.Context) (string, error) {
	d, a := r.d, r.a
	if d.AgentsOnline != nil {
		if n, err := d.AgentsOnline(ctx); err == nil {
			a.AgentsBefore = n
		}
	}
	b, err := d.Backup(ctx)
	if err != nil {
		if d.SkipBackup {
			return "no database snapshot (--skip-backup), the data volume is still archived", nil
		}
		return "", fmt.Errorf("%w. Nothing was changed", err)
	}
	a.BackupName, a.SnapshotPath, a.SnapshotAt = b.Name, b.SnapshotPath, d.now()
	detail := "database snapshot " + b.Name
	if d.SkipRestoreCheck {
		return detail + ", " + restoreCheckSkippedNote, nil
	}
	if d.VerifyBackup == nil {
		return detail, nil
	}
	note, err := d.VerifyBackup(ctx, b.SnapshotPath)
	if err != nil && !d.SkipBackup {
		return "", restoreCheckError(err)
	}
	if err != nil {
		note = "restore check FAILED but continuing (--skip-backup): " + err.Error()
	}
	return detail + ", " + note, nil
}

// ContainerSwitchDeps are the operations the detached helper does. The
// embedded Stop stops both containers and removes the new one; Start and
// WaitHealthy put the old one back, which is what a rollback needs.
type ContainerSwitchDeps struct {
	Deps
	// Archive writes and verifies the data volume archive while everything is stopped.
	Archive func(ctx context.Context) (ArchiveInfo, error)
	// Create makes the new container from the old one's live configuration and
	// returns a detail for the timeline.
	Create   func(ctx context.Context) (string, error)
	StartNew func(ctx context.Context) error
	// Settle removes the old container once the new one is accepted. It may run twice.
	Settle func(ctx context.Context)
}

// SwitchOptions bound the helper's health decisions.
type SwitchOptions struct {
	HealthTimeout time.Duration
	SoakWindow    time.Duration
}

// SwitchContainer finishes an attempt PrepareContainer handed over. Started
// again after a crash or reboot, it settles a healthy release and otherwise
// rolls back to the old container.
func SwitchContainer(ctx context.Context, d ContainerSwitchDeps, a Attempt, o SwitchOptions) (Attempt, error) {
	d.Container = true
	if a.Outcome != OutcomeRunning {
		if a.Outcome == OutcomeSucceeded {
			d.Settle(ctx)
		}
		return a, nil
	}
	if step, cause := openRollback(a); cause != nil {
		return resumeRollback(ctx, d.Deps, a, step, cause, o.HealthTimeout)
	}
	if pastPoint(a) {
		a.Current = ""
		got, err := Recover(ctx, d.Deps, a, o.HealthTimeout)
		if got.Outcome == OutcomeSucceeded {
			d.Settle(ctx)
		}
		return got, err
	}
	if o.HealthTimeout <= 0 {
		o.HealthTimeout = DefaultHealthTimeout
	}
	r := &runner{d: d.Deps, a: &a, healthTimeout: o.HealthTimeout}
	ctx, end := r.begin(ctx, orDefaultLimits(d.Limits))
	defer end()
	if err := r.step(StepStop, func() (string, error) {
		if err := d.Stop(ctx); err != nil {
			return "", err
		}
		info, err := d.Archive(ctx)
		if err != nil {
			return "", err
		}
		a.SnapshotPath, a.SnapshotAt = info.Path, d.now()
		return fmt.Sprintf("container stopped, data volume archived and read back (%d files, %d MiB)", info.Files, info.Bytes>>20), nil
	}); err != nil {
		if serr := d.Start(context.WithoutCancel(ctx)); serr != nil {
			r.dataUntouched = true
			return r.rollbackAndFinish(ctx, StepStop, fmt.Errorf("%w, and the previous container did not start: %w", err, serr))
		}
		return r.cleanFail(StepStop, err)
	}
	if err := r.step(StepSwap, func() (string, error) {
		if d.WriteMarker != nil {
			if err := d.WriteMarker(ctx, a); err != nil {
				d.log().Warn("upgrade context marker not written", slog.String("attempt", a.ID), slog.String("error", err.Error()))
			}
		}
		return d.Create(ctx)
	}); err != nil {
		r.dataUntouched = true
		return r.rollbackAndFinish(ctx, StepSwap, err)
	}
	if err := r.step(StepStart, func() (string, error) { return "", d.StartNew(ctx) }); err != nil {
		return r.rollbackAndFinish(ctx, StepStart, err)
	}
	if err := r.step(StepHealth, func() (string, error) {
		detail, err := d.Verify(ctx, o.HealthTimeout, VerifyExpect{Schema: a.ToSchema, AgentsOnline: a.AgentsBefore})
		if err != nil {
			return "", fmt.Errorf("%w: %w", ErrNotHealthy, err)
		}
		return detail, nil
	}); err != nil {
		return r.rollbackAndFinish(ctx, StepHealth, err)
	}
	if o.SoakWindow > 0 && d.SoakProbe != nil {
		if err := r.step(StepSoak, func() (string, error) {
			return soak(ctx, o.SoakWindow, d.SoakInterval, d.SoakProbe)
		}); err != nil {
			return r.rollbackAndFinish(ctx, StepSoak, err)
		}
	}
	a.Outcome, a.FinishedAt = OutcomeSucceeded, d.now()
	r.save()
	d.audit(ctx, "container upgrade "+a.FromVersion+" -> "+a.ToVersion+" succeeded")
	d.Settle(ctx)
	return a, nil
}

// openRollback finds the step a rollback of a was started for. A crash while
// the old container was being stopped counts, it may be down.
func openRollback(a Attempt) (step string, cause error) {
	stopped := false
	for _, s := range a.Steps {
		if s.Status == StatusFailed && s.Name != StepRollback && !Cancellable(s.Name) {
			return s.Name, errors.New(s.Detail)
		}
		stopped = stopped || (s.Name == StepStop && s.Status == StatusOK)
	}
	if !stopped && pastPoint(a) {
		return StepStop, errors.New("the upgrade was interrupted while the old container was stopping")
	}
	return "", nil
}

func resumeRollback(ctx context.Context, d Deps, a Attempt, step string, cause error, health time.Duration) (Attempt, error) {
	a.Current = ""
	r := &runner{d: d, a: &a, healthTimeout: health, dataUntouched: step == StepStop || step == StepSwap}
	ctx, end := r.begin(ctx, orDefaultLimits(d.Limits))
	defer end()
	return r.rollbackAndFinish(ctx, step, cause)
}

func failedRollbacks(a Attempt) int {
	n := 0
	for _, s := range a.Steps {
		if s.Name == StepRollback && s.Status == StatusFailed {
			n++
		}
	}
	return n
}

// lastResort starts the previous container after the final failed rollback, if
// there is a readable database. It refuses a newer one by itself.
func (r *runner) lastResort(ctx context.Context, err error) error {
	if _, derr := r.d.DBSchema(ctx); derr != nil {
		return fmt.Errorf("%w, and the previous container was not started because the database is not readable: %w", err, derr)
	}
	if serr := r.d.Start(ctx); serr != nil {
		return fmt.Errorf("%w, and a last start failed: %w", err, serr)
	}
	return fmt.Errorf("%w. The previous container was started on the data as it is", err)
}

func orDefaultLimits(l Limits) Limits {
	if l.Heartbeat <= 0 {
		return DefaultLimits()
	}
	return l
}

// CloseLost ends an attempt whose helper is gone for good, so it cannot block
// later upgrades.
func CloseLost(j *Journal, a Attempt, cause error) error {
	now := time.Now()
	a.Steps = append(a.Steps, StepRecord{Name: a.lastStep(), Status: StatusFailed, Detail: cause.Error(), At: now})
	a.Outcome, a.FailedStep, a.Error, a.Current, a.FinishedAt = OutcomeFailed, a.lastStep(), cause.Error(), "", now
	if err := j.Save(a); err != nil {
		return err
	}
	j.ClearSignals(a.ID)
	j.RemoveHandoff(a.ID)
	return nil
}

// Handoff is what the helper needs beyond the journal. It names containers and
// images only; the environment stays in the engine and is never written here.
type Handoff struct {
	ContainerID    string        `json:"container_id"`
	ContainerName  string        `json:"container_name"`
	RestartPolicy  string        `json:"restart_policy"`
	RestartRetries int           `json:"restart_retries"`
	OldImageRef    string        `json:"old_image_ref"`
	NewImageRef    string        `json:"new_image_ref"`
	NewImageID     string        `json:"new_image_id"`
	HealthTimeout  time.Duration `json:"health_timeout"`
	SoakWindow     time.Duration `json:"soak_window"`
	KeepArchives   int           `json:"keep_archives"`
}

func (j *Journal) handoffPath(id string) string { return filepath.Join(j.Dir, id+".handoff") }

// SaveHandoff stores h for attempt id.
func (j *Journal) SaveHandoff(id string, h Handoff) error {
	if !validID(id) {
		return fmt.Errorf("invalid attempt id %q", id)
	}
	raw, err := json.Marshal(h)
	if err != nil {
		return err
	}
	tmp := j.handoffPath(id) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write upgrade handoff: %w", err)
	}
	return os.Rename(tmp, j.handoffPath(id))
}

// LoadHandoff returns the attempt and its handoff.
func (j *Journal) LoadHandoff(id string) (Attempt, Handoff, error) {
	var h Handoff
	if !validID(id) {
		return Attempt{}, h, fmt.Errorf("invalid attempt id %q", id)
	}
	raw, err := os.ReadFile(j.handoffPath(id))
	if err == nil {
		err = json.Unmarshal(raw, &h)
	}
	if err != nil {
		return Attempt{}, h, fmt.Errorf("read upgrade handoff: %w", err)
	}
	all, err := j.List()
	if err != nil {
		return Attempt{}, h, err
	}
	for _, a := range all {
		if a.ID == id {
			return a, h, nil
		}
	}
	return Attempt{}, h, fmt.Errorf("upgrade attempt %q is not in the journal", id)
}

// RemoveHandoff deletes the handoff of id.
func (j *Journal) RemoveHandoff(id string) {
	if validID(id) {
		_ = os.Remove(j.handoffPath(id))
	}
}

// FetchSigned downloads one small release file and its signature bundle, from
// the fallback mirrors when the primary source fails.
func (f Fetcher) FetchSigned(ctx context.Context, tag, name, dir string) (file, bundle string, err error) {
	if !ValidTag(tag) {
		return "", "", fmt.Errorf("refusing unsafe release tag %q", tag)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	file, bundle = filepath.Join(dir, name), filepath.Join(dir, name+".sigstore.json")
	var errs error
	for _, base := range append([]string{f.BaseURL, f.FallbackURL}, f.FallbackURLs...) {
		if base == "" {
			continue
		}
		if err = f.fetchPair(ctx, base, tag, name, file, bundle); err == nil {
			return file, bundle, nil
		}
		errs = errors.Join(errs, err)
	}
	return "", "", errs
}
