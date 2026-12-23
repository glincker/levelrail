package nodefailure

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	auditUnreachable = "node.failure.unreachable"
	auditRecovering  = "node.failure.recovering"
	auditRecovered   = "node.failure.recovered"
	auditReschedule  = "node.failure.reschedule"
	auditFence       = "node.failure.fence"
	auditLost        = "node.failure.lost"
	auditResolve     = "node.failure.resolve"
)

func (c *Controller) process(ctx context.Context, n store.Node) error {
	mode, grace, err := c.policy(ctx, n)
	if err != nil {
		return err
	}
	st, err := c.store.GetNodeFailureState(ctx, n.ID)
	if err != nil {
		return err
	}
	if !c.unreachable(n, grace) {
		if st == nil {
			return nil
		}
		return c.healthy(ctx, n, st, mode, grace)
	}
	// Heartbeats could not arrive while the control plane was down, so nothing automatic runs until
	// the node had a full grace period to report, also for a node already marked before the restart.
	if c.now().Sub(c.started) <= grace {
		return nil
	}
	// A failing judge freezes the node: nothing is created, moved or cleared until it answers.
	v, err := c.judge(ctx, c.facts(n, mode, grace, st))
	if err != nil {
		return fmt.Errorf("judge %s: %w", n.ID, err)
	}
	if !ValidPhase(v.Phase) || v.Phase == store.NodeFailurePhaseRecovering {
		return fmt.Errorf("judge %s: unusable phase %q", n.ID, v.Phase)
	}
	if v.Phase == "" {
		return nil
	}
	if st == nil {
		since := c.now()
		if n.LastSeenAt != nil {
			since = *n.LastSeenAt
		}
		st = &store.NodeFailureState{NodeID: n.ID, Phase: v.Phase, UnreachableAt: since, Reason: v.Reason}
		c.exec.Audit(ctx, auditUnreachable, fmt.Sprintf("node %s mode=%s", n.ID, mode))
	} else if st.Phase == store.NodeFailurePhaseRecovering {
		st.Phase, st.RecoveringAt = v.Phase, nil
		c.exec.Audit(ctx, auditUnreachable, fmt.Sprintf("node %s dropped again while recovering", n.ID))
	} else {
		st.Phase = v.Phase
	}
	return c.advance(ctx, n, st, v.Act)
}

// advance merges what still runs on the node into the action list and, when act is set, moves stateless apps.
func (c *Controller) advance(ctx context.Context, n store.Node, st *store.NodeFailureState, act bool) error {
	resources, err := c.exec.Resources(ctx, n.ID)
	if err != nil {
		return fmt.Errorf("list resources on %s: %w", n.ID, err)
	}
	if err := c.merge(ctx, n.ID, st, resources); err != nil {
		return err
	}
	if act {
		c.cordon(ctx, n, st)
		for i := range st.Actions {
			a := &st.Actions[i]
			if a.Class != store.NodeFailureClassReschedule || a.Status == store.NodeFailureActionMoved || a.Status == store.NodeFailureActionFenced {
				continue
			}
			c.reschedule(ctx, n.ID, st, a, resources)
		}
	}
	return c.store.SaveNodeFailureState(ctx, *st)
}

func (c *Controller) merge(ctx context.Context, nodeID string, st *store.NodeFailureState, resources []Resource) error {
	on := map[string]bool{}
	for _, r := range resources {
		on[r.Kind+"/"+r.Name] = true
	}
	kept := st.Actions[:0]
	for _, a := range st.Actions {
		here := on[a.Kind+"/"+a.Name]
		if a.Status == store.NodeFailureActionMoving && !here {
			// Placed, but stopped before that was saved: without this the old copy is never fenced.
			a.Status, a.Reason = store.NodeFailureActionMoved, "moved to "+targetLabel(a.Target)
		}
		done := a.Status == store.NodeFailureActionMoved || a.Status == store.NodeFailureActionFenced
		// A verdict nobody acted on is judged again, since room or a new node may have appeared.
		undecided := a.Class == store.NodeFailureClassDecision && (a.Status == store.NodeFailureActionPending || a.Status == store.NodeFailureActionMoving)
		// Something moved earlier that is on this node again was put back, so it is judged again too.
		if done != here && !undecided {
			kept = append(kept, a)
		}
	}
	st.Actions = kept
	have := map[string]bool{}
	for _, a := range st.Actions {
		have[a.Kind+"/"+a.Name] = true
	}
	var fresh []Resource
	for _, r := range resources {
		if !have[r.Kind+"/"+r.Name] {
			fresh = append(fresh, r)
		}
	}
	added, err := c.classify(ctx, nodeID, fresh)
	if err != nil {
		return err
	}
	st.Actions = append(st.Actions, added...)
	return nil
}

func (c *Controller) cordon(ctx context.Context, n store.Node, st *store.NodeFailureState) {
	if !n.Schedulable || st.CordonedByUs {
		return
	}
	if err := c.store.SetNodeSchedulable(ctx, n.ID, false); err != nil {
		c.logger.Warn("nodefailure: cordon failed", slog.String("node_id", n.ID), slog.String("error", err.Error()))
		return
	}
	st.CordonedByUs = true
}

func (c *Controller) reschedule(ctx context.Context, nodeID string, st *store.NodeFailureState, a *store.NodeFailureAction, resources []Resource) {
	cur, err := c.exec.NodeOf(ctx, a.Kind, a.Name)
	if err != nil {
		a.Reason = "reading its placement failed, retrying: " + err.Error()
		return
	}
	if cur != nodeID {
		a.Status = store.NodeFailureActionMoved
		return
	}
	res := Resource{Kind: a.Kind, Name: a.Name}
	for _, r := range resources {
		if r.Kind == a.Kind && r.Name == a.Name {
			res = r
		}
	}
	target := a.Target
	if a.Status != store.NodeFailureActionMoving || target == "" {
		target, err = c.exec.PickTarget(ctx, res, nodeID, true)
		if err != nil {
			reason := "no healthy node can take it: " + err.Error()
			// Retried every tick, so only a changed reason is a new timeline step.
			if a.Reason != reason {
				c.exec.Audit(ctx, auditReschedule, fmt.Sprintf("%s %s from %s to - failed: no healthy node can take it", a.Kind, a.Name, nodeID))
			}
			a.Status, a.Reason = store.NodeFailureActionFailed, reason
			return
		}
	}
	a.Status, a.Target = store.NodeFailureActionMoving, target
	if err := c.store.SaveNodeFailureState(ctx, *st); err != nil {
		a.Status, a.Reason = store.NodeFailureActionFailed, err.Error()
		return
	}
	if err := c.place(ctx, nodeID, a, target); err != nil {
		c.exec.Audit(ctx, auditReschedule, fmt.Sprintf("%s %s from %s to %s failed: %s", a.Kind, a.Name, nodeID, target, err.Error()))
		return
	}
	label := targetLabel(target)
	a.Status, a.Reason = store.NodeFailureActionMoved, "moved to "+label
	c.exec.Audit(ctx, auditReschedule, fmt.Sprintf("%s %s from %s to %s", a.Kind, a.Name, nodeID, label))
}

// place moves a to target. After an error it reads where a is: Failed means it surely stayed on
// nodeID, and Moving is kept when that is unknown, so the old copy is still fenced later.
func (c *Controller) place(ctx context.Context, nodeID string, a *store.NodeFailureAction, target string) error {
	err := ErrStillStopping
	if on, busy := c.fencing[resourceKey{a.Kind, a.Name}]; !busy || on != target {
		err = c.exec.Place(ctx, a.Kind, a.Name, target)
	}
	if err == nil {
		return nil
	}
	cur, nerr := c.exec.NodeOf(ctx, a.Kind, a.Name)
	switch {
	case nerr == nil && cur == nodeID:
		a.Status = store.NodeFailureActionFailed
	case nerr == nil && cur == target:
		return nil
	}
	a.Reason = "placing failed: " + err.Error()
	return err
}

// targetLabel names a target node; the control plane host has no id.
func targetLabel(target string) string {
	if target == "" {
		return "the control plane server"
	}
	return target
}

// healthy fences stale copies right away, then clears the state after the recovery hold.
func (c *Controller) healthy(ctx context.Context, n store.Node, st *store.NodeFailureState, mode string, grace time.Duration) error {
	if stale := c.staleCopies(ctx, n.ID, st); len(stale) > 0 {
		if err := c.store.SaveNodeFailureState(ctx, *st); err != nil {
			return err
		}
		results := c.fenceUnlocked(ctx, n.ID, stale)
		// The lock was released, so the node and its state are read again before the results go in.
		cur, err := c.store.GetNode(ctx, n.ID)
		if errors.Is(err, store.ErrNodeNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		if st, err = c.store.GetNodeFailureState(ctx, n.ID); err != nil || st == nil {
			return err
		}
		n = *cur
		c.recordFences(ctx, n.ID, st, results)
		if c.unreachable(n, grace) {
			return c.store.SaveNodeFailureState(ctx, *st)
		}
	}
	allFenced := true
	for _, a := range st.Actions {
		if a.Status == store.NodeFailureActionMoved || a.Status == store.NodeFailureActionMoving {
			allFenced = false
		}
	}
	f := c.facts(n, mode, grace, st)
	f.AllFenced = allFenced
	v, err := c.judge(ctx, f)
	if err == nil && v.Phase != store.NodeFailurePhaseRecovering {
		err = fmt.Errorf("unusable phase %q", v.Phase)
	}
	if err != nil {
		// Fencing already ran, so keep its result; the phase and the clear wait for a usable verdict.
		if serr := c.store.SaveNodeFailureState(ctx, *st); serr != nil {
			return serr
		}
		return fmt.Errorf("judge %s: %w", n.ID, err)
	}
	now := c.now()
	if st.Phase != store.NodeFailurePhaseRecovering {
		st.Phase, st.RecoveringAt = store.NodeFailurePhaseRecovering, &now
		c.exec.Audit(ctx, auditRecovering, "node "+n.ID)
	}
	if v.Clear {
		return c.clear(ctx, n, st)
	}
	return c.store.SaveNodeFailureState(ctx, *st)
}

// staleCopies settles every move that needs no stop and returns the copies still to stop on nodeID.
func (c *Controller) staleCopies(ctx context.Context, nodeID string, st *store.NodeFailureState) []resourceKey {
	var stale []resourceKey
	for i := range st.Actions {
		a := &st.Actions[i]
		if a.Status != store.NodeFailureActionMoved && a.Status != store.NodeFailureActionMoving {
			continue
		}
		cur, err := c.exec.NodeOf(ctx, a.Kind, a.Name)
		// A deleted resource runs nowhere on purpose, so whatever is left here is stale.
		gone := errors.Is(err, store.ErrServiceNotFound) || errors.Is(err, store.ErrDatabaseNotFound)
		moving := a.Status == store.NodeFailureActionMoving
		switch {
		case moving && err != nil && !gone:
			a.Reason = "reading its placement failed, retrying: " + err.Error()
			continue
		case err == nil && cur == nodeID && moving:
			// The move never happened, so this is the live copy.
			a.Status, a.Reason = store.NodeFailureActionPending, "not moved, the node returned first"
			continue
		case err == nil && cur == nodeID:
			a.Status, a.Reason = store.NodeFailureActionFenced, "placed back on this node by an operator"
			continue
		}
		a.Status = store.NodeFailureActionMoved
		stale = append(stale, resourceKey{a.Kind, a.Name})
	}
	return stale
}

// fenceUnlocked stops copies with the lock released, since one stop can take many minutes. Until it
// returns, place refuses to put these resources back on nodeID, so a live copy is never stopped.
func (c *Controller) fenceUnlocked(ctx context.Context, nodeID string, keys []resourceKey) map[resourceKey]error {
	for _, k := range keys {
		c.fencing[k] = nodeID
	}
	<-c.sem
	defer func() {
		c.sem <- struct{}{}
		for _, k := range keys {
			delete(c.fencing, k)
		}
	}()
	out := make(map[resourceKey]error, len(keys))
	for _, k := range keys {
		out[k] = c.exec.Fence(ctx, k.kind, k.name, nodeID)
	}
	return out
}

func (c *Controller) recordFences(ctx context.Context, nodeID string, st *store.NodeFailureState, results map[resourceKey]error) {
	for i := range st.Actions {
		a := &st.Actions[i]
		err, ok := results[resourceKey{a.Kind, a.Name}]
		if !ok || a.Status != store.NodeFailureActionMoved {
			continue
		}
		if err != nil {
			a.Reason = "fencing failed, retrying: " + err.Error()
			continue
		}
		a.Status, a.Reason = store.NodeFailureActionFenced, "stale copy stopped on the returned node"
		c.exec.Audit(ctx, auditFence, fmt.Sprintf("%s %s stopped on %s", a.Kind, a.Name, nodeID))
	}
}

func (c *Controller) clear(ctx context.Context, n store.Node, st *store.NodeFailureState) error {
	if st.CordonedByUs {
		if err := c.store.SetNodeSchedulable(ctx, n.ID, true); err != nil {
			return fmt.Errorf("uncordon %s: %w", n.ID, err)
		}
	}
	if err := c.store.DeleteNodeFailureState(ctx, n.ID); err != nil {
		return err
	}
	c.exec.Audit(ctx, auditRecovered, "node "+n.ID)
	return nil
}
