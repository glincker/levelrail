package backup

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/schedulespread"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
	"github.com/glincker/levelrail/kit/ticker"
)

// ScheduleStore is the narrow store surface Scheduler needs: which
// databases currently have a due-able cron schedule, re-derived fresh
// on every tick, and the retention prune a successful scheduled run
// triggers afterward. *store.DB satisfies this structurally, the same
// "consumer defines its own narrow interface" shape HistoryStore
// (runner.go) already establishes for this package's other store
// dependency.
type ScheduleStore interface {
	ListScheduledDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
	PruneBackupHistory(ctx context.Context, databaseName string, keep int, olderThan time.Time) ([]store.PrunedBackup, error)
	// ListScheduledServiceVolumes/PruneServiceVolumeBackupHistory/
	// ResolveServiceVolumeDockerName are the volume counterparts of the
	// two database methods above plus one extra resolution step a
	// database schedule doesn't need: store.ServiceVolumeBackupConfig
	// only carries a volume's logical name (what an operator wrote in
	// app.yaml), never its real Docker volume name, so RunVolumeBackup's
	// dockerVolumeName parameter has to be resolved fresh every tick, the
	// same "re-derive, never cache" principle this whole interface
	// already follows for which databases/volumes are even scheduled.
	ListScheduledServiceVolumes(ctx context.Context) ([]store.ServiceVolumeBackupConfig, error)
	PruneServiceVolumeBackupHistory(ctx context.Context, serviceName, volumeName string, keep int, olderThan time.Time) ([]store.PrunedBackup, error)
	ResolveServiceVolumeDockerName(ctx context.Context, serviceName, volumeName string) (string, error)
}

// ScheduledBackupRunner is the surface Scheduler needs to actually run a
// backup once its schedule comes due: identical in shape to
// internal/api's own BackupRunner interface (internal/api/backups.go),
// redeclared here rather than imported across the package boundary,
// the same reasoning that file's own BackupRunner doc comment gives for
// why internal/api never imports internal/backup directly. *Runner
// satisfies this structurally, so cmd/levelrail/main.go wires the exact
// same *Runner instance into both api.WithBackupRunner (the manual
// trigger path) and NewScheduler (this one): one backup implementation,
// two ways to invoke it, exactly the design internal/spec.Backup's own
// doc comment implies by giving app.yaml a single databases[].backup
// block rather than separate manual/scheduled config shapes.
type ScheduledBackupRunner interface {
	RunBackup(ctx context.Context, historyID, databaseName, engine, containerName, targetID string) error
	// RunVolumeBackup matches api.ServiceVolumeBackupRunner's shape
	// (internal/api/app_volume_backups.go); *Runner satisfies both, the
	// volume counterpart of RunBackup's own doc comment.
	RunVolumeBackup(ctx context.Context, historyID, serviceName, volumeName, dockerVolumeName, targetID, sqlitePath string) error
	// ResolveDestination resolves a backup target ID into a live
	// Destination (*Runner.ResolveDestination, runner.go), the same
	// resolution RunBackup does internally before every upload. Needed
	// separately here because retention pruning deletes objects for a
	// pruned row's own TargetID after a run, not during one.
	ResolveDestination(ctx context.Context, targetID string) (Destination, error)
}

// ScheduledBaseBackupRunner is *BaseBackupRunner's RunBaseBackup.
type ScheduledBaseBackupRunner interface {
	RunBaseBackup(ctx context.Context, historyID, databaseName, containerName, targetID string) error
}

// BaseBackupScheduleStore is the optional store surface for databases whose
// base backups run on their own cron; a store without it keeps base backups
// tied to the dump schedule.
type BaseBackupScheduleStore interface {
	ListBaseBackupScheduledDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
}

// ScheduledVerifier matches api.BackupVerifier's shape (internal/api/backup_verify.go);
// *VerifyRunner satisfies both, so cmd/levelrail/main.go shares one instance.
type ScheduledVerifier interface {
	VerifyBackup(ctx context.Context, verificationID, backupHistoryID, engine, checkedBy string) error
}

// ScheduledVerificationCheckedBy is the CheckedBy value Scheduler records for its
// own automatic verification, distinguishing it from a manual one in the UI/CLI.
const ScheduledVerificationCheckedBy = "scheduler"

// Scheduler periodically checks which databases have a due cron
// schedule (store.DesiredDatabase's BackupSchedule/BackupTargetID/
// BackupRetain, migrations/0023_scheduled_backups.sql) and runs a.
type Scheduler struct {
	Store  ScheduleStore
	Runner ScheduledBackupRunner
	// Deleter removes the bucket object behind each pruned backup_history
	// row after a successful retention prune. nil disables object
	// deletion entirely (store rows still get pruned), the same
	// optional-capability shape this codebase already uses elsewhere
	// (e.g. backupRunner itself being nil when no master key is
	// configured, cmd/levelrail/main.go).
	Deleter Deleter
	// Verifier, if set, re-checks a scheduled backup right after it
	// succeeds (runScheduled). nil disables auto-verification, same
	// optional-capability shape as Deleter above. Set directly like Now
	// below, not a constructor param, to keep NewScheduler's signature
	// stable for existing call sites.
	Verifier ScheduledVerifier
	// BaseBackups, if set, takes a physical base backup after each scheduled
	// logical backup of a PITR-enabled database, or on the database's own base
	// backup schedule when it has one. nil disables both.
	BaseBackups ScheduledBaseBackupRunner
	// Policies and GFS enable per-volume daily/weekly/monthly retention;
	// both nil is valid and leaves only the count/age rules.
	Policies VolumePolicyLookup
	GFS      GFSStore
	// ComposeServices, if set, runs compose database service schedules; the store must also
	// satisfy ComposeServiceScheduleStore. nil disables them.
	ComposeServices ScheduledComposeServiceRunner
	// Tombstones, if set, keeps failed object deletes for retry instead of only logging them.
	Tombstones TombstoneStore
	// PruneNoticeAbove, if set, is how many backups one prune may remove before it is logged and saved to PruneAudit.
	PruneNoticeAbove func(ctx context.Context) int
	PruneAudit       PruneAuditor
	// Protector, if set, schedules newly attached volumes before each tick's runs.
	Protector *VolumeProtector
	// Maintenance, if set, prunes and checks incremental repositories.
	Maintenance *RepositoryMaintenance
	// DefaultRetentionHours, if set, gives backups with no count or age rule of their own a
	// maximum age in hours (0 keeps them). It runs right after a fresh success, so the newest backup always survives.
	DefaultRetentionHours func(ctx context.Context) int
	// DefaultLocalKeep, if set, keeps this many backups on a local disk target when the
	// resource has no rule of its own (0 turns it off). The newest is always kept.
	DefaultLocalKeep func(ctx context.Context) int
	// RunWindow, if set, returns "HH:MM-HH:MM" server local time; a due backup waits until the window is open.
	RunWindow func(ctx context.Context) string
	// CatchUpMinGap, if set, skips a daily schedule's catch-up when the last backup succeeded less than
	// this long before the missed time, as happens when the time was moved. 0 never skips.
	CatchUpMinGap func(ctx context.Context) time.Duration
	Logger        *slog.Logger
	// Now returns the current time, the same testable-clock field
	// Runner.Now already establishes in runner.go: production code
	// leaves it nil and Tick falls back to time.Now, tests set it for
	// deterministic schedule matching.
	Now func() time.Time

	mu sync.Mutex
	// armed is the expression each pending run was armed from.
	armed   map[string]string
	nextRun map[string]time.Time
	// volumeNextRun is nextRun's exact counterpart for service volumes,
	// a second map rather than one shared map with a prefixed key: a
	// database name and a "service:volume" pair could otherwise collide
	// on a pathological name (nothing stops an operator naming a database
	// the same string a volume's composite key would produce), and two
	// independent maps make that structurally impossible instead of
	// merely unlikely.
	volumeNextRun map[string]time.Time
	// baseNextRun is the next fire time of each database's own base backup
	// cron, kept apart from nextRun because the two schedules are independent.
	baseNextRun map[string]time.Time
	// composeNextRun is the next fire time of each compose database service schedule.
	composeNextRun map[string]time.Time
	// composeOrphanLogged remembers schedules of deleted apps already reported.
	composeOrphanLogged map[string]struct{}
	// caughtUp marks the schedule kinds already evaluated since boot. Only that first pass may catch up, so
	// adding or resuming a schedule later never starts a run at once.
	caughtUp map[scheduleKind]bool
	// sweepAfter is the last object tombstone tried, so ones that always fail do not hold up the rest.
	sweepAfter int64
}

// scheduleKind names one of the independent schedule lists a tick walks.
type scheduleKind string

const (
	scheduleDatabase scheduleKind = "database"
	scheduleBase     scheduleKind = "base"
	scheduleVolume   scheduleKind = "volume"
	scheduleCompose  scheduleKind = "compose"
)

func (s *Scheduler) markCaughtUp(kind scheduleKind) {
	if s.caughtUp == nil {
		s.caughtUp = make(map[scheduleKind]bool)
	}
	s.caughtUp[kind] = true
}

// NewScheduler builds a Scheduler ready to Tick or Run. logger defaults
// to slog.Default() if nil, the same convention alerting.NewEngine
// already establishes for its own logger parameter. deleter may be nil
// (see Scheduler.Deleter's own doc comment).
func NewScheduler(store ScheduleStore, runner ScheduledBackupRunner, deleter Deleter, logger *slog.Logger) *Scheduler {
	// spec: 86c604b1488d
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{
		Store:         store,
		Runner:        runner,
		Deleter:       deleter,
		Logger:        logger,
		nextRun:       make(map[string]time.Time),
		volumeNextRun: make(map[string]time.Time),
	}
}

// volumeScheduleKey is volumeNextRun's map key for one service volume:
// an unexported string, never persisted or compared against anything
// outside this in-memory map, so its exact shape only needs to be
// collision-free between two different (service, volume) pairs, which a
// literal separator neither name can itself contain (app.yaml's own
// service/volume names are plain identifiers) already guarantees.
func volumeScheduleKey(serviceName, volumeName string) string {
	return serviceName + "/" + volumeName
}

// retentionRule resolves a resource's own count and age rule, falling back to the default window only
// when it has neither.
func (s *Scheduler) retentionRule(ctx context.Context, keep, days int) (int, time.Time, bool) {
	var olderThan time.Time
	switch {
	case keep > 0 || days > 0:
		if days > 0 {
			olderThan = s.now().AddDate(0, 0, -days)
		}
	case s.DefaultRetentionHours != nil && s.DefaultRetentionHours(ctx) > 0:
		olderThan = s.now().Add(-time.Duration(s.DefaultRetentionHours(ctx)) * time.Hour)
	default:
		return 0, time.Time{}, false
	}
	return keep, olderThan, true
}

// ruleFor is retentionRule plus the local disk default: a local target with no rule of its own keeps the newest N.
func (s *Scheduler) ruleFor(ctx context.Context, targetID string, keep, days int) (int, time.Time, bool) {
	if keep == 0 && days == 0 && s.DefaultLocalKeep != nil && s.Runner != nil {
		if n := s.DefaultLocalKeep(ctx); n > 0 {
			if dest, err := s.Runner.ResolveDestination(ctx, targetID); err == nil && dest.IsLocal() {
				return n, time.Time{}, true
			}
		}
	}
	return s.retentionRule(ctx, keep, days)
}

// windowOpen reports whether scheduled backups may start now. A bad or empty window never blocks.
func (s *Scheduler) windowOpen(ctx context.Context, now time.Time) bool {
	if s.RunWindow == nil {
		return true
	}
	start, end, ok, err := runtimesettings.ParseBackupWindow(s.RunWindow(ctx))
	if err != nil || !ok {
		return true
	}
	m := now.Hour()*60 + now.Minute()
	if start < end {
		return m >= start && m < end
	}
	return m >= start || m < end
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Scheduler) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

// Tick evaluates every currently scheduled database once. Errors from an individual database
// (an invalid cron string, RunBackup itself failing, a retention prune
// failing) are collected and joined, never stopping evaluation of the
// remaining databases, the same "one broken resource must not block the
// rest" principle Tick's own doc comment traces back to
// alerting.Engine.Tick.
func (s *Scheduler) Tick(ctx context.Context) error {
	var errs []error
	if s.Protector != nil {
		if err := s.Protector.Run(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	dbs, err := s.Store.ListScheduledDatabases(ctx)
	if err != nil {
		return fmt.Errorf("backup: scheduler: list scheduled databases: %w", err)
	}

	seen := make(map[string]struct{}, len(dbs))

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, d := range dbs {
		seen[d.Name] = struct{}{}
		// Read per item: an earlier run can take longer than this schedule's interval.
		now := s.now()

		sched, perr := cronexpr.Parse(d.BackupSchedule)
		if perr != nil {
			// A schedule string that fails to parse here passed no
			// validation at write time (internal/api's own
			// handleSetBackupSchedule parses before saving), so this
			// should only actually happen if a row was written some
			// other way; logged and skipped rather than treated as a
			// Tick-ending failure, matching EvaluateThreshold's own
			// "warn and skip" handling of an unknown rule kind in
			// alerting.Engine.Tick.
			s.log().Warn("backup: scheduler: invalid schedule, skipping",
				slog.String("database", d.Name), slog.String("schedule", d.BackupSchedule), slog.String("error", perr.Error()))
			continue
		}

		loc, zerr := cronexpr.LoadZone(d.BackupTimezone)
		if zerr != nil {
			s.log().Warn("backup: scheduler: invalid time zone, skipping",
				slog.String("database", d.Name), slog.String("error", zerr.Error()))
			continue
		}

		s.forgetMoved(s.nextRun, scheduleDatabase, d.Name, zonedExpr(d.BackupSchedule, d.BackupTimezone))
		next, known := s.nextRun[d.Name]
		if !known || next.IsZero() {
			// First tick this database has been observed as scheduled:
			// arm its next fire time without running immediately. On the
			// first tick after boot a missed run is due on the next tick.
			s.armIn(s.nextRun, d.Name, d.Name, sched, loc, now, !known)
			s.catchUpDatabase(ctx, d, sched, loc, now)
			continue
		}
		if !cronexpr.Due(next, now) || !s.windowOpen(ctx, now) {
			continue
		}

		// Armed before running, not after: if RunBackup itself panics or
		// this process is killed mid-backup, the next tick still moves
		// forward to the schedule's next real occurrence instead of
		// retrying immediately in a tight loop against, most likely, the
		// same failure.
		s.armIn(s.nextRun, d.Name, d.Name, sched, loc, now, true)

		if rerr := s.runScheduled(ctx, d); errors.Is(rerr, errDatabaseBusy) {
			s.log().Info("backup: scheduled run waits until the import or restore ends", slog.String("database", d.Name))
			s.nextRun[d.Name] = next
		} else if rerr != nil {
			errs = append(errs, fmt.Errorf("database %q: %w", d.Name, rerr))
		}
	}

	s.markCaughtUp(scheduleDatabase)

	// Forget any database no longer in the scheduled set (schedule
	// cleared, database deleted, or its backup target was removed out
	// from under it, see migrations/0023's own ON DELETE SET NULL
	// comment): otherwise nextRun would grow forever and a schedule
	// re-added later under the same database name would incorrectly
	// inherit a stale armed time from before it was cleared.
	for name := range s.nextRun {
		if _, ok := seen[name]; !ok {
			delete(s.nextRun, name)
		}
	}

	if berrs := s.tickBaseBackups(ctx); berrs != nil {
		errs = append(errs, berrs)
	}

	if verrs := s.tickServiceVolumes(ctx); verrs != nil {
		errs = append(errs, verrs)
	}

	if cerrs := s.tickComposeServices(ctx); cerrs != nil {
		errs = append(errs, cerrs)
	}

	s.sweepTombstones(ctx)

	if now := s.now(); s.Maintenance != nil && s.windowOpen(ctx, now) {
		if err := s.Maintenance.Run(ctx, now); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// tickBaseBackups runs base backups for PITR databases that have their own
// schedule, whether or not they have a dump schedule. Called with s.mu held.
func (s *Scheduler) tickBaseBackups(ctx context.Context) error {
	bs, ok := s.Store.(BaseBackupScheduleStore)
	if !ok || s.BaseBackups == nil {
		return nil
	}
	dbs, err := bs.ListBaseBackupScheduledDatabases(ctx)
	if err != nil {
		return fmt.Errorf("backup: scheduler: list base backup schedules: %w", err)
	}
	if s.baseNextRun == nil {
		s.baseNextRun = make(map[string]time.Time)
	}

	seen := make(map[string]struct{}, len(dbs))
	for _, d := range dbs {
		seen[d.Name] = struct{}{}
		now := s.now()
		sched, perr := cronexpr.Parse(d.BaseBackupSchedule)
		if perr != nil {
			s.log().Warn("backup: scheduler: invalid base backup schedule, skipping",
				slog.String("database", d.Name), slog.String("schedule", d.BaseBackupSchedule), slog.String("error", perr.Error()))
			continue
		}
		s.forgetMoved(s.baseNextRun, scheduleBase, d.Name, d.BaseBackupSchedule)
		next, known := s.baseNextRun[d.Name]
		if !known || next.IsZero() {
			s.arm(s.baseNextRun, d.Name, d.Name, sched, now, !known)
			s.catchUpBase(ctx, d, sched, now)
			continue
		}
		if !cronexpr.Due(next, now) || !s.windowOpen(ctx, now) {
			continue
		}
		s.arm(s.baseNextRun, d.Name, d.Name, sched, now, true)
		// Leave it due, so it runs once the import or restore ends. Asked before the
		// stopped check, because a restore stops the database for a while.
		release, free := TryClaimBackup(d.Name)
		if !free {
			s.baseNextRun[d.Name] = next
			continue
		}
		if s.skipStopped(ctx, d) {
			release()
			continue
		}

		targetID := d.BaseBackupTargetID
		if targetID == "" {
			targetID = d.BackupTargetID
		}
		s.runScheduledBaseBackup(ctx, d, scheduledBackupContainerName(d.Name), targetID)
		release()
	}
	s.markCaughtUp(scheduleBase)
	for name := range s.baseNextRun {
		if _, ok := seen[name]; !ok {
			delete(s.baseNextRun, name)
		}
	}
	return nil
}

// tickServiceVolumes is Tick's volume evaluation, split into its own
// method rather than inlined into Tick's already-long database loop:
// identical shape (list what's due, arm-then-run, forget what's no
// longer scheduled), applied to store.ServiceVolumeBackupConfig instead
// of store.DesiredDatabase, using volumeNextRun instead of nextRun. Called
// with s.mu already held by Tick.
func (s *Scheduler) tickServiceVolumes(ctx context.Context) error {
	volumes, err := s.Store.ListScheduledServiceVolumes(ctx)
	if err != nil {
		return fmt.Errorf("backup: scheduler: list scheduled service volumes: %w", err)
	}

	seen := make(map[string]struct{}, len(volumes))
	var errs []error

	for _, v := range volumes {
		key := volumeScheduleKey(v.ServiceName, v.VolumeName)
		seen[key] = struct{}{}
		now := s.now()

		sched, perr := cronexpr.Parse(v.BackupSchedule)
		if perr != nil {
			s.log().Warn("backup: scheduler: invalid volume schedule, skipping",
				slog.String("service", v.ServiceName), slog.String("volume", v.VolumeName), slog.String("schedule", v.BackupSchedule), slog.String("error", perr.Error()))
			continue
		}

		loc, zerr := cronexpr.LoadZone(v.BackupTimezone)
		if zerr != nil {
			s.log().Warn("backup: scheduler: invalid time zone, skipping",
				slog.String("service_volume", key), slog.String("error", zerr.Error()))
			continue
		}

		s.forgetMoved(s.volumeNextRun, scheduleVolume, key, zonedExpr(v.BackupSchedule, v.BackupTimezone))
		next, known := s.volumeNextRun[key]
		if !known || next.IsZero() {
			s.armIn(s.volumeNextRun, key, key, sched, loc, now, !known)
			s.catchUpVolume(ctx, key, v, sched, now)
			continue
		}
		if !cronexpr.Due(next, now) || !s.windowOpen(ctx, now) {
			continue
		}

		s.armIn(s.volumeNextRun, key, key, sched, loc, now, true)

		if rerr := s.runScheduledVolume(ctx, v); errors.Is(rerr, errVolumeRestoreRuns) {
			s.log().Info("backup: scheduled run waits until the restore or import of this volume ends", slog.String("service_volume", key))
			s.volumeNextRun[key] = next
		} else if rerr != nil {
			errs = append(errs, fmt.Errorf("service %q volume %q: %w", v.ServiceName, v.VolumeName, rerr))
		}
	}

	s.markCaughtUp(scheduleVolume)
	for key := range s.volumeNextRun {
		if _, ok := seen[key]; !ok {
			delete(s.volumeNextRun, key)
		}
	}

	return errors.Join(errs...)
}

// errDatabaseBusy makes the scheduler try the database again on its next pass.
var errDatabaseBusy = errors.New("backup: an import or restore of this database is running")

// runScheduled runs one database's due backup and, on success, prunes
// its backup_history rows against BackupRetain and BackupRetainDays (0
// means no limit for that dimension, see PruneBackupHistory's own doc
// comment), then best-effort deletes the pruned rows' bucket objects via
// Deleter. A
// pruning failure, or an individual object delete failure, is logged,
// not returned as this call's own error: the backup itself already
// succeeded and is already durably recorded, so losing the chance to
// clean up old rows or objects this one time is a materially smaller
// problem than a backup that ran fine somehow being reported as failed
// because bookkeeping cleanup afterward didn't go perfectly, the same
// "don't let a secondary concern's failure mask the primary result"
// reasoning Engine.dispatch's own doc comment applies to a notification
// failing after a rule's state was already persisted successfully.
func (s *Scheduler) runScheduled(ctx context.Context, d store.DesiredDatabase) error {
	// A dump taken mid-import or mid-restore would capture a half-written database. Asked
	// before the stopped check, because a restore stops the database for a while.
	release, free := TryClaimBackup(d.Name)
	if !free {
		return errDatabaseBusy
	}
	defer release()
	if s.skipStopped(ctx, d) {
		return nil
	}
	historyID, err := randomScheduledBackupHistoryID()
	if err != nil {
		return fmt.Errorf("generate history id: %w", err)
	}

	containerName := scheduledBackupContainerName(d.Name)
	if runErr := s.Runner.RunBackup(ctx, historyID, d.Name, d.Engine, containerName, d.BackupTargetID); runErr != nil {
		if errors.Is(runErr, ErrRunCanceled) {
			s.log().Info("backup: scheduled run canceled", slog.String("database", d.Name), slog.String("id", historyID))
			return nil
		}
		s.log().Error("backup: scheduled run failed",
			slog.String("database", d.Name), slog.String("id", historyID), slog.String("error", runErr.Error()))
		return runErr
	}

	// Checking the copy and pruning old ones do not read the database.
	release()
	verified := s.Verifier == nil || s.verifyScheduled(ctx, d.Name, historyID, d.Engine)

	if d.PITREnabled && s.BaseBackups != nil && d.BaseBackupSchedule == "" {
		if endBase, free := TryClaimBackup(d.Name); free {
			s.runScheduledBaseBackup(ctx, d, containerName, d.BackupTargetID)
			endBase()
		}
	}

	// An unverified copy must not push a good one out of retention.
	if !verified {
		return nil
	}
	if keep, olderThan, ok := s.ruleFor(ctx, d.BackupTargetID, d.BackupRetain, d.BackupRetainDays); ok {
		pruned, pruneErr := s.Store.PruneBackupHistory(ctx, d.Name, keep, olderThan)
		if pruneErr != nil {
			s.log().Error("backup: scheduled retention prune failed",
				slog.String("database", d.Name), slog.String("error", pruneErr.Error()))
			return nil
		}
		if len(pruned) > 0 {
			s.log().Info("backup: scheduled retention pruned old backup history rows",
				slog.String("database", d.Name), slog.Int("deleted", len(pruned)))
			s.deletePrunedObjects(ctx, d.Name, pruned)
			notice := PruneNotice{Database: d.Name}
			notice.addRule(len(pruned), keep, olderThan)
			s.notePrune(ctx, notice)
		}
	}

	return nil
}

// runScheduledBaseBackup logs a failed base backup rather than failing the
// tick: the logical backup already succeeded and the failed attempt is
// visible in base backup history.
func (s *Scheduler) runScheduledBaseBackup(ctx context.Context, d store.DesiredDatabase, containerName, targetID string) {
	id, err := randomScheduledBackupHistoryID()
	if err != nil {
		s.log().Error("backup: scheduled base backup: generate id failed", slog.String("database", d.Name), slog.String("error", err.Error()))
		return
	}
	if err := s.BaseBackups.RunBaseBackup(ctx, id, d.Name, containerName, targetID); err != nil {
		s.log().Error("backup: scheduled base backup failed", slog.String("database", d.Name), slog.String("id", id), slog.String("error", err.Error()))
	}
}

// runScheduledVolume is runScheduled's exact volume counterpart:
// identical shape (run, verify, prune, best-effort delete pruned
// objects), RunVolumeBackup/PruneServiceVolumeBackupHistory standing in
// for RunBackup/PruneBackupHistory. Reuses verifyScheduled and
// deletePrunedObjects as-is rather than forking them: both already take
// their "what is this for" argument as a plain label string for logging
// only, so volumeScheduleKey's "service/volume" string fits that
// parameter exactly as well as a database name does.
func (s *Scheduler) runScheduledVolume(ctx context.Context, v store.ServiceVolumeBackupConfig) error {
	label := volumeScheduleKey(v.ServiceName, v.VolumeName)

	if skip, err := s.skipRestoring(ctx, v); skip || err != nil {
		return err
	}
	dockerVolumeName, err := s.Store.ResolveServiceVolumeDockerName(ctx, v.ServiceName, v.VolumeName)
	if err != nil {
		return fmt.Errorf("resolve docker volume name: %w", err)
	}

	historyID, err := randomScheduledBackupHistoryID()
	if err != nil {
		return fmt.Errorf("generate history id: %w", err)
	}

	if runErr := s.Runner.RunVolumeBackup(ctx, historyID, v.ServiceName, v.VolumeName, dockerVolumeName, v.BackupTargetID, v.SqlitePath); runErr != nil {
		if errors.Is(runErr, ErrRunCanceled) {
			s.log().Info("backup: scheduled volume run canceled", slog.String("service_volume", label), slog.String("id", historyID))
			return nil
		}
		s.log().Error("backup: scheduled volume run failed",
			slog.String("service_volume", label), slog.String("id", historyID), slog.String("error", runErr.Error()))
		return runErr
	}

	if s.Verifier != nil {
		// engine "" (volumes have no database engine): VerifyRunner's own
		// validateFormat treats that as "no engine-specific magic-byte
		// check available" and still runs the checksum/size checks that
		// carry most of verification's real value, see that function's
		// own doc comment.
		if !s.verifyScheduled(ctx, label, historyID, "") {
			return nil
		}
	}

	notice := s.pruneGFS(ctx, v)
	notice.App, notice.Volume = v.ServiceName, v.VolumeName
	defer func() { s.notePrune(ctx, notice) }()

	// A volume whose only rule is daily, weekly and monthly must not also get the default window.
	if v.BackupRetain == 0 && v.BackupRetainDays == 0 && s.hasRetentionPolicy(ctx, v) {
		return nil
	}
	if keep, olderThan, ok := s.ruleFor(ctx, v.BackupTargetID, v.BackupRetain, v.BackupRetainDays); ok {
		pruned, pruneErr := s.Store.PruneServiceVolumeBackupHistory(ctx, v.ServiceName, v.VolumeName, keep, olderThan)
		if pruneErr != nil {
			s.log().Error("backup: scheduled volume retention prune failed",
				slog.String("service_volume", label), slog.String("error", pruneErr.Error()))
			return nil
		}
		if len(pruned) > 0 {
			s.log().Info("backup: scheduled volume retention pruned old backup history rows",
				slog.String("service_volume", label), slog.Int("deleted", len(pruned)))
			s.deletePrunedObjects(ctx, label, pruned)
			notice.addRule(len(pruned), keep, olderThan)
		}
	}

	return nil
}

// verifyScheduled re-checks the backup historyID just created, once, and
// reports whether it passed. A failure is logged, not returned: VerifyBackup already persisted the
// outcome to store.BackupVerification, the same "don't let a secondary
// concern mask an already-successful backup" reasoning runScheduled
// applies to a retention prune failure.
func (s *Scheduler) verifyScheduled(ctx context.Context, databaseName, historyID, engine string) bool {
	verificationID, err := randomScheduledBackupVerificationID()
	if err != nil {
		s.log().Error("backup: scheduled verification: generate id failed",
			slog.String("database", databaseName), slog.String("backup_id", historyID), slog.String("error", err.Error()))
		return false
	}
	if err := s.Verifier.VerifyBackup(ctx, verificationID, historyID, engine, ScheduledVerificationCheckedBy); err != nil {
		s.log().Warn("backup: scheduled verification failed, retention prune skipped",
			slog.String("database", databaseName), slog.String("backup_id", historyID), slog.String("error", err.Error()))
		return false
	}
	return true
}

// deletePrunedObjects best-effort deletes the bucket object behind every
// row PruneBackupHistory just removed: matching this method's own caller
// (runScheduled), a failure here is logged and never turns an
// already-successful backup+prune into a reported failure. Destinations
// are resolved once per distinct TargetID and reused across rows sharing
// it, since a database's schedule normally points at one target for its
// whole pruned batch.
func (s *Scheduler) deletePrunedObjects(ctx context.Context, databaseName string, pruned []store.PrunedBackup) {
	if s.Deleter == nil {
		return
	}

	destinations := make(map[string]Destination, 1)
	for _, p := range pruned {
		dest, ok := destinations[p.TargetID]
		if !ok {
			var err error
			dest, err = s.Runner.ResolveDestination(ctx, p.TargetID)
			if err != nil {
				s.log().Error("backup: scheduled retention delete: resolve destination failed",
					slog.String("database", databaseName), slog.String("target_id", p.TargetID), slog.String("error", err.Error()))
				recordTombstone(ctx, s.Tombstones, s.log(), p.TargetID, p.ObjectKey, "", err)
				continue
			}
			destinations[p.TargetID] = dest
		}

		if err := s.Deleter.Delete(ctx, dest, p.ObjectKey); err != nil {
			s.log().Error("backup: scheduled retention delete failed",
				slog.String("database", databaseName), slog.String("object_key", p.ObjectKey), slog.String("error", err.Error()))
			recordTombstone(ctx, s.Tombstones, s.log(), p.TargetID, p.ObjectKey, destinationID(dest), err)
		}
	}
}

// Run calls Tick on interval until ctx is done.
func (s *Scheduler) Run(ctx context.Context, interval time.Duration) error {
	return footprint.Every(ctx, "backup scheduler", ticker.Safe(interval, ticker.DefaultInterval), s.log(), s.Tick)
}

// lastStart reports when a resource's newest backup attempt started; false if it never ran.
type lastStart func(ctx context.Context) (time.Time, bool, error)

// catchUp makes a run missed while the control plane was down due on the next tick.
// A resource never backed up has no anchor and waits for its next cron time.
func (s *Scheduler) catchUp(ctx context.Context, kind scheduleKind, m map[string]time.Time, key, expr string, sched *cronexpr.Schedule, now time.Time, last lastStart, status lastStatus) {
	s.catchUpIn(ctx, kind, m, key, expr, sched, nil, now, last, status)
}

// catchUpIn is catchUp for a schedule read in loc (nil is UTC).
func (s *Scheduler) catchUpIn(ctx context.Context, kind scheduleKind, m map[string]time.Time, key, expr string, sched *cronexpr.Schedule, loc *time.Location, now time.Time, last lastStart, status lastStatus) {
	if s.caughtUp[kind] {
		return
	}
	at, ran, err := last(ctx)
	if err != nil {
		s.log().Warn("backup: scheduler: read last run failed", slog.String("schedule_id", key), slog.String("error", err.Error()))
		return
	}
	if !ran {
		return
	}
	due := cronexpr.NextIn(sched, at, loc)
	if due.IsZero() || due.After(now) || s.coveredByLastRun(ctx, key, expr, due.Sub(at), status) {
		return
	}
	m[key] = now
}

// lastStatus reads how a resource's newest backup attempt ended.
type lastStatus func(ctx context.Context) (string, error)

// coveredByLastRun reports that a daily schedule's missed time is close enough after a successful backup
// to skip. A failed, unfinished or unreadable last run is never a reason to skip.
func (s *Scheduler) coveredByLastRun(ctx context.Context, key, expr string, gap time.Duration, status lastStatus) bool {
	if s.CatchUpMinGap == nil || status == nil || !schedulespread.PlainDaily(expr) || gap >= s.CatchUpMinGap(ctx) {
		return false
	}
	got, err := status(ctx)
	if err != nil {
		s.log().Warn("backup: scheduler: read last run status failed", slog.String("schedule_id", key), slog.String("error", err.Error()))
		return false
	}
	return got == store.BackupStatusSucceeded
}

func (s *Scheduler) catchUpVolume(ctx context.Context, key string, v store.ServiceVolumeBackupConfig, sched *cronexpr.Schedule, now time.Time) {
	h, ok := s.Store.(interface {
		LastVolumeBackupStart(ctx context.Context, serviceName, volumeName string) (time.Time, bool, error)
	})
	if !ok {
		return
	}
	var status lastStatus
	if st, ok := s.Store.(interface {
		LastVolumeBackupStatus(ctx context.Context, serviceName, volumeName string) (string, error)
	}); ok {
		status = func(ctx context.Context) (string, error) {
			return st.LastVolumeBackupStatus(ctx, v.ServiceName, v.VolumeName)
		}
	}
	// The tick already skipped a zone that does not load.
	loc, _ := cronexpr.LoadZone(v.BackupTimezone)
	s.catchUpIn(ctx, scheduleVolume, s.volumeNextRun, key, v.BackupSchedule, sched, loc, now, func(ctx context.Context) (time.Time, bool, error) {
		return h.LastVolumeBackupStart(ctx, v.ServiceName, v.VolumeName)
	}, status)
}

func (s *Scheduler) catchUpDatabase(ctx context.Context, d store.DesiredDatabase, sched *cronexpr.Schedule, loc *time.Location, now time.Time) {
	h, ok := s.Store.(interface {
		LastDatabaseBackupStart(ctx context.Context, d store.DesiredDatabase) (time.Time, bool, error)
	})
	if !ok {
		return
	}
	var status lastStatus
	if st, ok := s.Store.(interface {
		LastDatabaseBackupStatus(ctx context.Context, database string) (string, error)
	}); ok {
		status = func(ctx context.Context) (string, error) { return st.LastDatabaseBackupStatus(ctx, d.Name) }
	}
	s.catchUpIn(ctx, scheduleDatabase, s.nextRun, d.Name, d.BackupSchedule, sched, loc, now, func(ctx context.Context) (time.Time, bool, error) {
		return h.LastDatabaseBackupStart(ctx, d)
	}, status)
}

func (s *Scheduler) catchUpBase(ctx context.Context, d store.DesiredDatabase, sched *cronexpr.Schedule, now time.Time) {
	h, ok := s.Store.(interface {
		LastBaseBackupStart(ctx context.Context, d store.DesiredDatabase) (time.Time, bool, error)
	})
	if !ok {
		return
	}
	var status lastStatus
	if st, ok := s.Store.(interface {
		LastBaseBackupStatus(ctx context.Context, database string) (string, error)
	}); ok {
		status = func(ctx context.Context) (string, error) { return st.LastBaseBackupStatus(ctx, d.Name) }
	}
	s.catchUp(ctx, scheduleBase, s.baseNextRun, d.Name, d.BaseBackupSchedule, sched, now, func(ctx context.Context) (time.Time, bool, error) {
		return h.LastBaseBackupStart(ctx, d)
	}, status)
}

func (s *Scheduler) hasRetentionPolicy(ctx context.Context, v store.ServiceVolumeBackupConfig) bool {
	if s.GFS == nil || s.Policies == nil {
		return false
	}
	p, err := s.Policies.GetVolumeBackupPolicy(ctx, v.ServiceName, v.VolumeName)
	return err == nil && p.HasRetention()
}

// scheduledBackupContainerName mirrors internal/api/backups.go's own
// databaseContainerName exactly ("db-" + name): the same
// duplicate-the-format-instead-of-importing-across-the-boundary tradeoff
// that function's own doc comment explains, applied to this package's
// symmetric situation (Scheduler needs the container name RunBackup
// itself expects, the same as handleTriggerBackup does, but importing
// internal/api from internal/backup to reuse the one function would
// invert this package's own dependency direction: internal/api already
// depends on internal/backup, not the other way around).
func scheduledBackupContainerName(dbName string) string {
	return "db-" + dbName
}

// randomScheduledBackupHistoryID mirrors internal/api/backups.go's own
// randomBackupHistoryID exactly (9 random bytes, URL-safe base64, the
// same "bkh_" prefix): a scheduled run and a manually triggered one
// write to the identical backup_history table and should be visually
// indistinguishable as backup history entries, since from
// store.BackupHistory's own perspective they are the same kind of row,
// only the trigger differs. Duplicated rather than imported, the same
// boundary reasoning scheduledBackupContainerName's own doc comment
// gives.
func randomScheduledBackupHistoryID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("backup: generate scheduled backup history id: %w", err)
	}
	return "bkh_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// randomScheduledBackupVerificationID mirrors api's own
// randomBackupVerificationID (backup_verify.go): 9 random bytes,
// URL-safe base64, "bkv_" prefix.
func randomScheduledBackupVerificationID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("backup: generate scheduled backup verification id: %w", err)
	}
	return "bkv_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// forgetMoved drops a pending run armed from an older expression, so a moved schedule
// does not run at the old time and again at the new one. A run already due and waiting is kept.
func (s *Scheduler) forgetMoved(m map[string]time.Time, kind scheduleKind, key, expr string) {
	if s.armed == nil {
		s.armed = make(map[string]string)
	}
	id := string(kind) + "|" + key
	if was, ok := s.armed[id]; ok && was != expr {
		if p := m[key]; p.After(s.now()) {
			delete(m, key)
		}
	}
	s.armed[id] = expr
}

// arm stores the schedule's next run; an unknown next run is stored as zero
// (never due) and logged once, so an impossible schedule cannot loop.
func (s *Scheduler) arm(m map[string]time.Time, key, id string, sched *cronexpr.Schedule, now time.Time, warn bool) {
	s.armIn(m, key, id, sched, nil, now, warn)
}

// zonedExpr makes a changed time zone count as a moved schedule.
func zonedExpr(expr, zone string) string {
	if zone == "" {
		return expr
	}
	return expr + " " + zone
}

// armIn is arm for a schedule read in loc (nil is UTC).
func (s *Scheduler) armIn(m map[string]time.Time, key, id string, sched *cronexpr.Schedule, loc *time.Location, now time.Time, warn bool) {
	next := cronexpr.NextIn(sched, now, loc)
	m[key] = next
	if next.IsZero() && warn {
		s.log().Warn("backup: scheduler: schedule never runs, skipping", slog.String("schedule_id", id))
	}
}
