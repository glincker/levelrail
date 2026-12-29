package rehydrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// RunStore persists the latest report so it survives a restart mid-recovery.
type RunStore interface {
	SaveRehydrateRun(ctx context.Context, r store.RehydrateRun) error
	LatestRehydrateRun(ctx context.Context) (store.RehydrateRun, error)
}

// Service plans, runs and remembers rehydrate passes. One run at a time.
type Service struct {
	Inventory Inventory
	Restorer  Restorer // nil means restores are not configured
	Store     RunStore // nil keeps the report in memory only
	Config    Config
	Logger    *slog.Logger
	Now       func() time.Time
	// EmptiedAt is when a control plane restore emptied the data, zero when none did.
	EmptiedAt func() (time.Time, error)
	// RestoredAt is when the control plane last went back to older data, a rollback included, zero when it never did.
	RestoredAt func() (time.Time, error)
	// Apps stops apps while their data is restored; nil leaves them running.
	Apps AppGate

	// persistMu keeps a slower save from overwriting a newer snapshot.
	persistMu sync.Mutex

	mu       sync.Mutex
	canceled bool
	running  bool
	current  *Report
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Plan is a dry run: it changes nothing.
func (s *Service) Plan(ctx context.Context, opts PlanOptions) (Report, error) {
	opts, err := s.withCutoff(ctx, opts)
	if err != nil {
		return Report{}, err
	}
	rep, err := BuildPlan(ctx, s.Inventory, s.Config, opts, s.now())
	if err != nil {
		return Report{}, err
	}
	s.applySafety(ctx, &rep, opts, Report{})
	return rep, nil
}

func (s *Service) withCutoff(ctx context.Context, opts PlanOptions) (PlanOptions, error) {
	if s.EmptiedAt == nil {
		return opts, nil
	}
	at, err := s.EmptiedAt()
	if err != nil {
		return opts, fmt.Errorf("rehydrate: read restore time: %w", err)
	}
	if at.IsZero() {
		return opts, nil
	}
	prev, ok, err := s.Report(ctx)
	if err != nil {
		return opts, err
	}
	opts.emptiedAt, opts.restored = at, map[string]bool{}
	// The restored database can carry a report from before the restore, which proves nothing.
	if ok && prev.GeneratedAt.After(at) {
		for _, it := range prev.Items {
			if it.Status == StatusSucceeded || it.Reason == ReasonAlreadyRestored {
				opts.restored[it.ID] = true
			}
		}
	}
	return opts, nil
}

// planRun builds the plan a run works, narrowed to the last failures on a retry.
func (s *Service) planRun(ctx context.Context, opts PlanOptions) (Report, error) {
	opts, err := s.withCutoff(ctx, opts)
	if err != nil {
		return Report{}, err
	}
	prev, ok, err := s.Report(ctx)
	if err != nil {
		return Report{}, err
	}
	if !opts.OnlyFailed {
		rep, err := BuildPlan(ctx, s.Inventory, s.Config, opts, s.now())
		if err != nil {
			return Report{}, err
		}
		s.applySafety(ctx, &rep, opts, Report{})
		rep.Held = stillHeld(prev)
		return rep, nil
	}
	if !ok || !hasRetryable(prev) {
		return Report{}, ErrNothingToRetry
	}
	unmeasured := opts
	unmeasured.BytesPerSecond = 0
	unmeasured.pinned = pinnedBackups(prev)
	rep, err := BuildPlan(ctx, s.Inventory, s.Config, unmeasured, s.now())
	if err != nil {
		return Report{}, err
	}
	keepOnlyFailed(&rep, prev)
	s.applySafety(ctx, &rep, opts, prev)
	if len(opts.Only) > 0 && !keepUnchosen(&rep, prev, opts.Only) {
		return Report{}, ErrNothingToRetry
	}
	rep.Held = stillHeld(prev)
	rep.Summary = summarize(rep.Items)
	applyEstimates(&rep, opts.BytesPerSecond)
	return rep, nil
}

// Start builds the plan and works it in the background. It returns the report
// in its initial running state.
func (s *Service) Start(ctx context.Context, opts PlanOptions) (Report, error) {
	if s.Restorer == nil {
		return Report{}, ErrNotConfigured
	}
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return Report{}, ErrBusy
	}
	s.running, s.canceled = true, false
	s.mu.Unlock()

	rep, err := s.planRun(ctx, opts)
	if err != nil {
		s.release()
		return Report{}, err
	}
	rep.Mode, rep.State = ModeRun, StateRunning
	s.mu.Lock()
	s.current = &rep
	snap := snapshot(&rep)
	s.mu.Unlock()
	s.save(ctx, &rep)
	go s.execute(&rep) //nolint:gosec // the run outlives the request that started it
	snap.Outcome = BuildOutcome(snap, true)
	return snap, nil
}

func (s *Service) release() {
	s.mu.Lock()
	s.running = false
	s.mu.Unlock()
}

func snapshot(r *Report) Report {
	cp := *r
	cp.Items = append([]Item(nil), r.Items...)
	cp.Held = append([]HeldApp(nil), r.Held...)
	return cp
}

// execute works the plan with bounded concurrency. A background context is
// deliberate: the request that started the run returns long before it ends.
func (s *Service) execute(rep *Report) {
	defer s.release()
	ctx := context.Background()
	s.holdApps(ctx, rep)
	// Databases first, so an app never gets its files back ahead of the data they point to.
	s.restoreKind(ctx, rep, KindDatabase)
	s.restoreKind(ctx, rep, KindVolume)
	s.releaseApps(ctx, rep)

	s.mu.Lock()
	fin := s.now().UTC()
	rep.FinishedAt = &fin
	rep.Summary = summarize(rep.Items)
	rep.State = finalState(rep.Summary)
	s.mu.Unlock()
	s.save(ctx, rep)
}

func (s *Service) restoreKind(ctx context.Context, rep *Report, kind string) {
	conc := s.Config.Concurrency
	if conc < 1 {
		conc = 1
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for i := range rep.Items {
		s.mu.Lock()
		due := rep.Items[i].Kind == kind && rep.Items[i].Status == StatusPlanned
		s.mu.Unlock()
		if !due {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			if s.stopBefore(ctx, rep, i) {
				return
			}
			s.restoreItem(ctx, rep, i)
		}(i)
	}
	wg.Wait()
}

func (s *Service) restoreItem(ctx context.Context, rep *Report, i int) {
	s.mu.Lock()
	started := s.now().UTC()
	rep.Items[i].Status, rep.Items[i].StartedAt = StatusRunning, &started
	it := rep.Items[i]
	s.mu.Unlock()

	// Saved before the first write, so a retry after a restart can tell partial files from live ones.
	id, err := "", s.trySave(ctx, rep)
	if err != nil {
		err = fmt.Errorf("not started: %w", err)
	} else if it.Kind == KindVolume {
		id, err = s.Restorer.RestoreVolume(ctx, Volume{App: it.App, Name: it.Volume}, it.Backup.ID)
	} else {
		id, err = s.Restorer.RestoreDatabase(ctx, Database{Name: it.Database, Engine: it.Engine}, it.Backup.ID)
	}

	s.mu.Lock()
	done := s.now().UTC()
	rep.Items[i].RestoreID, rep.Items[i].FinishedAt = id, &done
	if err != nil {
		rep.Items[i].Status, rep.Items[i].Error = StatusFailed, err.Error()
	} else {
		rep.Items[i].Status = StatusSucceeded
	}
	rep.Summary = summarize(rep.Items)
	s.mu.Unlock()
	// Saved per item so a retry after a restart knows what already came back.
	s.save(ctx, rep)
	if err != nil && s.Logger != nil {
		s.Logger.Error("rehydrate: restore failed", slog.String("item", it.ID), slog.String("error", err.Error()))
	}
}

// save persists the live report as it is now; a failure is only logged.
func (s *Service) save(ctx context.Context, rep *Report) {
	if err := s.trySave(ctx, rep); err != nil && s.Logger != nil {
		s.Logger.Warn("rehydrate: save report failed", slog.String("error", err.Error()))
	}
}

func (s *Service) trySave(ctx context.Context, rep *Report) error {
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	s.mu.Lock()
	saved := savedRun{Report: snapshot(rep), Canceled: s.canceled}
	s.mu.Unlock()
	return s.persist(ctx, saved)
}

func finalState(sum Summary) string {
	switch {
	case sum.Failed == 0 && sum.Blocked == 0:
		return StateSucceeded
	case sum.Succeeded == 0:
		return StateFailed
	default:
		return StatePartial
	}
}

// Report returns the live run when one exists, else the last saved report.
func (s *Service) Report(ctx context.Context) (Report, bool, error) {
	rep, ok, err := s.latest(ctx)
	if ok {
		rep.Outcome = BuildOutcome(rep, s.speaksForData(rep))
	}
	return rep, ok, err
}

// speaksForData is false for a report that may describe the server before a restore.
func (s *Service) speaksForData(rep Report) bool {
	if s.EmptiedAt == nil {
		return true
	}
	at, err := s.EmptiedAt()
	return err == nil && (at.IsZero() || rep.GeneratedAt.After(at))
}

func (s *Service) latest(ctx context.Context) (Report, bool, error) {
	s.mu.Lock()
	if s.current != nil {
		snap := snapshot(s.current)
		s.mu.Unlock()
		return snap, true, nil
	}
	s.mu.Unlock()
	if s.Store == nil {
		return Report{}, false, nil
	}
	row, err := s.Store.LatestRehydrateRun(ctx)
	if errors.Is(err, store.ErrRehydrateRunNotFound) {
		return Report{}, false, nil
	}
	if err != nil {
		return Report{}, false, err
	}
	rep, _, err := decodeRun(row)
	return rep, err == nil, err
}

// savedRun is a stored report plus what only a resume needs to know.
type savedRun struct {
	Report
	Canceled bool `json:"canceled,omitempty"`
}

// decodeRun reads a stored report while nothing is running, so a running state is from a dead process.
func decodeRun(row store.RehydrateRun) (Report, bool, error) {
	var saved savedRun
	if err := json.Unmarshal([]byte(row.Report), &saved); err != nil {
		return Report{}, false, fmt.Errorf("rehydrate: decode saved report: %w", err)
	}
	if saved.State == StateRunning {
		for i := range saved.Items {
			if it := &saved.Items[i]; saved.Canceled && it.Status == StatusPlanned {
				it.Status, it.Reason = StatusBlocked, ReasonCanceled
			}
		}
		markInterrupted(&saved.Report)
	}
	return saved.Report, saved.Canceled, nil
}

func (s *Service) persist(ctx context.Context, rep savedRun) error {
	if s.Store == nil {
		return nil
	}
	raw, err := json.Marshal(rep)
	if err != nil {
		return fmt.Errorf("rehydrate: encode report: %w", err)
	}
	row := store.RehydrateRun{ID: rep.ID, State: rep.State, StartedAt: rep.GeneratedAt.Format(time.RFC3339), Report: string(raw)}
	if rep.FinishedAt != nil {
		row.FinishedAt = rep.FinishedAt.Format(time.RFC3339)
	}
	if err := s.Store.SaveRehydrateRun(ctx, row); err != nil {
		return fmt.Errorf("rehydrate: save report: %w", err)
	}
	return nil
}
