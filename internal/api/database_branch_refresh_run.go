package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const branchRefreshRuleID = "database-branch-refresh"

// Reasons stored on a run. They never carry database text, which could echo data.
const (
	branchRefreshWhyCheck   = "the branch or the access of the person who scheduled it could not be checked, so nothing was changed"
	branchRefreshWhyPanic   = "the refresh ended unexpectedly; the branch holds either its old data or the complete new copy"
	branchRefreshWhyColumns = "the parent has new columns without a masking rule; add rules for the sensitive ones, then save the schedule again"
	branchRefreshWhyOther   = "the refresh could not be completed, so the branch kept its old data; the control plane log has the cause"
)

var errBranchRefreshFull = errors.New("api: the most branch refreshes are already running")

// refreshStop ends a refresh with a reason that is safe to show. The branch still holds its old data unless uncertain.
type refreshStop struct {
	reason string
	// status is the state the run ends in.
	status string
	// lasting pauses the schedule, since a later run could not succeed either.
	lasting bool
}

func (e *refreshStop) Error() string { return e.reason }

func refreshSkip(reason string) error {
	// ref: 01af150467f3
	return &refreshStop{reason: reason, status: store.BranchRefreshSkipped}
}

func refreshFail(reason string) error {
	return &refreshStop{reason: reason, status: store.BranchRefreshFailed}
}

func refreshNever(reason string) error {
	return &refreshStop{reason: reason, status: store.BranchRefreshSkipped, lasting: true}
}

// branchRefreshJob is one refresh to start. sched is nil for a run started by hand.
type branchRefreshJob struct {
	run   store.DatabaseBranchRefreshRun
	sched *store.DatabaseBranchRefresh
	wg    *sync.WaitGroup
}

// branchRefresher tracks the refreshes of this process, scheduled and manual. Its zero value is ready to use.
type branchRefresher struct {
	// claimMu keeps a claim and its entry in active one step, so a claimed run is never taken for a stale one.
	claimMu sync.Mutex

	mu      sync.Mutex
	running int
	// active maps the runs this process still owns to the name of their temporary copy.
	active map[string]string
	// unsaved holds outcomes the store refused; every check tries them again.
	unsaved map[string]store.DatabaseBranchRefreshRun
}

// start claims a run and works on it in the background under workCtx, which can outlive ctx. A nil run without an error
// means there was nothing to claim.
func (s *branchRefresher) start(ctx, workCtx context.Context, rt *Router, st BranchRefreshStore, job branchRefreshJob) (*store.DatabaseBranchRefreshRun, error) {
	limits := rt.runtimeSettings.BranchRefreshLimits(ctx)
	copyName, err := newRefreshCopyName()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.running >= limits.MaxConcurrent {
		s.mu.Unlock()
		return nil, errBranchRefreshFull
	}
	s.running++
	s.mu.Unlock()
	free := func() {
		s.mu.Lock()
		s.running--
		s.mu.Unlock()
	}
	s.claimMu.Lock()
	run, claimed, err := st.ClaimDatabaseBranchRefreshRun(ctx, job.run, limits.RunsKept)
	if err != nil || !claimed || run.Status != store.BranchRefreshRunning {
		s.claimMu.Unlock()
		free()
		if err != nil || !claimed {
			return nil, err
		}
		return &run, nil
	}
	s.mu.Lock()
	if s.active == nil {
		s.active = map[string]string{}
	}
	s.active[run.ID] = copyName
	s.mu.Unlock()
	s.claimMu.Unlock()
	if job.wg != nil {
		job.wg.Add(1)
	}
	job.run = run
	go func() {
		if job.wg != nil {
			defer job.wg.Done()
		}
		defer free()
		s.work(workCtx, rt, st, job, copyName)
	}()
	return &run, nil
}

func newRefreshCopyName() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate refresh copy name: %w", err)
	}
	return "refresh-" + hex.EncodeToString(buf), nil
}

// work runs one claimed refresh and always stores an outcome on it.
func (s *branchRefresher) work(ctx context.Context, rt *Router, st BranchRefreshStore, job branchRefreshJob, copyName string) {
	begin, run := time.Now(), job.run
	branch := ""
	run.Status, run.Reason = store.BranchRefreshUnknown, branchRefreshWhyPanic
	defer func() {
		if p := recover(); p != nil {
			rt.logger.Error("api: branch refresh panicked", slog.Any("panic", p), slog.String("run_id", run.ID))
		}
		run.DurationMs, run.FinishedAt = time.Since(begin).Milliseconds(), time.Now()
		rt.reportBranchRefresh(ctx, branch, run)
		if err := s.save(ctx, st, run); err != nil {
			rt.logger.Error("api: record branch refresh failed, trying again at the next check", slog.String("run_id", run.ID), slog.String("error", err.Error()))
		}
	}()
	b, err := st.GetDatabaseBranchByID(ctx, run.BranchID)
	if err == nil {
		branch = b.DatabaseName
		run.RulesetVersion, err = rt.refreshBranch(ctx, st, b, run, job.sched, copyName)
	}
	var stop *refreshStop
	var no creatorRefusal
	switch {
	case err == nil:
		run.Status, run.Reason = store.BranchRefreshSucceeded, ""
	case errors.As(err, &stop):
		run.Status, run.Reason = stop.status, stop.reason
		if stop.lasting {
			rt.pauseRefusedRefresh(ctx, st, job.sched, stop.reason)
		}
	case errors.As(err, &no):
		run.Status, run.Reason = store.BranchRefreshSkipped, no.Error()
		rt.pauseRefusedRefresh(ctx, st, job.sched, no.Error())
	case errors.Is(err, errRefreshUnchecked):
		rt.logger.Warn("api: branch refresh check failed", slog.String("branch", branch), slog.String("run_id", run.ID), slog.String("error", err.Error()))
		run.Status, run.Reason = store.BranchRefreshSkipped, branchRefreshWhyCheck
	default:
		rt.logger.Error("api: branch refresh failed", slog.String("branch", branch), slog.String("run_id", run.ID), slog.String("error", err.Error()))
		run.Status, run.Reason = store.BranchRefreshFailed, branchRefreshWhyOther
	}
}

func (rt *Router) pauseRefusedRefresh(ctx context.Context, st BranchRefreshStore, sched *store.DatabaseBranchRefresh, reason string) {
	if sched == nil {
		return
	}
	if err := st.PauseDatabaseBranchRefresh(ctx, *sched, reason); err != nil && !errors.Is(err, store.ErrBranchRefreshNotFound) {
		rt.logger.Error("api: pause branch refresh failed", slog.String("branch_id", sched.BranchID), slog.String("error", err.Error()))
	}
}

// reportBranchRefresh logs and audits the outcome, and puts a failure in the inbox because nobody watches a schedule.
func (rt *Router) reportBranchRefresh(ctx context.Context, branch string, run store.DatabaseBranchRefreshRun) {
	rt.logger.Info("api: branch refresh ended", slog.String("branch", branch), slog.String("run_id", run.ID), slog.String("status", run.Status), slog.Int64("duration_ms", run.DurationMs))
	rt.auditBranch(ctx, nil, AuditActionDatabaseBranchRefresh, map[string]any{"branch": branch, "status": run.Status, "reason": run.Reason,
		"started_by": run.StartedBy, "principal_type": run.PrincipalType, "principal_id": run.PrincipalID, "ruleset_version": run.RulesetVersion})
	h, ok := rt.inbox.(dnsWatchHistory)
	if !ok || (run.Status != store.BranchRefreshFailed && run.Status != store.BranchRefreshUnknown) {
		return
	}
	ctx, cancel := store.AuditSaveContext(ctx)
	defer cancel()
	if err := h.RecordHistory(ctx, alerting.HistoryEntry{
		RuleID: branchRefreshRuleID, RuleName: "Database branch refresh failed", RuleKind: branchRefreshRuleID,
		ResourceID: "database-branch:" + branch + "@" + run.ID,
		Severity:   alerting.SeverityWarning, Event: alerting.EventResolved, Outcome: alerting.OutcomeSent,
		Detail: "Branch " + branch + " was not refreshed: " + run.Reason + ".",
	}); err != nil {
		rt.logger.Warn("api: branch refresh notice failed", slog.String("branch", branch), slog.String("error", err.Error()))
	}
}

// save stores a finished run's outcome, or keeps it for the next check so the run is not lost.
func (s *branchRefresher) save(ctx context.Context, st BranchRefreshStore, run store.DatabaseBranchRefreshRun) error {
	ctx, cancel := store.AuditSaveContext(ctx)
	defer cancel()
	err := st.FinishDatabaseBranchRefreshRun(ctx, run)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		if s.unsaved == nil {
			s.unsaved = map[string]store.DatabaseBranchRefreshRun{}
		}
		s.unsaved[run.ID] = run
		return err
	}
	delete(s.unsaved, run.ID)
	delete(s.active, run.ID)
	return nil
}

func (s *branchRefresher) saveUnsaved(ctx context.Context, st BranchRefreshStore) error {
	s.mu.Lock()
	runs := slices.Collect(maps.Values(s.unsaved))
	s.mu.Unlock()
	var errs []error
	for _, run := range runs {
		errs = append(errs, s.save(ctx, st, run))
	}
	return errors.Join(errs...)
}

// RunBranchRefreshes refreshes branches on their schedules until ctx ends.
func (rt *Router) RunBranchRefreshes(ctx context.Context) error {
	st := rt.branchRefreshes()
	if st == nil {
		return nil
	}
	s := &rt.branchRefresher
	var wg sync.WaitGroup
	loop := footprint.Track("branch refresh", rt.runtimeSettings.BranchRefreshLimits(ctx).CheckInterval)
	defer loop.Active()()
	defer func() {
		wg.Wait()
		if err := s.saveUnsaved(ctx, st); err != nil {
			rt.logger.Error("api: branch refresh outcomes lost at shutdown", slog.String("error", err.Error()))
		}
	}()
	for {
		begin := time.Now()
		err := s.tick(ctx, rt, st, begin, &wg)
		loop.Observe(begin, err)
		if err != nil && ctx.Err() == nil {
			rt.logger.Warn("api: branch refresh check failed", slog.String("error", err.Error()))
		}
		timer := time.NewTimer(rt.runtimeSettings.BranchRefreshLimits(ctx).CheckInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// tick starts every due refresh it has room for. One broken schedule never holds up the rest.
func (s *branchRefresher) tick(ctx context.Context, rt *Router, st BranchRefreshStore, now time.Time, wg *sync.WaitGroup) error {
	errs := []error{s.saveUnsaved(ctx, st)}
	if err := s.closeStale(ctx, rt, st, now); err != nil {
		return errors.Join(append(errs, err)...)
	}
	errs = append(errs, s.dropLeftoverCopies(ctx, rt))
	schedules, err := st.ListDatabaseBranchRefreshes(ctx)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	limits := rt.runtimeSettings.BranchRefreshLimits(ctx)
	for _, sched := range schedules {
		run, err := dueBranchRefresh(sched, now, limits)
		if err != nil {
			errs = append(errs, fmt.Errorf("refresh of branch %s: %w", sched.BranchID, err))
			continue
		}
		if run == nil {
			continue
		}
		if run.Status != store.BranchRefreshRunning {
			_, _, err = st.ClaimDatabaseBranchRefreshRun(ctx, *run, limits.RunsKept)
		} else if _, err = s.start(ctx, ctx, rt, st, branchRefreshJob{run: *run, sched: &sched, wg: wg}); errors.Is(err, errBranchRefreshFull) {
			continue
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// closeStale ends running rows nobody works on, left by a previous process.
func (s *branchRefresher) closeStale(ctx context.Context, rt *Router, st BranchRefreshStore, now time.Time) error {
	s.claimMu.Lock()
	defer s.claimMu.Unlock()
	s.mu.Lock()
	active := slices.Collect(maps.Keys(s.active))
	s.mu.Unlock()
	n, err := st.InterruptDatabaseBranchRefreshRuns(ctx, now, active)
	if n > 0 {
		rt.logger.Warn("api: branch refreshes closed as interrupted", slog.Int64("runs", n))
	}
	return err
}

// dropLeftoverCopies removes temporary copies no run of this process owns, left by a crash or a failed cleanup.
func (s *branchRefresher) dropLeftoverCopies(ctx context.Context, rt *Router) error {
	bs, ok := rt.databases.(branchAPIStore)
	if !ok {
		return nil
	}
	rows, err := bs.ListAllDatabaseBranches(ctx)
	if err != nil {
		return err
	}
	// Read after the list: a copy in the list was entered in active before it was created.
	s.mu.Lock()
	owned := slices.Collect(maps.Values(s.active))
	s.mu.Unlock()
	var errs []error
	for _, b := range rows {
		if isRefreshCopy(b) && !slices.Contains(owned, b.DatabaseName) {
			errs = append(errs, rt.dropRefreshCopy(ctx, b.DatabaseName))
		}
	}
	return errors.Join(errs...)
}

// dueBranchRefresh returns the newest occurrence that has passed, to run or to record as missed, or nil when none has.
func dueBranchRefresh(s store.DatabaseBranchRefresh, now time.Time, limits runtimesettings.BranchRefreshLimits) (*store.DatabaseBranchRefreshRun, error) {
	due, err := dueSQLRun(store.DatabaseSQLSchedule{Cron: s.Cron, Timezone: s.Timezone, LastDue: s.LastDue}, now, limits.LateWindow)
	if err != nil || due == nil {
		return nil, err
	}
	run := &store.DatabaseBranchRefreshRun{BranchID: s.BranchID, StartedBy: store.BranchRefreshBySchedule, PrincipalType: s.PrincipalType,
		PrincipalID: s.PrincipalID, DueAt: due.DueAt, StartedAt: due.StartedAt, Status: store.BranchRefreshRunning, Reason: due.Reason}
	if due.Status == store.SQLRunMissed {
		run.Status = store.BranchRefreshMissed
	}
	return run, nil
}
