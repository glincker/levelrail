package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbaudit"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/store"
)

// Reasons stored on a run. They never carry database text, which could echo data.
const (
	sqlRunWhyAsleep   = "the database is asleep, so this run was skipped and the database was not woken"
	sqlRunWhyStopped  = "the database is stopped"
	sqlRunWhyBusy     = "an import, restore, sleep or wake of the database was in progress"
	sqlRunWhyDown     = "the database is not reachable"
	sqlRunWhyGuard    = "the statement is not allowed any more"
	sqlRunWhyTimeout  = "the statement ran past the time limit and was cancelled"
	sqlRunWhyDatabase = "the database refused the statement; run it in the SQL console to see the message"
	sqlRunWhyFailed   = "the statement could not be sent to the database"
	sqlRunWhyUnknown  = "the database did not confirm the change, so it may or may not be applied"
	sqlRunWhyAudit    = "the audit trail is full, so no change was made"
	sqlRunWhyCheck    = "the creator's access could not be checked"
	sqlRunWhyLock     = "the stack lock of the database could not be checked"
	sqlRunWhyStopping = "the control plane was stopping"
	sqlRunWhyPanic    = "the run ended unexpectedly, so the statement may or may not have been applied"
)

// maxSQLOccurrences bounds how many passed occurrences one check walks for a schedule.
const maxSQLOccurrences = 1000

// sqlScheduler finds due statements and runs a bounded number at once.
type sqlScheduler struct {
	rt      *Router
	st      SQLScheduleStore
	running atomic.Int64
	wg      sync.WaitGroup

	// claiming keeps closing stale runs apart from a claim whose run is not in active yet.
	claiming sync.Mutex
	// launch starts a run asked for by a person; nil unless the loop is running. Guarded by claiming.
	launch func(store.DatabaseSQLSchedule, store.DatabaseSQLRun, sqlRunBy, runtimesettings.SQLScheduleLimits)

	mu sync.Mutex
	// active holds the runs this process still owns: executing, or done with an outcome not saved yet.
	active map[string]struct{}
	// unsaved holds outcomes the store refused; every check tries them again.
	unsaved map[string]store.DatabaseSQLRun
}

func newSQLScheduler(rt *Router, st SQLScheduleStore) *sqlScheduler {
	return &sqlScheduler{rt: rt, st: st, active: map[string]struct{}{}, unsaved: map[string]store.DatabaseSQLRun{}}
}

// RunSQLSchedules runs scheduled SQL until ctx ends.
func (rt *Router) RunSQLSchedules(ctx context.Context) error {
	// ref: 3fd0e1279c98
	s := newSQLScheduler(rt, rt.sqlSchedules())
	if s.st == nil {
		return nil
	}
	s.launch = func(sched store.DatabaseSQLSchedule, run store.DatabaseSQLRun, by sqlRunBy, limits runtimesettings.SQLScheduleLimits) {
		s.start(ctx, sched, run, by, limits)
	}
	rt.sqlRunner.Store(s)
	loop := footprint.Track("scheduled SQL", rt.runtimeSettings.SQLScheduleLimits(ctx).CheckInterval)
	defer loop.Active()()
	defer func() {
		rt.sqlRunner.CompareAndSwap(s, nil)
		s.claiming.Lock()
		s.launch = nil
		s.claiming.Unlock()
		s.wg.Wait()
		if err := s.saveUnsaved(ctx); err != nil {
			rt.logger.Error("api: scheduled SQL outcomes lost at shutdown", slog.String("error", err.Error()))
		}
	}()
	for {
		start := time.Now()
		err := s.tick(ctx, start)
		loop.Observe(start, err)
		if err != nil && ctx.Err() == nil {
			rt.logger.Warn("api: scheduled SQL check failed", slog.String("error", err.Error()))
		}
		timer := time.NewTimer(rt.runtimeSettings.SQLScheduleLimits(ctx).CheckInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// save stores a finished run's outcome, or keeps it for the next check so the run is not lost.
func (s *sqlScheduler) save(ctx context.Context, run store.DatabaseSQLRun, keep int) error {
	// The statement may already be applied, so a stopping process still records it.
	ctx, cancel := store.AuditSaveContext(ctx)
	defer cancel()
	err := s.st.FinishDatabaseSQLRun(ctx, run, keep)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.unsaved[run.ID] = run
		return err
	}
	delete(s.unsaved, run.ID)
	delete(s.active, run.ID)
	return nil
}

func (s *sqlScheduler) saveUnsaved(ctx context.Context) error {
	s.mu.Lock()
	runs := slices.Collect(maps.Values(s.unsaved))
	s.mu.Unlock()
	if len(runs) == 0 {
		return nil
	}
	keep := s.rt.runtimeSettings.SQLScheduleLimits(ctx).RunsKept
	var errs []error
	for _, run := range runs {
		errs = append(errs, s.save(ctx, run, keep))
	}
	return errors.Join(errs...)
}

// closeStale ends running rows nobody works on, left by a previous process or a claim whose answer was lost.
func (s *sqlScheduler) closeStale(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	active := slices.Collect(maps.Keys(s.active))
	s.mu.Unlock()
	closed, err := s.st.InterruptDatabaseSQLRuns(ctx, now, active)
	if len(closed) > 0 {
		s.rt.logger.Warn("api: scheduled SQL runs closed as interrupted", slog.Int("runs", len(closed)))
	}
	for _, c := range closed {
		// The change may be applied, and the process that sent it did not live to audit it.
		if c.Schedule.Writes {
			s.rt.recordSQLScheduleRun(ctx, c.Schedule, c.Run, sqlScheduleCreator(c.Schedule), dbviewer.Statement{Fingerprint: c.Schedule.Fingerprint}, 0, 0, nil)
		}
	}
	return err
}

// tick claims every due occurrence it has room for. One broken schedule never holds up the rest, but nothing is
// claimed until stale runs are closed, since those can pause their schedule.
func (s *sqlScheduler) tick(ctx context.Context, now time.Time) error {
	s.claiming.Lock()
	defer s.claiming.Unlock()
	errs := []error{s.saveUnsaved(ctx)}
	if err := s.closeStale(ctx, now); err != nil {
		return errors.Join(append(errs, err)...)
	}
	schedules, err := s.st.ListDatabaseSQLSchedules(ctx, "")
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	limits := s.rt.runtimeSettings.SQLScheduleLimits(ctx)
	for _, sched := range schedules {
		run, err := dueSQLRun(sched, now, limits.LateWindow)
		if err != nil {
			errs = append(errs, fmt.Errorf("schedule %s: %w", sched.ID, err))
			continue
		}
		if run == nil || (run.Status == store.SQLRunRunning && s.running.Load() >= int64(limits.MaxConcurrent)) {
			continue
		}
		claimed, ok, err := s.st.ClaimDatabaseSQLRun(ctx, *run, limits.RunsKept)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !ok || claimed.Status != store.SQLRunRunning {
			continue
		}
		s.start(ctx, sched, claimed, sqlScheduleCreator(sched), limits)
	}
	return errors.Join(errs...)
}

// sqlRunBy is who started a run: the caller of run now, or the creator for a planned one. The run always uses the
// creator's access, so this only decides whom the audit trails name.
type sqlRunBy struct{ principalType, principalID string }

func sqlScheduleCreator(s store.DatabaseSQLSchedule) sqlRunBy {
	return sqlRunBy{s.PrincipalType, s.PrincipalID}
}

// start executes a claimed run in the background. The caller holds claiming.
func (s *sqlScheduler) start(ctx context.Context, sched store.DatabaseSQLSchedule, claimed store.DatabaseSQLRun, by sqlRunBy, limits runtimesettings.SQLScheduleLimits) {
	s.mu.Lock()
	s.active[claimed.ID] = struct{}{}
	s.mu.Unlock()
	s.running.Add(1)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.running.Add(-1)
		s.run(ctx, sched, claimed, by, limits)
	}()
}

var (
	errSQLRunnerOff  = errors.New("api: the scheduled SQL loop is not running")
	errSQLRunnerFull = errors.New("api: the most scheduled statements are already running")
)

// runNow claims and starts one run outside the cron times, under the same limit and overlap check as the planned ones.
func (s *sqlScheduler) runNow(ctx context.Context, sched store.DatabaseSQLSchedule, by sqlRunBy) (store.DatabaseSQLRun, error) {
	s.claiming.Lock()
	defer s.claiming.Unlock()
	// The wait for a slow check can outlast the caller, who may have given up on this run by now.
	if err := ctx.Err(); err != nil {
		return store.DatabaseSQLRun{}, err
	}
	if s.launch == nil {
		return store.DatabaseSQLRun{}, errSQLRunnerOff
	}
	limits := s.rt.runtimeSettings.SQLScheduleLimits(ctx)
	if s.running.Load() >= int64(limits.MaxConcurrent) {
		return store.DatabaseSQLRun{}, errSQLRunnerFull
	}
	// A caller that hangs up must not leave a claimed run that nobody starts.
	ctx, cancel := store.AuditSaveContext(ctx)
	defer cancel()
	run, err := s.st.ClaimManualDatabaseSQLRun(ctx, sched.ID, time.Now(), limits.RunsKept)
	if err != nil {
		return store.DatabaseSQLRun{}, err
	}
	s.launch(sched, run, by, limits)
	return run, nil
}

// dueSQLRun returns the newest occurrence that has passed, to run or to record as missed, or nil when none has.
func dueSQLRun(s store.DatabaseSQLSchedule, now time.Time, late time.Duration) (*store.DatabaseSQLRun, error) {
	sched, loc, err := parseSQLScheduleCron(s.Cron, s.Timezone)
	if err != nil {
		return nil, err
	}
	passed, cut := scheduledtask.Occurrences(sched, loc, s.LastDue, now, maxSQLOccurrences)
	// After a long outage only the newest occurrence matters, so look back from now in growing steps.
	for back := time.Hour; cut; back *= 2 {
		if recent, _ := scheduledtask.Occurrences(sched, loc, now.Add(-back), now, maxSQLOccurrences); len(recent) > 0 {
			passed = recent
			break
		}
	}
	if len(passed) == 0 {
		return nil, nil
	}
	run := &store.DatabaseSQLRun{ScheduleID: s.ID, DueAt: passed[len(passed)-1], StartedAt: now, Status: store.SQLRunRunning}
	if now.Sub(run.DueAt) > late {
		run.Status = store.SQLRunMissed
		run.Reason = "the control plane was not running or was busy at the planned time"
	}
	return run, nil
}

// run executes one claimed occurrence and always stores an outcome on that run.
func (s *sqlScheduler) run(ctx context.Context, sched store.DatabaseSQLSchedule, run store.DatabaseSQLRun, by sqlRunBy, limits runtimesettings.SQLScheduleLimits) {
	start := time.Now()
	run.Status, run.Reason = store.SQLRunUnknown, sqlRunWhyPanic
	defer func() {
		if p := recover(); p != nil {
			s.rt.logger.Error("api: scheduled SQL run panicked", slog.String("schedule_id", sched.ID), slog.String("run_id", run.ID))
		}
		run.DurationMs, run.FinishedAt = time.Since(start).Milliseconds(), time.Now()
		if err := s.save(ctx, run, limits.RunsKept); err != nil {
			s.rt.logger.Error("api: record scheduled SQL run failed, trying again at the next check", slog.String("schedule_id", sched.ID), slog.String("run_id", run.ID), slog.String("error", err.Error()))
		}
	}()
	err := s.rt.sqlScheduleRefusal(ctx, sched)
	var no creatorRefusal
	switch {
	case errors.As(err, &no):
		run.Status, run.Reason = store.SQLRunSkipped, no.Error()
		if err := s.st.PauseDatabaseSQLSchedule(ctx, sched.DatabaseName, sched.ID, no.Error()); err != nil && !errors.Is(err, store.ErrSQLScheduleNotFound) {
			s.rt.logger.Error("api: pause scheduled SQL failed", slog.String("schedule_id", sched.ID), slog.String("error", err.Error()))
		}
		return
	case err != nil:
		s.rt.logger.Warn("api: check scheduled SQL creator failed", slog.String("schedule_id", sched.ID), slog.String("error", err.Error()))
		run.Status, run.Reason = store.SQLRunSkipped, sqlRunWhyCheck
		return
	}
	if reason := s.rt.sqlScheduleLocked(ctx, sched); reason != "" {
		run.Status, run.Reason = store.SQLRunSkipped, reason
		return
	}
	target, stmt, status, reason := s.rt.sqlScheduleTarget(ctx, sched, limits)
	if reason != "" {
		run.Status, run.Reason = status, reason
		return
	}
	s.rt.executeSQLSchedule(ctx, sched, &run, by, target, stmt, limits)
}

// sqlScheduleRefusal re-resolves the creator: a deleted, disabled, revoked or demoted principal, or one a
// policy now denies, can no longer reach the data through a schedule. A creatorRefusal is lasting; other errors are failed lookups.
func (rt *Router) sqlScheduleRefusal(ctx context.Context, s store.DatabaseSQLSchedule) error {
	if rt.auth == nil || rt.tokens == nil || rt.policies == nil {
		return errors.New("api: accounts are not configured")
	}
	abilities, err := rt.scheduleCreatorAbilities(ctx, s.PrincipalType, s.PrincipalID)
	if errors.Is(err, store.ErrUserNotFound) || errors.Is(err, store.ErrAPITokenNotFound) {
		return creatorRefusal("the creator no longer exists")
	}
	if err != nil {
		return err
	}
	action := dbauthz.ActionQuery
	if s.Writes {
		action = dbauthz.ActionWrite
	}
	resolver := &dbauthz.Resolver{Engine: &dbPolicyEngine{rt: rt}}
	d, err := resolver.Resolve(ctx, dbauthz.Caller{PrincipalType: s.PrincipalType, PrincipalID: s.PrincipalID, Abilities: abilities}, dbauthz.ResourcePrefix+s.DatabaseName, action)
	if err != nil {
		return fmt.Errorf("resolve creator access: %w", err)
	}
	if !d.Allowed {
		return creatorRefusal("the creator may no longer run this statement on this database")
	}
	return nil
}

// sqlScheduleLocked says why a change must not run now: the database belongs to a stack whose drift policy locks it.
func (rt *Router) sqlScheduleLocked(ctx context.Context, s store.DatabaseSQLSchedule) string {
	db := rt.stackLockDB()
	if !s.Writes || db == nil {
		return ""
	}
	stack, _, locked, err := lockedBy(ctx, db, []lockTarget{{kind: iac.KindDatabase, name: s.DatabaseName}})
	if err != nil {
		rt.logger.Warn("api: check scheduled SQL stack lock failed", slog.String("schedule_id", s.ID), slog.String("error", err.Error()))
		return sqlRunWhyLock
	}
	if locked {
		return "managed by stack " + stack.Name + " (drift policy lock)"
	}
	return ""
}

// sqlScheduleTarget finds the running container and checks the statement again. A reason means the statement was not sent.
func (rt *Router) sqlScheduleTarget(ctx context.Context, s store.DatabaseSQLSchedule, limits runtimesettings.SQLScheduleLimits) (t dbviewer.Target, stmt dbviewer.Statement, status, reason string) {
	desired, err := rt.databases.GetDesiredDatabase(ctx, s.DatabaseName)
	if err != nil || rt.execRuntime == nil {
		return t, stmt, store.SQLRunFailed, sqlRunWhyDown
	}
	if desired.Suspended {
		if asleep, err := rt.databaseAsleep(ctx, s.DatabaseName); err == nil && asleep {
			return t, stmt, store.SQLRunSkipped, sqlRunWhyAsleep
		}
		return t, stmt, store.SQLRunSkipped, sqlRunWhyStopped
	}
	if backup.CheckNoImport(backup.DatabaseBusyKey(s.DatabaseName)) != nil {
		return t, stmt, store.SQLRunSkipped, sqlRunWhyBusy
	}
	dialect, supported := watchDialect(desired.Engine)
	if !supported {
		return t, stmt, store.SQLRunFailed, sqlRunWhyGuard
	}
	if stmt, err = checkScheduledSQL(dialect, s.SQL, s.Writes); err != nil {
		return t, stmt, store.SQLRunFailed, sqlRunWhyGuard
	}
	reader := ""
	if dialect == dbviewer.DialectClickHouse && rt.secrets != nil {
		if ok, err := rt.secrets.Exists(ctx, s.DatabaseName, database.ClickHouseExplorerPasswordEnvKey); err == nil && ok {
			reader, err = rt.secrets.Resolve(ctx, s.DatabaseName, database.ClickHouseExplorerPasswordEnvKey)
			if err != nil {
				return t, stmt, store.SQLRunFailed, sqlRunWhyDown
			}
		}
	}
	node, err := rt.execRuntime(desired.NodeID)
	if err != nil {
		return t, stmt, store.SQLRunFailed, sqlRunWhyDown
	}
	state, err := node.InspectByName(ctx, databaseContainerName(s.DatabaseName))
	if err != nil || state == nil || !state.Running {
		return t, stmt, store.SQLRunFailed, sqlRunWhyDown
	}
	lim := rt.databaseViewerLimits(ctx)
	lim.Timeout = limits.Timeout
	return dbviewer.Target{Exec: node, ContainerID: state.ID, Dialect: dialect, Limits: lim, ReaderPassword: reader,
		SuperuserReads: rt.runtimeSettings.ExplorerSuperuserReads(ctx)}, stmt, "", ""
}

func (rt *Router) executeSQLSchedule(ctx context.Context, s store.DatabaseSQLSchedule, run *store.DatabaseSQLRun, by sqlRunBy, target dbviewer.Target, stmt dbviewer.Statement, limits runtimesettings.SQLScheduleLimits) {
	// A change holds its audit slot before it runs, as in the console.
	var slot *dbaudit.Reservation
	if s.Writes && rt.dbAudit != nil {
		var ok bool
		if slot, ok = rt.dbAudit.Reserve(ctx); !ok {
			run.Status, run.Reason = store.SQLRunSkipped, sqlRunWhyAudit
			return
		}
		defer slot.Release()
	}
	start := time.Now()
	res, err := target.Run(ctx, stmt, s.Writes)
	elapsed := time.Since(start)
	run.Status, run.Reason = sqlRunOutcome(ctx, err, elapsed, limits.Timeout)
	if s.Writes {
		viewerOverviews.invalidate(s.DatabaseName)
	}
	if err == nil {
		// A statement without a result set reports no columns, so there is no count to show.
		if len(res.Columns) > 0 {
			run.RowCount = &res.RowCount
		}
		run.Truncated = res.Truncated
		run.Sample = sqlRunSampleJSON(res, limits.SampleRows, limits.SampleBytes)
		rt.deliverSQLReport(ctx, s, res, limits)
	}
	rt.recordSQLScheduleRun(ctx, s, *run, by, stmt, res.RowCount, elapsed, slot)
}

// sqlRunOutcome maps an execution error to a status and one of our own sentences.
func sqlRunOutcome(ctx context.Context, err error, elapsed, limit time.Duration) (status, reason string) {
	var qe *dbviewer.QueryError
	switch {
	case err == nil:
		return store.SQLRunSucceeded, ""
	case errors.Is(err, dbviewer.ErrOutcomeUnknown):
		return store.SQLRunUnknown, sqlRunWhyUnknown
	case errors.Is(err, dbviewer.ErrTimeout):
		return store.SQLRunTimedOut, sqlRunWhyTimeout
	case errors.As(err, &qe):
		// The engine's own statement timeout arrives as a refusal at the limit.
		if elapsed >= limit {
			return store.SQLRunTimedOut, sqlRunWhyTimeout
		}
		return store.SQLRunFailed, sqlRunWhyDatabase
	case ctx.Err() != nil:
		return store.SQLRunInterrupted, sqlRunWhyStopping
	}
	return store.SQLRunFailed, sqlRunWhyFailed
}

// sqlRunSampleJSON keeps the first rows that fit in maxBytes, or nothing.
func sqlRunSampleJSON(res dbviewer.Result, maxRows, maxBytes int) string {
	if maxRows <= 0 || len(res.Columns) == 0 {
		return ""
	}
	for n := min(maxRows, len(res.Rows)); n >= 0; n-- {
		b, err := json.Marshal(sqlRunSample{Columns: res.Columns, Rows: res.Rows[:n]})
		if err != nil {
			return ""
		}
		if len(b) <= maxBytes {
			return string(b)
		}
	}
	return ""
}

// recordSQLScheduleRun writes the run to the creator's query history and the audit trails, like a console run.
// The audit trails name whoever started it.
func (rt *Router) recordSQLScheduleRun(ctx context.Context, s store.DatabaseSQLSchedule, run store.DatabaseSQLRun, by sqlRunBy, stmt dbviewer.Statement, rows int, elapsed time.Duration, slot *dbaudit.Reservation) {
	ctx, cancel := store.AuditSaveContext(ctx)
	defer cancel()
	log := rt.logger.With(slog.String("schedule_id", s.ID), slog.String("run_id", run.ID), slog.String("database", s.DatabaseName))
	log.Info("api: scheduled SQL ran", slog.String("status", run.Status), slog.String("fingerprint", stmt.Fingerprint), slog.Int64("duration_ms", elapsed.Milliseconds()))
	if _, err := rt.dbQueries.AddDatabaseQueryHistory(ctx, store.DatabaseQueryHistory{
		DatabaseName: s.DatabaseName, PrincipalType: s.PrincipalType, PrincipalID: s.PrincipalID, Mode: "schedule", SQL: s.SQL,
		Fingerprint: stmt.Fingerprint, OK: run.Status == store.SQLRunSucceeded, Error: run.Reason, DurationMs: elapsed.Milliseconds(), RowCount: rows,
	}, dbviewer.HistoryKeepFromEnv(nil)); err != nil {
		log.Warn("api: record scheduled SQL history failed", slog.String("error", err.Error()))
	}
	actorType := "session"
	if by.principalType == store.PrincipalTypeToken {
		actorType = "token"
	}
	actor := rt.auditActorName(ctx, actorType, by.principalID, by.principalID)
	outcome, code := sqlRunAuditOutcome(run.Status)
	ability, action := AbilityReadSensitive, dbauthz.ActionQuery
	if s.Writes {
		ability, action = AbilityRoot, dbauthz.ActionWrite
	}
	if rt.dbAudit != nil {
		ev := dbaudit.Event{At: time.Now(), DatabaseName: s.DatabaseName, PrincipalType: by.principalType, PrincipalID: by.principalID, PrincipalName: actor,
			Ability: ability, Action: string(action), OpKind: "query", Fingerprint: stmt.Fingerprint, StatementText: s.SQL, RowsReturned: int64(rows),
			DurationMs: elapsed.Milliseconds(), Outcome: outcome, ClientKind: "system"}
		if outcome != dbaudit.OutcomeOK {
			ev.ErrorClass = "schedule_" + run.Status
		}
		rt.identifyAuditDatabase(ctx, &ev)
		if slot != nil {
			rt.dbAudit.RecordReserved(ctx, ev, slot)
		} else {
			rt.dbAudit.Record(ctx, ev)
		}
	}
	if !s.Writes || rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		log.Warn("api: scheduled SQL audit id failed", slog.String("error", err.Error()))
		return
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: by.principalID, ActorName: actor, Ability: AbilityRoot, Method: http.MethodPost,
		Path:       "/api/v1/databases/" + s.DatabaseName + "/sql-schedules/" + s.ID + "/run#" + stmt.Fingerprint,
		StatusCode: code, CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system",
	}); err != nil {
		log.Warn("api: scheduled SQL audit save failed", slog.String("error", err.Error()))
	}
}

func sqlRunAuditOutcome(status string) (outcome string, code int) {
	switch status {
	case store.SQLRunSucceeded:
		return dbaudit.OutcomeOK, http.StatusOK
	case store.SQLRunTimedOut:
		return dbaudit.OutcomeTimeout, http.StatusRequestTimeout
	case store.SQLRunUnknown:
		return dbaudit.OutcomeError, http.StatusGatewayTimeout
	case store.SQLRunInterrupted:
		return dbaudit.OutcomeCancelled, http.StatusServiceUnavailable
	}
	return dbaudit.OutcomeRejected, http.StatusBadRequest
}
