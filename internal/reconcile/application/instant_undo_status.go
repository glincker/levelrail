package application

import (
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/instantundo"
	"github.com/glincker/levelrail/internal/store"
)

// InstantUndoStatus says whether a rollback would only start the parked
// previous release, and why not when it would not.
type InstantUndoStatus struct {
	Ready  bool             `json:"ready"`
	Code   instantundo.Code `json:"code,omitempty"`
	Reason string           `json:"reason,omitempty"`
	// HeldUntil is when the parked release is given up, set only when ready.
	HeldUntil *time.Time `json:"held_until,omitempty"`
}

func undoRefused(r instantundo.Refusal) InstantUndoStatus {
	// ref: 21d046067565
	return InstantUndoStatus{Code: r.Code, Reason: r.Message}
}

// InstantUndoStatus reads what earlier passes recorded and changes nothing. It
// does not resolve secrets, so a rotated one is only caught at swap time.
func (t *DrainTracker) InstantUndoStatus(desired *store.DesiredService, cfg instantundo.Config, stopFirstDefault bool, now time.Time) InstantUndoStatus {
	if !cfg.Enabled {
		return undoRefused(instantundo.Refusal{Code: instantundo.CodeDisabled, Message: "instant undo is off"})
	}
	app, data := undoApp(desired), undoData(desired)
	app.StopFirst = StopFirstCause(desired, stopFirstDefault) != ""
	app.Spread = len(slices.Compact(slices.Sorted(slices.Values(desired.ReplicaNodes)))) > 1

	p, serving, servingPrint, parked := t.undoRecord(desired.Name)
	if parked && p.release != serving {
		r := instantundo.Release{
			ID: p.release, ParkedAt: p.at, Replicas: p.replicas, Wanted: max(desired.Replicas, 1),
			Paused: true, Drained: true, Fingerprint: p.fingerprint,
		}
		// Both prints come from the controller's own view of the config.
		want := instantundo.Rollback{Target: p.release, Fingerprint: servingPrint}
		if out := ignoreMemory(instantundo.CheckSwap(cfg, app, data, &r, want, instantundo.Memory{}, now)); len(out) > 0 {
			return undoRefused(out[0])
		}
		until := cfg.ExpiresAt(r).UTC()
		return InstantUndoStatus{Ready: true, HeldUntil: &until}
	}
	r := instantundo.Release{Replicas: 1, Wanted: 1, Drained: true}
	if out := ignoreMemory(instantundo.CheckPark(cfg, app, data, &r, instantundo.Memory{})); len(out) > 0 {
		return undoRefused(out[0])
	}
	switch {
	case data.SchemaVerdict != "":
		return undoRefused(instantundo.Refusal{Code: instantundo.CodeNoRelease, Message: "no previous release is held yet"})
	case data.PreDeployHook:
		return undoRefused(instantundo.Refusal{Code: instantundo.CodeMigration, Message: "a pre-deploy command ran and no database could be checked"})
	}
	return undoRefused(instantundo.Refusal{Code: instantundo.CodeSchemaUnknown, Message: "the database schema could not be checked"})
}

// undoRecord copies what is held for service: the parked release, the serving
// one and the config print the serving one was recorded with.
func (t *DrainTracker) undoRecord(service string) (p parkedRelease, serving, servingPrint string, parked bool) {
	if t == nil {
		return parkedRelease{}, "", "", false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	p, parked = t.parked[service]
	serving = t.serving[service]
	return p, serving, t.prints[service][serving], parked
}
