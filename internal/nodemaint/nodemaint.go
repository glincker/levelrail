// Package nodemaint applies scheduled node maintenance windows: it cordons the node, mutes its
// alerts and optionally drains it while a window is open, then undoes only what the window did.
package nodemaint

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Week is how far a weekly window moves each time it ends.
const Week = 7 * 24 * time.Hour

// Store is the window storage. *store.DB satisfies it.
type Store interface {
	InsertNodeMaintenance(ctx context.Context, w store.NodeMaintenance) (store.NodeMaintenance, error)
	ListNodeMaintenance(ctx context.Context, nodeID string) ([]store.NodeMaintenance, error)
	GetNodeMaintenance(ctx context.Context, id string) (store.NodeMaintenance, error)
	SaveNodeMaintenanceProgress(ctx context.Context, w store.NodeMaintenance) error
	DeleteNodeMaintenance(ctx context.Context, id string) error
}

// Nodes is the cordon surface. *store.DB satisfies it.
type Nodes interface {
	GetNode(ctx context.Context, id string) (*store.Node, error)
	SetNodeSchedulable(ctx context.Context, id string, schedulable bool) error
}

// Alerts mutes the alerts of one node for a time range. Mute is an upsert keyed by id.
type Alerts interface {
	Mute(ctx context.Context, id, nodeID string, from, until time.Time) error
	Unmute(ctx context.Context, id string) error
}

// ErrDrainDenied means the window's creator may no longer drain what is on the node.
var ErrDrainDenied = errors.New("nodemaint: drain not allowed for the window's creator")

// Drainer starts a drain of the window's node, on the authority of the window's creator. It may
// be nil, which turns the drain flag into a logged skip.
type Drainer interface {
	StartNodeDrain(ctx context.Context, w store.NodeMaintenance) error
}

// Manager reconciles windows against the clock. Tick is level-triggered and safe to repeat.
type Manager struct {
	Store   Store
	Nodes   Nodes
	Alerts  Alerts
	Drainer Drainer
	// Reopen lifts the window's cordon. Nil opens the node directly in Nodes.
	Reopen func(ctx context.Context, nodeID string) error
	Logger *slog.Logger
	Now    func() time.Time
}

func (m *Manager) now() time.Time {
	// ref: f78b1cfcf949
	if m.Now != nil {
		return m.Now().UTC()
	}
	return time.Now().UTC()
}

// ActiveUntil maps node id to the end of the window open now, for the placement filter.
func ActiveUntil(ws []store.NodeMaintenance, now time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	for _, w := range ws {
		if !now.Before(w.StartsAt) && now.Before(w.EndsAt) && w.EndsAt.After(out[w.NodeID]) {
			out[w.NodeID] = w.EndsAt
		}
	}
	return out
}

func alertWindowID(id string) string { return "mwn_" + id }

// Tick applies every window that is due and lifts every one that ended.
func (m *Manager) Tick(ctx context.Context) error {
	ws, err := m.Store.ListNodeMaintenance(ctx, "")
	if err != nil {
		return fmt.Errorf("nodemaint: list windows: %w", err)
	}
	now := m.now()
	var errs []error
	for _, w := range ws {
		var err error
		switch {
		case !now.Before(w.EndsAt):
			err = m.end(ctx, w, now)
		case !now.Before(w.StartsAt):
			err = m.hold(ctx, w)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("window %s: %w", w.ID, err))
		}
	}
	return errors.Join(errs...)
}

// hold applies an open window. The intent is saved before the cordon, so a crash in between is
// repaired by the next tick instead of leaving a cordon nobody owns.
func (m *Manager) hold(ctx context.Context, w store.NodeMaintenance) error {
	if w.State == store.NodeMaintenancePending {
		n, err := m.Nodes.GetNode(ctx, w.NodeID)
		if err != nil {
			return fmt.Errorf("look up node: %w", err)
		}
		w.State, w.Cordoned = store.NodeMaintenanceActive, n.Schedulable
		if err := m.Store.SaveNodeMaintenanceProgress(ctx, w); err != nil {
			return err
		}
	}
	if w.Cordoned {
		if err := m.Nodes.SetNodeSchedulable(ctx, w.NodeID, false); err != nil {
			return fmt.Errorf("cordon: %w", err)
		}
	}
	if err := m.Alerts.Mute(ctx, alertWindowID(w.ID), w.NodeID, w.StartsAt, w.EndsAt); err != nil {
		return fmt.Errorf("mute alerts: %w", err)
	}
	if w.Drain && !w.DrainStarted {
		if m.Drainer == nil {
			m.log().Warn("nodemaint: drain requested but not available", slog.String("window_id", w.ID))
			return nil
		}
		switch err := m.Drainer.StartNodeDrain(ctx, w); {
		case errors.Is(err, ErrDrainDenied):
			// A refusal settles this occurrence; a weekly window is checked again next run.
			m.log().Warn("nodemaint: drain skipped", slog.String("window_id", w.ID), slog.String("node_id", w.NodeID), slog.String("reason", err.Error()))
		case err != nil:
			return fmt.Errorf("drain: %w", err)
		}
		w.DrainStarted = true
		return m.Store.SaveNodeMaintenanceProgress(ctx, w)
	}
	return nil
}

func (m *Manager) reopen(ctx context.Context, nodeID string) error {
	if m.Reopen != nil {
		return m.Reopen(ctx, nodeID)
	}
	return m.Nodes.SetNodeSchedulable(ctx, nodeID, true)
}

// end lifts what the window did and removes it, or moves a weekly one to its next run.
func (m *Manager) end(ctx context.Context, w store.NodeMaintenance, now time.Time) error {
	if w.Cordoned {
		err := m.reopen(ctx, w.NodeID)
		if err != nil && !errors.Is(err, store.ErrNodeNotFound) {
			return fmt.Errorf("uncordon: %w", err)
		}
	}
	if err := m.Alerts.Unmute(ctx, alertWindowID(w.ID)); err != nil {
		return fmt.Errorf("unmute alerts: %w", err)
	}
	if !w.Weekly {
		if err := m.Store.DeleteNodeMaintenance(ctx, w.ID); err != nil && !errors.Is(err, store.ErrNodeMaintenanceNotFound) {
			return err
		}
		return nil
	}
	for !now.Before(w.EndsAt) {
		w.StartsAt, w.EndsAt = w.StartsAt.Add(Week), w.EndsAt.Add(Week)
	}
	w.State, w.Cordoned, w.DrainStarted = store.NodeMaintenancePending, false, false
	return m.Store.SaveNodeMaintenanceProgress(ctx, w)
}

// Cancel removes a window, lifting its cordon and alert muting first when it is open.
func (m *Manager) Cancel(ctx context.Context, id string) error {
	w, err := m.Store.GetNodeMaintenance(ctx, id)
	if err != nil {
		return err
	}
	if w.State == store.NodeMaintenanceActive {
		w.Weekly = false
		return m.end(ctx, w, w.EndsAt)
	}
	return m.Store.DeleteNodeMaintenance(ctx, id)
}

func (m *Manager) log() *slog.Logger {
	if m.Logger != nil {
		return m.Logger
	}
	return slog.Default()
}
