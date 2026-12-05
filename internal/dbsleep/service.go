package dbsleep

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/store"
)

// Store is what sleeping and waking a database needs.
type Store interface {
	ListProjectEnvVars(ctx context.Context, projectID string) (map[string]string, error)
	ListProjectSecretEnvKeys(ctx context.Context, projectID string) ([]string, error)
	ListOrganizationEnvVarsForProject(ctx context.Context, projectID string) (map[string]string, error)
	GetProjectOrganizationID(ctx context.Context, projectID string) (string, error)
	ListOrganizationSecretEnvKeys(ctx context.Context, orgID string) ([]string, error)
	ListEnvironmentEnvVars(ctx context.Context, environmentID string) (map[string]string, error)
	ListEnvironmentSecretEnvKeys(ctx context.Context, environmentID string) ([]string, error)
	ListDatabaseBranchesByParent(ctx context.Context, parent string) ([]store.DatabaseBranch, error)
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
	SleepDatabase(ctx context.Context, name string, auto bool, since time.Time) (bool, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
	EnvironmentOfDatabase(ctx context.Context, name string) (*store.EnvironmentRef, error)
	GetDatabaseSleep(ctx context.Context, name string) (store.DatabaseSleep, error)
	WakeDatabase(ctx context.Context, name string) (bool, error)
	SetDatabaseWakeReason(ctx context.Context, name, reason string) error
	AddSleepEvent(ctx context.Context, e store.SleepEvent) (int64, error)
	ListRestoreHistory(ctx context.Context, name string) ([]store.RestoreHistory, error)
	ListPITRRestoreHistory(ctx context.Context, name string) ([]store.PITRRestoreHistory, error)
	ListBaseBackupHistory(ctx context.Context, name string) ([]store.BaseBackupHistory, error)
	ListRunningBackups(ctx context.Context, startedBefore time.Time) ([]store.BackupHistory, error)
	ListDBUpgradeRuns(ctx context.Context, name string, limit int) ([]store.DBUpgradeRun, error)
	ListMajorUpgrades(ctx context.Context, name string) ([]store.MajorUpgrade, error)
}

// Nudger asks the reconciler for an early pass.
type Nudger interface{ Nudge() }

// BlockedError reports why a database cannot sleep.
type BlockedError struct{ Blockers []Blocker }

func (e *BlockedError) Error() string {
	// ref: 8519ef65ad88
	details := make([]string, len(e.Blockers))
	for i, b := range e.Blockers {
		details[i] = b.Detail
	}
	return "database cannot sleep: " + strings.Join(details, "; ")
}

// ErrBusy means an import or restore holds the database, so it cannot be woken yet.
var ErrBusy = errors.New("an import or restore is running for this database, retry when it finishes")

// Runtime is supplied by the caller so this package stays cheap to depend on. All fields are required.
type Runtime struct {
	// Hosts are the container names that reach a database or its pooler.
	Hosts func(database string) []string
	// TryHold marks a database busy so no import or restore can start.
	TryHold func(database string) (release func(), free bool)
	// Held reports whether an import or restore holds the database.
	Held func(database string) bool
	// ProviderRef reports whether a value points at an external secret provider.
	ProviderRef func(value string) bool
}

// Service sleeps and wakes managed databases.
type Service struct {
	Store   Store
	Runtime Runtime
	Nudger  Nudger
	Logger  *slog.Logger
	Now     func() time.Time
	// Secrets lets eligibility check secret env values; without it such apps block a sleep.
	Secrets  SecretReader
	MeshZone string
	// CanSeeApp limits which app names blockers may reveal; nil shows all.
	CanSeeApp func(app string) bool
	// Assume treats these apps as already stopped; only planning may set it.
	Assume map[string]bool
}

// Request says who asked and why; Reason is a store sleep reason.
type Request struct {
	Name   string
	Reason string
	Actor  string
}

// State is a database's sleep state as callers should show it.
type State struct {
	Name           string
	Sleeping       bool
	Since          time.Time
	Stopped        bool
	LastWakeReason string
	// Blockers is empty for a sleeping database.
	Blockers []Blocker
}

var locks sync.Map

// Lock serializes sleep, wake, manual stop and manual start per database, across Service
// values. The returned func releases it.
func Lock(name string) func() {
	v, _ := locks.LoadOrStore(name, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

// load returns the database and its mark; a mark on a running database is stale and reported awake.
func (s *Service) load(ctx context.Context, name string) (*store.DesiredDatabase, store.DatabaseSleep, error) {
	d, err := s.Store.GetDesiredDatabase(ctx, name)
	if err != nil {
		return nil, store.DatabaseSleep{}, fmt.Errorf("dbsleep: get database %q: %w", name, err)
	}
	mark, err := s.Store.GetDatabaseSleep(ctx, name)
	if err != nil {
		return nil, mark, fmt.Errorf("dbsleep: get sleep state %q: %w", name, err)
	}
	mark.Sleeping = mark.Sleeping && d.Suspended
	return d, mark, nil
}

// Status reports name's sleep state and what blocks a sleep.
func (s *Service) Status(ctx context.Context, name string) (State, error) {
	d, mark, err := s.load(ctx, name)
	if err != nil {
		return State{}, err
	}
	st := State{Name: name, Sleeping: mark.Sleeping, Stopped: d.Suspended && !mark.Sleeping, LastWakeReason: mark.LastWakeReason, Blockers: []Blocker{}}
	if mark.Sleeping {
		st.Since = mark.Since
		return st, nil
	}
	f, err := s.facts(ctx, d)
	if err != nil {
		return State{}, err
	}
	st.Blockers = Evaluate(f)
	return st, nil
}

// Sleep stops the database and marks it asleep. It reports false when it already slept.
func (s *Service) Sleep(ctx context.Context, req Request) (bool, error) {
	defer Lock(req.Name)()
	d, mark, err := s.load(ctx, req.Name)
	if err != nil {
		return false, err
	}
	if mark.Sleeping {
		return false, nil
	}
	// Held until the stop lands, so no restore or import can begin between check and stop.
	release, free := s.Runtime.TryHold(req.Name)
	if free {
		defer release()
	}
	f, err := s.facts(ctx, d)
	if err != nil {
		return false, err
	}
	// facts sees our own mark, only someone else's counts.
	f.Importing = !free
	if blockers := Evaluate(f); len(blockers) > 0 {
		return false, &BlockedError{Blockers: blockers}
	}
	now := s.now()
	slept, err := s.Store.SleepDatabase(ctx, req.Name, false, now)
	if err != nil {
		return false, fmt.Errorf("dbsleep: stop %q: %w", req.Name, err)
	}
	if !slept {
		return false, &BlockedError{Blockers: Evaluate(Facts{Stopped: true})}
	}
	s.record(ctx, req, store.SleepEvent{Kind: store.SleepEventSlept, At: now})
	s.nudge()
	return true, nil
}

// Wake starts a sleeping database. It reports false when it was not asleep, so a
// database stopped by hand stays stopped.
func (s *Service) Wake(ctx context.Context, req Request) (bool, error) {
	defer Lock(req.Name)()
	_, mark, err := s.load(ctx, req.Name)
	if err != nil {
		return false, err
	}
	if !mark.Sleeping {
		return false, nil
	}
	release, free := s.Runtime.TryHold(req.Name)
	if !free {
		return false, ErrBusy
	}
	defer release()
	now := s.now()
	woke, err := s.Store.WakeDatabase(ctx, req.Name)
	if err != nil {
		s.record(ctx, req, store.SleepEvent{Kind: store.SleepEventWakeFailed, At: now, Detail: "could not start the database"})
		return false, fmt.Errorf("dbsleep: start %q: %w", req.Name, err)
	}
	if !woke {
		return false, nil
	}
	if err := s.Store.SetDatabaseWakeReason(ctx, req.Name, req.Reason); err != nil {
		s.log().Warn("dbsleep: record wake reason failed", slog.String("database", req.Name), slog.String("error", err.Error()))
	}
	ev := store.SleepEvent{Kind: store.SleepEventWoke, At: now}
	if !mark.Since.IsZero() {
		secs := int64(now.Sub(mark.Since).Seconds())
		ev.DurationSeconds = &secs
	}
	s.record(ctx, req, ev)
	s.nudge()
	return true, nil
}

func (s *Service) nudge() {
	if s.Nudger != nil {
		s.Nudger.Nudge()
	}
}

// record stores a history event; losing one never fails the sleep or wake.
func (s *Service) record(ctx context.Context, req Request, e store.SleepEvent) {
	e.ResourceKind, e.ServiceName, e.Reason, e.Actor = store.SleepResourceDatabase, req.Name, req.Reason, req.Actor
	if _, err := s.Store.AddSleepEvent(context.WithoutCancel(ctx), e); err != nil {
		s.log().Warn("dbsleep: record event failed", slog.String("database", req.Name), slog.String("error", err.Error()))
	}
}

func (s *Service) visibleNames(apps []string) (shown []string, hidden int) {
	if s.CanSeeApp == nil {
		return apps, 0
	}
	for _, a := range apps {
		if s.CanSeeApp(a) {
			shown = append(shown, a)
		} else {
			hidden++
		}
	}
	return shown, hidden
}

func (s *Service) facts(ctx context.Context, d *store.DesiredDatabase) (Facts, error) {
	f := Facts{Stopped: d.Suspended, Importing: s.Runtime.Held(d.Name)}
	fail := func(what string, err error) (Facts, error) {
		return f, fmt.Errorf("dbsleep: %s for %q: %w", what, d.Name, err)
	}
	svcs, err := s.Store.ListDesiredServices(ctx)
	if err != nil {
		return fail("list apps", err)
	}
	if f.LinkedApps, f.UnverifiedApps, err = s.runningLinks(ctx, d.Name, svcs); err != nil {
		return fail("check app links", err)
	}
	f.LinkedApps, f.HiddenLinked = s.visibleNames(f.LinkedApps)
	f.UnverifiedApps, f.HiddenUnverified = s.visibleNames(f.UnverifiedApps)
	f.PoolerEnabled = d.PoolerEnabled && d.Engine == store.EnginePostgres
	branches, err := s.Store.ListDatabaseBranchesByParent(ctx, d.Name)
	if err != nil {
		return fail("list branches", err)
	}
	for _, b := range branches {
		switch b.State {
		case dbbranch.StateRequested, dbbranch.StateCloning, dbbranch.StateResetting, dbbranch.StatePromoting:
			f.DependentsBusy++
		}
	}

	env, err := s.Store.EnvironmentOfDatabase(ctx, d.Name)
	if err != nil {
		return fail("environment check", err)
	}
	if env != nil && env.Protected {
		f.ProtectedEnv = env.Name
	}

	restores, err := s.Store.ListRestoreHistory(ctx, d.Name)
	if err != nil {
		return fail("list restores", err)
	}
	for _, r := range restores {
		f.Restoring = f.Restoring || r.Status == store.BackupStatusRunning
	}
	pitr, err := s.Store.ListPITRRestoreHistory(ctx, d.Name)
	if err != nil {
		return fail("list point in time restores", err)
	}
	for _, r := range pitr {
		f.Restoring = f.Restoring || r.Status == store.BackupStatusRunning
	}

	runs, err := s.Store.ListDBUpgradeRuns(ctx, d.Name, 0)
	if err != nil {
		return fail("list upgrade runs", err)
	}
	for _, r := range runs {
		f.Upgrading = f.Upgrading || !store.DBUpgradeTerminal(r.State)
	}
	majors, err := s.Store.ListMajorUpgrades(ctx, d.Name)
	if err != nil {
		return fail("list major upgrades", err)
	}
	for _, u := range majors {
		f.Upgrading = f.Upgrading || u.Status == store.BackupStatusRunning
	}

	// The cutoff sits ahead of now so a backup started this second still counts.
	backups, err := s.Store.ListRunningBackups(ctx, s.now().Add(time.Minute))
	if err != nil {
		return fail("list running backups", err)
	}
	for _, b := range backups {
		f.BackingUp = f.BackingUp || (b.DatabaseName == d.Name && b.ResourceKind != store.BackupResourceKindVolume)
	}
	base, err := s.Store.ListBaseBackupHistory(ctx, d.Name)
	if err != nil {
		return fail("list base backups", err)
	}
	for _, b := range base {
		f.BackingUp = f.BackingUp || b.Status == store.BackupStatusRunning
	}
	return f, nil
}
