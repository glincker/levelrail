package plugin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// undoError means a failed run could not be taken back in full. Stored says what is there now.
type undoError struct {
	stored string
	cause  error
}

func (e *undoError) Error() string { return e.stored + ". The failure was: " + e.cause.Error() }
func (e *undoError) Unwrap() error { return e.cause }

func samePackage(a, b Record) bool { return a.Digest == b.Digest && a.Version == b.Version }

// packageBefore is prev with the state, settings and approval a person changed since the update stored its version.
func packageBefore(prev, stored, cur Record) (Record, error) {
	// ref: ee292642f81b
	back := prev
	back.State, back.ConfigJSON, back.LastError = cur.State, cur.ConfigJSON, ""
	if cur.ApprovedAt != stored.ApprovedAt {
		// An approval given meanwhile may narrow what runs, never widen it.
		back.ApprovedAbilities = intersect(prev.ApprovedAbilities, cur.ApprovedAbilities)
		back.ApprovedAt, back.ApprovedBy = cur.ApprovedAt, cur.ApprovedBy
	}
	if cur.ConfigJSON == prev.ConfigJSON {
		return back, nil
	}
	man, err := ParseManifest([]byte(prev.Manifest))
	if err != nil {
		return Record{}, err
	}
	hosts, err := EffectiveOutboundHosts(man, cur.ConfigJSON)
	if err != nil {
		return Record{}, err
	}
	for _, h := range hosts {
		if !slices.Contains(prev.OutboundHosts, h) && !slices.Contains(cur.OutboundHosts, h) {
			return Record{}, invalid("the settings open a host that was not confirmed")
		}
	}
	back.OutboundHosts = hosts
	return back, nil
}

// restoreRecord takes a failed update back to prev. next is the package the update was to store and
// stored the row it wrote, empty when unknown. It reports whether the row was changed back; an error
// says what is stored now.
func (m *Manager) restoreRecord(ctx context.Context, prev, next, stored Record) (bool, error) {
	var kept error // why the row stays as it is, in words for a person
	unchanged := false
	_, err := m.changePlugin(ctx, prev.Name, func(rec *Record) error {
		cur := *rec
		switch {
		case cur.State == StateRemoving:
			return ErrNotFound
		case samePackage(cur, prev):
			unchanged = true
			return ErrPluginChanged
		case !samePackage(cur, next):
			kept = fmt.Errorf("version %s was stored by another change during the update and was left alone", cur.Version)
			return kept
		}
		seen := stored
		if !samePackage(stored, next) {
			seen = cur
		}
		back, err := packageBefore(prev, seen, cur)
		if err != nil {
			kept = fmt.Errorf("version %s is still stored, because the settings saved during the update do not fit version %s. Your settings were kept, change them or switch the plugin off", next.Version, prev.Version)
			return err
		}
		back.UpdatedAt = stamp(m.now())
		*rec = back
		return nil
	})
	switch {
	case err == nil:
		m.restartRestored(ctx, prev)
		return true, nil
	case unchanged:
		return false, nil
	case errors.Is(err, ErrNotFound):
		m.dropRemoved(ctx, prev.Name)
		return false, fmt.Errorf("%s was removed during the update and stays removed", prev.Name)
	}
	m.log.Warn("plugin update rollback failed", "plugin", prev.Name, "error", sanitizeJobError(err))
	if kept == nil {
		kept = fmt.Errorf("version %s was not put back and version %s may still be stored, check the plugin before you try again", prev.Version, next.Version)
	}
	return false, kept
}

// dropRemoved clears what a start left after the plugin's row was removed under it.
func (m *Manager) dropRemoved(ctx context.Context, name string) {
	m.stopPlugin(ctx, name)
	m.dropInstance(name)
}

// restartRestored replaces the container of the failed version. ensureRunning reads the state again,
// so a plugin that is disabled now is not started.
func (m *Manager) restartRestored(ctx context.Context, rec Record) {
	m.stopPlugin(ctx, rec.Name)
	// The failed start set a backoff; the restored version must start now.
	in := m.inst(rec.Name)
	in.mu.Lock()
	in.nextAttempt, in.failures = time.Time{}, 0
	in.mu.Unlock()
	m.ensureRunning(ctx, rec)
}

// restoredNote is what a person must know after a restore that needs more than reading the failure.
func (m *Manager) restoredNote(ctx context.Context, prev Record) string {
	if prev.State != StateEnabled {
		return ""
	}
	cur, err := m.store.GetPlugin(ctx, prev.Name)
	switch {
	case err != nil:
		return ""
	case cur.State != StateEnabled:
		return "version " + prev.Version + " is back in place and switched off, enable it to use it"
	case !m.Running(prev.Name):
		return "version " + prev.Version + " is back in place but does not run yet, the control plane keeps trying"
	}
	return ""
}

// removeInstalled takes back a fresh install of next. made is the row the install wrote, empty when
// unknown, and then nothing is removed. It reports whether something was removed; an error says what is stored now.
func (m *Manager) removeInstalled(ctx context.Context, next, made Record, actor string) (bool, error) {
	cur, err := m.store.GetPlugin(ctx, next.Name)
	if errors.Is(err, ErrNotFound) {
		if made.InstalledAt != "" {
			m.dropRemoved(ctx, next.Name)
		}
		return false, nil
	}
	if err != nil {
		m.log.Warn("plugin install rollback: read failed", "plugin", next.Name, "error", sanitizeJobError(err))
		return false, fmt.Errorf("%s may still be installed, check the plugin list and remove it there", next.Name)
	}
	if made.InstalledAt == "" || made.InstalledAt != cur.InstalledAt || !samePackage(cur, next) {
		return false, fmt.Errorf("%s %s is installed, perhaps by another change, and was left alone", cur.Name, cur.Version)
	}
	rerr := m.Remove(ctx, next.Name, actor)
	if rerr == nil {
		return true, nil
	}
	m.log.Warn("plugin install rollback: remove failed", "plugin", next.Name, "error", sanitizeJobError(rerr))
	cur, err = m.store.GetPlugin(ctx, next.Name)
	switch {
	case errors.Is(err, ErrNotFound):
		return true, nil
	case err == nil && cur.State == StateRemoving:
		return false, fmt.Errorf("%s is marked for removal and the control plane finishes that on its own", next.Name)
	}
	return false, fmt.Errorf("%s %s is still installed, remove it before you try again", next.Name, next.Version)
}

// untrustAdded removes a publisher key a failed run had added, unless a plugin other than skip relies on it.
func (m *Manager) untrustAdded(ctx context.Context, keyID, skip, actor string) error {
	unread := errors.New("the publisher key added for it may still be trusted, remove it from the trusted keys if you do not want it")
	recs, err := m.store.ListPlugins(ctx)
	if err != nil {
		m.log.Warn("plugin install rollback: list failed", "key_id", keyID, "error", sanitizeJobError(err))
		return unread
	}
	for _, r := range recs {
		if r.KeyID == keyID && r.Name != skip && r.State != StateRemoving {
			return fmt.Errorf("the publisher key stays trusted because %s uses it", r.Name)
		}
	}
	err = m.TrustRemove(ctx, keyID, actor)
	if err == nil || errors.Is(err, ErrNotFound) {
		return nil
	}
	m.log.Warn("plugin install rollback: trust key removal failed", "key_id", keyID, "error", sanitizeJobError(err))
	keys, kerr := m.store.ListKeys(ctx)
	if kerr == nil && !slices.ContainsFunc(keys, func(k TrustedKey) bool { return k.KeyID == keyID }) {
		return nil // the key is gone, only its audit entry failed
	}
	return unread
}
