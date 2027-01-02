package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/upgraderehearsal"
)

// ErrRehearsalBusy means a rehearsal of this database is already running.
var ErrRehearsalBusy = errors.New("a rehearsal of this database is already running")

// rehearsalHistory is how many backups are searched for the newest successful one.
const rehearsalHistory = 50

// UpgradeRehearsalStore is read only: a rehearsal never writes to the source.
type UpgradeRehearsalStore interface {
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
	ListBackupHistory(ctx context.Context, databaseName string, limit int, before *time.Time) ([]store.BackupHistory, error)
}

// UpgradeRehearsals runs major upgrade rehearsals and keeps the latest result of each
// database in memory. Share Drills with the restore drills so one concurrency cap covers both.
type UpgradeRehearsals struct {
	Store  UpgradeRehearsalStore
	Drills *DrillRunner
	// MaxBackupAge is the oldest backup worth rehearsing on; Expansion is how many times
	// larger than its backup the data is assumed to be.
	MaxBackupAge func(ctx context.Context) time.Duration
	Expansion    func(ctx context.Context) int
	WorkDir      string
	Logger       *slog.Logger

	// sandbox and free are replaced by tests.
	sandbox func(databaseName string) upgraderehearsal.Sandbox
	free    func(dir string) (uint64, bool)

	mu sync.Mutex
	// runs is keyed by database identity, so a recreated name starts empty.
	runs map[string]*rehearsal
	// leftovers holds finished runs whose copy could not be destroyed, by copy name.
	leftovers map[string]leftover
}

type leftover struct {
	sandbox upgraderehearsal.Sandbox
	copy    upgraderehearsal.Copy
}

func rehearsalKey(d *store.DesiredDatabase) string {
	// ref: c6bc2b18c3b1
	return d.Name + "\x00" + d.InstanceID + "\x00" + d.CreatedAt
}

type rehearsal struct {
	result upgraderehearsal.Result
	cancel context.CancelFunc
}

// SweepLeftovers removes what a crashed rehearsal left on disk.
func (u *UpgradeRehearsals) SweepLeftovers() { sweepRehearsalDumps(u.WorkDir) }

// Start plans a rehearsal and runs it in the background. A plan that is not allowed comes
// back with status refused and nothing is created.
func (u *UpgradeRehearsals) Start(ctx context.Context, name, toVersion string) (upgraderehearsal.Result, error) {
	var none upgraderehearsal.Result
	u.retryLeftovers(ctx)
	d, err := u.Store.GetDesiredDatabase(ctx, name)
	if err != nil {
		return none, fmt.Errorf("load database %q: %w", name, err)
	}
	history, err := u.Store.ListBackupHistory(ctx, name, rehearsalHistory, nil)
	if err != nil {
		return none, fmt.Errorf("list backups of %q: %w", name, err)
	}
	plan := upgraderehearsal.BuildPlan(u.input(ctx, d, toVersion, history))
	res := upgraderehearsal.Result{
		Database: name, Engine: d.Engine, FromVersion: d.Version, ToVersion: toVersion,
		BackupID: plan.BackupID, StartedAt: time.Now(),
	}
	if !plan.Allowed() {
		res.Status, res.Refusals = upgraderehearsal.StatusRefused, plan.Refusals
		return res, nil
	}
	res.Status = upgraderehearsal.StatusRunning

	key := rehearsalKey(d)
	u.mu.Lock()
	defer u.mu.Unlock()
	if prev := u.runs[key]; prev != nil && prev.result.Status == upgraderehearsal.StatusRunning {
		return none, ErrRehearsalBusy
	}
	release, err := u.Drills.ReserveManual(plan.BackupID)
	if err != nil {
		return none, err
	}
	// Restores twice, so it gets twice the time of a drill. Not the request's context: it outlives it.
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*u.Drills.timeout())
	run := &rehearsal{result: res, cancel: cancel}
	if u.runs == nil {
		u.runs = map[string]*rehearsal{}
	}
	u.runs[key] = run
	sandbox := u.newSandbox(name)
	go func() {
		defer cancel()
		defer release()
		out, err := (&upgraderehearsal.Runner{Sandbox: sandbox}).Run(runCtx, plan)
		if err != nil {
			out.Status, out.Error = upgraderehearsal.StatusFailed, err.Error()
		}
		if out.CleanupError != "" {
			u.log().Error("backup: upgrade rehearsal copy left behind", slog.String("copy", out.CopyName), slog.String("error", out.CleanupError))
			u.keepLeftover(sandbox, upgraderehearsal.Copy{Name: out.CopyName, Engine: out.Engine, Version: out.FromVersion})
		}
		u.log().Info("backup: upgrade rehearsal finished", slog.String("database", name), slog.String("status", string(out.Status)))
		u.mu.Lock()
		defer u.mu.Unlock()
		run.result = out
	}()
	return res, nil
}

func (u *UpgradeRehearsals) input(ctx context.Context, d *store.DesiredDatabase, toVersion string, history []store.BackupHistory) upgraderehearsal.Input {
	in := upgraderehearsal.Input{
		Source:    upgraderehearsal.Source{Name: d.Name, Engine: d.Engine, Version: d.Version},
		ToVersion: toVersion, Backups: history, Now: time.Now(),
	}
	if u.MaxBackupAge != nil {
		in.MaxBackupAge = u.MaxBackupAge(ctx)
	}
	// The size is estimated from the backup, so the source server is never asked.
	if bh, ok := upgraderehearsal.LatestBackup(d.Name, history); ok && u.Expansion != nil {
		in.DataBytes = bh.SizeBytes * int64(max(u.Expansion(ctx), 1))
	}
	free := u.free
	if free == nil {
		free = freeBytes
	}
	if n, ok := free(rehearsalDir(u.WorkDir)); ok {
		// The copy's volumes live under Docker's data root, which may be another disk.
		// A root this process cannot read (a daemon in a VM) leaves the data dir figure.
		if root, ok := u.dockerRoot(ctx); ok {
			if m, ok := free(root); ok {
				n = min(n, m)
			}
		}
		in.FreeBytes = int64(min(n, math.MaxInt64)) //nolint:gosec // capped above
	}
	return in
}

func (u *UpgradeRehearsals) dockerRoot(ctx context.Context) (string, bool) {
	if u.Drills == nil {
		return "", false
	}
	rt, ok := u.Drills.Runtime.(interface {
		DockerRootDir(ctx context.Context) (string, error)
	})
	if !ok {
		return "", false
	}
	root, err := rt.DockerRootDir(ctx)
	return root, err == nil && root != ""
}

func (u *UpgradeRehearsals) keepLeftover(sandbox upgraderehearsal.Sandbox, c upgraderehearsal.Copy) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.leftovers == nil {
		u.leftovers = map[string]leftover{}
	}
	u.leftovers[c.Name] = leftover{sandbox, c}
	// The copy holds customer data: do not wait for the next rehearsal.
	if u.Drills != nil {
		retry := u.retryLeftovers
		u.Drills.tickHook.Store(&retry)
	}
}

// retryLeftovers destroys copies earlier runs could not. Running rehearsals are never listed.
func (u *UpgradeRehearsals) retryLeftovers(ctx context.Context) {
	u.mu.Lock()
	pending := u.leftovers
	u.leftovers = nil
	u.mu.Unlock()
	for _, l := range pending {
		if err := l.sandbox.Destroy(context.WithoutCancel(ctx), l.copy); err != nil {
			u.log().Error("backup: upgrade rehearsal copy still left behind", slog.String("copy", l.copy.Name), slog.String("error", err.Error()))
			u.keepLeftover(l.sandbox, l.copy)
		}
	}
}

func (u *UpgradeRehearsals) newSandbox(name string) upgraderehearsal.Sandbox {
	if u.sandbox != nil {
		return u.sandbox(name)
	}
	return &rehearsalSandbox{drills: u.Drills, database: name, workDir: u.WorkDir}
}

// current returns the run of the database that holds this name now; nil when there is none.
func (u *UpgradeRehearsals) current(ctx context.Context, name string) (*rehearsal, error) {
	d, err := u.Store.GetDesiredDatabase(ctx, name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load database %q: %w", name, err)
	}
	if d == nil {
		return nil, nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.runs[rehearsalKey(d)], nil
}

// Status returns the latest rehearsal of the database since this process started.
func (u *UpgradeRehearsals) Status(ctx context.Context, name string) (upgraderehearsal.Result, bool, error) {
	run, err := u.current(ctx, name)
	if err != nil || run == nil {
		return upgraderehearsal.Result{}, false, err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return run.result, true, nil
}

// Cancel stops a running rehearsal; its copy is still destroyed.
func (u *UpgradeRehearsals) Cancel(ctx context.Context, name string) (bool, error) {
	run, err := u.current(ctx, name)
	if err != nil || run == nil {
		return false, err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if run.result.Status != upgraderehearsal.StatusRunning {
		return false, nil
	}
	run.cancel()
	return true, nil
}

func (u *UpgradeRehearsals) log() *slog.Logger {
	if u.Logger != nil {
		return u.Logger
	}
	return slog.Default()
}
