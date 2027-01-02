package ups

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/startorder"
	"github.com/glincker/levelrail/internal/store"
)

// StopStore is what the ordered stop reads and records.
type StopStore interface {
	StartGraph(ctx context.Context) (startorder.Graph, []store.DesiredService, error)
	ListDesiredDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
	ListUPSStopped(ctx context.Context) ([]store.UPSStopped, error)
	PutUPSStopped(ctx context.Context, s store.UPSStopped) error
	DeleteUPSStopped(ctx context.Context, ref startorder.Ref) error
}

// Workloads suspends, resumes and observes apps and databases.
type Workloads interface {
	SetSuspended(ctx context.Context, ref startorder.Ref, suspended bool) error
	// Running reports a live container; Ready reports a healthy one.
	Running(ctx context.Context, ref startorder.Ref) (bool, error)
	Ready(ctx context.Context, ref startorder.Ref) (bool, error)
}

// Stopper stops stage by stage and starts again in reverse. Rows in the store
// make it safe across a control plane restart.
type Stopper struct {
	Store     StopStore
	Workloads Workloads
	Now       func() time.Time

	mu        sync.Mutex
	started   []startorder.Ref
	startedAt time.Time
}

func (s *Stopper) now() time.Time {
	// ref: ba8c505b3f46
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Stopped lists what is still held stopped.
func (s *Stopper) Stopped(ctx context.Context) ([]string, error) {
	rows, err := s.Store.ListUPSStopped(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		if r.State != store.UPSTakenOver {
			out = append(out, r.Ref.String())
		}
	}
	return out, nil
}

// inScope is every app and database on nodes, with whether it is stopped now.
func (s *Stopper) inScope(ctx context.Context, nodes []string) (startorder.Graph, map[startorder.Ref]bool, error) {
	graph, services, err := s.Store.StartGraph(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("ups: start graph: %w", err)
	}
	databases, err := s.Store.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("ups: list databases: %w", err)
	}
	suspended := map[startorder.Ref]bool{}
	for _, svc := range services {
		if slices.Contains(nodes, svc.NodeID) {
			suspended[startorder.App(svc.Name)] = svc.Suspended
		}
	}
	for _, d := range databases {
		if slices.Contains(nodes, d.NodeID) {
			suspended[startorder.Database(d.Name)] = d.Suspended
		}
	}
	return graph, suspended, nil
}

// StopStep stops the next stage once the previous one has settled. done is
// true when nothing is left to stop. What a user already stopped is skipped.
func (s *Stopper) StopStep(ctx context.Context, nodes []string, wait time.Duration) (bool, error) {
	graph, suspended, err := s.inScope(ctx, nodes)
	if err != nil {
		return false, err
	}
	rows, err := s.Store.ListUPSStopped(ctx)
	if err != nil {
		return false, err
	}
	recorded := map[startorder.Ref]store.UPSStopped{}
	for _, r := range rows {
		recorded[r.Ref] = r
	}
	all := make([]startorder.Ref, 0, len(suspended))
	for ref := range suspended {
		all = append(all, ref)
	}
	slices.SortFunc(all, func(a, b startorder.Ref) int { return cmpRef(a, b) })
	for stage, refs := range core.Stops().StopStages(all, graph) {
		var next []startorder.Ref
		for _, ref := range refs {
			row, seen := recorded[ref]
			switch {
			case seen && row.State == store.UPSStopping:
				// Interrupted between recording and suspending, or a failed write.
				next = append(next, ref)
			case !seen && !suspended[ref]:
				next = append(next, ref)
			}
		}
		if len(next) == 0 {
			continue
		}
		if !s.settled(ctx, rows, stage, wait) {
			return false, nil
		}
		return false, s.stop(ctx, stage, next)
	}
	return true, nil
}

// settled is true when every earlier stage has no container left or had its wait.
func (s *Stopper) settled(ctx context.Context, rows []store.UPSStopped, stage int, wait time.Duration) bool {
	for _, r := range rows {
		if r.Stage >= stage || r.State == store.UPSTakenOver || s.now().Sub(r.StoppedAt) >= wait {
			continue
		}
		running, err := s.Workloads.Running(ctx, r.Ref)
		if err != nil || running {
			return false
		}
	}
	return true
}

func (s *Stopper) stop(ctx context.Context, stage int, refs []startorder.Ref) error {
	var errs []error
	for _, ref := range refs {
		row := store.UPSStopped{Ref: ref, Stage: stage, State: store.UPSStopping, StoppedAt: s.now()}
		if err := s.Store.PutUPSStopped(ctx, row); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := s.Workloads.SetSuspended(ctx, ref, true); err != nil {
			errs = append(errs, fmt.Errorf("stop %s: %w", ref, err))
			continue
		}
		slog.Info("ups: stopped on low battery", slog.String("resource", ref.String()), slog.Int("stage", stage))
		row.State = store.UPSStoppedByUs
		if err := s.Store.PutUPSStopped(ctx, row); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// RestoreStep starts the deepest remaining stage once the one before it is
// ready or had its wait. done is true when nothing is held any more.
func (s *Stopper) RestoreStep(ctx context.Context, wait time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.Store.ListUPSStopped(ctx)
	if err != nil {
		return false, err
	}
	var held []store.UPSStopped
	for _, r := range rows {
		if r.State != store.UPSTakenOver {
			held = append(held, r)
		} else if err := s.Store.DeleteUPSStopped(ctx, r.Ref); err != nil {
			return false, err
		}
	}
	if len(held) == 0 {
		s.started = nil
		return true, nil
	}
	if s.now().Sub(s.startedAt) < wait {
		for _, ref := range s.started {
			if ready, err := s.Workloads.Ready(ctx, ref); err != nil || !ready {
				return false, nil //nolint:nilerr // not ready yet, the wait bounds it
			}
		}
	}
	var errs []error
	s.started, s.startedAt = nil, s.now()
	for _, r := range held {
		if r.Stage != held[0].Stage {
			break
		}
		if err := s.Workloads.SetSuspended(ctx, r.Ref, false); errors.Is(err, store.ErrDatabaseUpgradeActive) || errors.Is(err, store.ErrDatabaseRestoreHeld) || errors.Is(err, store.ErrStartHeldByVolumeWork) {
			// Holding the row would block every later stage. If the upgrade or the volume work does not
			// start it when it settles, it stays stopped until someone starts it by hand.
			slog.Warn("ups: not started, other work holds it; start it by hand if it is still stopped afterwards", slog.String("resource", r.Ref.String()), slog.String("reason", err.Error()))
			if err := s.Store.DeleteUPSStopped(ctx, r.Ref); err != nil {
				errs = append(errs, err)
			}
			continue
		} else if err != nil {
			errs = append(errs, fmt.Errorf("start %s: %w", r.Ref, err))
			continue
		}
		slog.Info("ups: started again", slog.String("resource", r.Ref.String()))
		s.started = append(s.started, r.Ref)
		if err := s.Store.DeleteUPSStopped(ctx, r.Ref); err != nil {
			errs = append(errs, err)
		}
	}
	return false, errors.Join(errs...)
}

// RestoreNow starts everything still held, in order, without waiting for power.
func (s *Stopper) RestoreNow(ctx context.Context) error {
	for {
		done, err := s.RestoreStep(ctx, 0)
		if done || err != nil {
			return err
		}
	}
}

func cmpRef(a, b startorder.Ref) int {
	switch x, y := a.String(), b.String(); {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}
