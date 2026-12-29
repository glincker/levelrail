package rehydrate

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// AppGate stops the apps whose data a run is putting back and starts them after.
type AppGate interface {
	// Dependencies lists, per app, the databases it reads.
	Dependencies(ctx context.Context) (map[string][]string, error)
	// Stopped reports an app somebody already stopped; a run leaves those alone.
	Stopped(ctx context.Context, app string) (bool, error)
	Hold(ctx context.Context, app string) error
	Release(ctx context.Context, app string) error
}

// DataChecker is an optional Restorer capability: whether a volume already holds files.
type DataChecker interface {
	HasData(ctx context.Context, v Volume) (bool, error)
}

// SpaceChecker is an optional Restorer capability: an error stops new items for lack of disk.
type SpaceChecker interface {
	CheckSpace() error
}

// HeldApp is an app a run stopped. It stays stopped until its data is in.
type HeldApp struct {
	App      string   `json:"app"`
	Needs    []string `json:"needs"`
	Released bool     `json:"released"`
	Reason   string   `json:"reason,omitempty"`
}

// applySafety drops the skipped items and blocks volumes that hold files nobody named.
func (s *Service) applySafety(ctx context.Context, rep *Report, opts PlanOptions, prev Report) {
	// ref: 38f25ce475da
	started := map[string]*time.Time{}
	for _, it := range prev.Items {
		// A restore that started leaves its own partial files behind; those must not block the retry.
		// One that never started did not write the files it finds.
		if retryable(it.Status) {
			started[it.ID] = it.StartedAt
		}
	}
	checker, _ := s.Restorer.(DataChecker)
	all := slices.Contains(opts.Overwrite, OverwriteAll)
	for i := range rep.Items {
		it := &rep.Items[i]
		// Leaving out what already came back does not undo it.
		if slices.Contains(opts.Skip, it.ID) && it.Reason != ReasonAlreadyRestored {
			it.Status, it.Reason, it.EstimateSeconds = StatusSkipped, ReasonSkippedByUser, 0
			continue
		}
		if it.Status != StatusSkipped {
			// Kept until a restore succeeds, so a second interruption still knows the files are partial.
			it.StartedAt = started[it.ID]
		}
		if checker == nil || it.Kind != KindVolume || it.Status != StatusPlanned || it.StartedAt != nil || all || slices.Contains(opts.Overwrite, it.ID) {
			continue
		}
		// A volume that cannot be checked counts as holding data.
		has, err := checker.HasData(ctx, Volume{App: it.App, Name: it.Volume})
		if err != nil {
			it.Error, has = err.Error(), true
		}
		if has {
			it.Status, it.Reason, it.EstimateSeconds = StatusBlocked, ReasonHasData, 0
		}
	}
	rep.Summary = summarize(rep.Items)
}

// keepUnchosen puts back the previous result of every failure outside only, and reports whether anything was chosen.
func keepUnchosen(rep *Report, prev Report, only []string) bool {
	before := make(map[string]Item, len(prev.Items))
	for _, it := range prev.Items {
		before[it.ID] = it
	}
	chosen := false
	for i := range rep.Items {
		id := rep.Items[i].ID
		old, ok := before[id]
		if !ok || !retryable(old.Status) {
			continue
		}
		if slices.Contains(only, id) {
			chosen = true
			continue
		}
		rep.Items[i] = old
	}
	return chosen
}

// stillHeld carries the apps an earlier run left stopped into the next one.
func stillHeld(prev Report) []HeldApp {
	var out []HeldApp
	for _, h := range prev.Held {
		if !h.Released {
			out = append(out, h)
		}
	}
	return out
}

// Cancel stops the run from starting further items; the ones in flight finish. It is saved before
// it returns, so a restart does not start them either.
func (s *Service) Cancel(ctx context.Context) (bool, error) {
	s.mu.Lock()
	running, rep := s.running, s.current
	if running {
		s.canceled = true
	}
	s.mu.Unlock()
	// A run still being planned saves the cancel with its own first report.
	if !running || rep == nil {
		return running, nil
	}
	return true, s.trySave(context.WithoutCancel(ctx), rep)
}

// stopBefore blocks an item that must not start: the run was canceled or the disk is full.
func (s *Service) stopBefore(ctx context.Context, rep *Report, i int) bool {
	s.mu.Lock()
	canceled := s.canceled
	s.mu.Unlock()
	reason, detail := "", ""
	if canceled {
		reason = ReasonCanceled
	} else if c, ok := s.Restorer.(SpaceChecker); ok {
		if err := c.CheckSpace(); err != nil {
			reason, detail = ReasonLowDisk, err.Error()
		}
	}
	if reason == "" {
		return false
	}
	s.mu.Lock()
	rep.Items[i].Status, rep.Items[i].Reason, rep.Items[i].Error = StatusBlocked, reason, detail
	rep.Summary = summarize(rep.Items)
	s.mu.Unlock()
	s.save(ctx, rep)
	return true
}

// appNeeds lists, per app, the items holding its data: its volumes and the databases it reads.
func appNeeds(items []Item, deps map[string][]string) map[string][]Item {
	out := map[string][]Item{}
	for _, it := range items {
		if it.Kind == KindVolume {
			out[it.App] = append(out[it.App], it)
			continue
		}
		for app, dbs := range deps {
			if slices.Contains(dbs, it.Database) {
				out[app] = append(out[app], it)
			}
		}
	}
	return out
}

func (s *Service) holdApps(ctx context.Context, rep *Report) {
	if s.Apps == nil {
		return
	}
	deps, err := s.Apps.Dependencies(ctx)
	if err != nil {
		s.warn("read app dependencies", "", err)
	}
	s.mu.Lock()
	needs := appNeeds(rep.Items, deps)
	s.mu.Unlock()
	apps := make([]string, 0, len(needs))
	for app := range needs {
		apps = append(apps, app)
	}
	slices.Sort(apps)
	for _, app := range apps {
		ids := make([]string, 0, len(needs[app]))
		planned := false
		for _, it := range needs[app] {
			ids = append(ids, it.ID)
			planned = planned || it.Status == StatusPlanned
		}
		if !planned || slices.ContainsFunc(rep.Held, func(h HeldApp) bool { return h.App == app }) {
			continue
		}
		stopped, err := s.Apps.Stopped(ctx, app)
		if err != nil {
			s.warn("check app", app, err)
			continue
		}
		if stopped {
			continue
		}
		// Recorded before the stop, so a restart in between still knows to start it again.
		s.mu.Lock()
		rep.Held = append(rep.Held, HeldApp{App: app, Needs: ids})
		n := len(rep.Held) - 1
		s.mu.Unlock()
		s.save(ctx, rep)
		if err := s.Apps.Hold(ctx, app); err != nil {
			s.warn("stop app", app, err)
			s.mu.Lock()
			rep.Held[n].Reason = "could not be stopped: " + err.Error()
			s.mu.Unlock()
		}
	}
}

// waitingOn names the first item that still keeps an app stopped.
func waitingOn(items []Item, needs []string) string {
	for _, it := range items {
		if !slices.Contains(needs, it.ID) {
			continue
		}
		missing := it.Status == StatusBlocked && it.Reason != ReasonNoBackup && it.Reason != ReasonBackupEmpty && it.Reason != ReasonHasData
		if it.Status == StatusFailed || missing {
			return it.ID
		}
	}
	return ""
}

func (s *Service) releaseApps(ctx context.Context, rep *Report) {
	if s.Apps == nil {
		return
	}
	for i := range rep.Held {
		s.mu.Lock()
		h := rep.Held[i]
		wait := waitingOn(rep.Items, h.Needs)
		s.mu.Unlock()
		if h.Released {
			continue
		}
		reason, released := "", false
		if wait != "" {
			reason = "waiting for " + wait
		} else if err := s.Apps.Release(ctx, h.App); err != nil {
			s.warn("start app", h.App, err)
			reason = "could not be started: " + err.Error()
		} else {
			released = true
		}
		s.mu.Lock()
		rep.Held[i].Released, rep.Held[i].Reason = released, reason
		s.mu.Unlock()
		s.save(ctx, rep)
	}
}

// Resume finishes a run that a restart cut off. A report older than the last restore or rollback of
// the control plane is left alone, and a canceled run starts no further item.
func (s *Service) Resume(ctx context.Context) error {
	if s.Store == nil || s.Restorer == nil {
		return nil
	}
	row, err := s.Store.LatestRehydrateRun(ctx)
	if err != nil || row.State != StateRunning {
		return ignoreNoRun(err)
	}
	s.mu.Lock()
	live := s.current != nil
	s.mu.Unlock()
	if live {
		return nil
	}
	rep, canceled, err := decodeRun(row)
	if err != nil {
		return err
	}
	if s.RestoredAt != nil {
		at, err := s.RestoredAt()
		if err != nil || !rep.GeneratedAt.After(at) {
			return err
		}
	}
	if !canceled && hasRetryable(rep) {
		_, err = s.Start(ctx, PlanOptions{OnlyFailed: true, AllowStale: rep.AllowStale})
		return err
	}
	// Only the apps whose data is in are left to start.
	fin := s.now().UTC()
	rep.FinishedAt = &fin
	s.releaseApps(ctx, &rep)
	s.save(ctx, &rep)
	return nil
}

func ignoreNoRun(err error) error {
	if errors.Is(err, store.ErrRehydrateRunNotFound) {
		return nil
	}
	return err
}

func (s *Service) warn(what, app string, err error) {
	if s.Logger != nil {
		s.Logger.Warn("rehydrate: "+what+" failed", slog.String("app", app), slog.String("error", err.Error()))
	}
}
