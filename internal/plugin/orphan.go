package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// AuditOrphanRemove records leftovers removed for a plugin id with no installed record.
const AuditOrphanRemove = "plugin.orphan_remove"

// ErrHasRecord means the id is an installed plugin, so it has no orphans to clean.
var ErrHasRecord = errors.New("plugin: this plugin is installed, remove it instead of cleaning orphans")

// DataDir is the root the plugin run directories live under.
func (m *Manager) DataDir() string { return m.cfg.DataDir }

// SetInstallBusy lets the sweep skip ids with an install job running.
func (m *Manager) SetInstallBusy(fn func(id string) bool) {
	// ref: 34e2b6795222
	m.mu.Lock()
	m.installBusy = fn
	m.mu.Unlock()
}

// SetOrphanAge sets the minimum age before the startup sweep removes leftovers. Unset disables the sweep.
func (m *Manager) SetOrphanAge(fn func() time.Duration) {
	m.mu.Lock()
	m.orphanAge = fn
	m.mu.Unlock()
}

// SetOrphanHold sets why unknown plugins must be left alone; fn returns "" when they may be removed.
func (m *Manager) SetOrphanHold(fn func() string) {
	m.mu.Lock()
	m.orphanHold = fn
	m.mu.Unlock()
}

// orphansHeld is why no unknown plugin may be removed on its own, empty when it may.
func (m *Manager) orphansHeld() string {
	m.mu.Lock()
	fn := m.orphanHold
	m.mu.Unlock()
	if fn == nil {
		return ""
	}
	return fn()
}

func (m *Manager) busyInstall(id string) bool {
	m.mu.Lock()
	fn := m.installBusy
	m.mu.Unlock()
	return fn != nil && fn(id)
}

// startAndCheck brings a plugin container up now and requires a handshake. replace
// drops a running old instance first so the new package is the one checked.
func (m *Manager) startAndCheck(ctx context.Context, name string, replace bool) error {
	if replace {
		m.stopPlugin(ctx, name)
	}
	rec, err := m.store.GetPlugin(ctx, name)
	if err != nil {
		return err
	}
	m.ensureRunning(ctx, rec)
	cur, err := m.store.GetPlugin(ctx, name)
	switch {
	case errors.Is(err, ErrNotFound), err == nil && cur.State == StateRemoving:
		return invalid("the plugin was removed while it started")
	case m.Running(name):
		return nil
	case ctx.Err() != nil:
		return invalid("the time limit ended before the image was downloaded and the plugin had started")
	case err == nil && cur.State != StateEnabled:
		return invalid("the plugin was switched off while it started")
	case err == nil && cur.LastError != "":
		return invalid("the plugin did not start: %s", cur.LastError)
	}
	return invalid("the plugin did not start")
}

// RemoveOrphans deletes files and containers for an id that has no installed record.
func (m *Manager) RemoveOrphans(ctx context.Context, id, actor string) ([]string, error) {
	if !namePattern().MatchString(id) {
		return nil, invalid("not a valid plugin id")
	}
	// Every start takes opMu, so no container or run dir can appear between the record check and the delete.
	in := m.inst(id)
	in.opMu.Lock()
	defer in.opMu.Unlock()
	if _, err := m.store.GetPlugin(ctx, id); err == nil {
		return nil, ErrHasRecord
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if m.busyInstall(id) {
		return nil, ErrInstallInProgress
	}
	var removed []string
	cs, err := m.docker.ListByPrefix(ctx, m.containerName(""))
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		if c.Labels[m.labelKey()] != id {
			continue
		}
		if err := m.docker.Remove(ctx, c.ID, true); err != nil {
			return removed, err
		}
		removed = append(removed, "container")
	}
	dir := filepath.Join(m.cfg.DataDir, "plugins", id)
	if _, err := os.Stat(dir); err == nil {
		if err := os.RemoveAll(dir); err != nil {
			return removed, err
		}
		removed = append(removed, "files")
	}
	if len(removed) > 0 {
		_ = m.audit.Record(ctx, AuditEvent{Action: AuditOrphanRemove, Actor: actor, Plugin: id, Detail: map[string]string{"removed": joinList(removed)}})
	}
	return removed, nil
}

func joinList(in []string) string {
	out := ""
	for i, s := range in {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}

// SweepOrphans removes plugin directories older than minAge that belong to no record. It returns the ids it cleaned.
func (m *Manager) SweepOrphans(ctx context.Context, minAge time.Duration) []string {
	entries, err := os.ReadDir(filepath.Join(m.cfg.DataDir, "plugins"))
	if err != nil {
		return nil
	}
	var cleaned []string
	for _, e := range entries {
		id := e.Name()
		if !e.IsDir() || !namePattern().MatchString(id) {
			continue
		}
		info, err := e.Info()
		if err != nil || m.now().Sub(info.ModTime()) < minAge {
			continue
		}
		got, err := m.RemoveOrphans(ctx, id, "system")
		if err != nil {
			continue
		}
		if len(got) > 0 {
			m.log.Info("plugin orphan removed", "plugin", id, "removed", got)
			cleaned = append(cleaned, id)
		}
	}
	return cleaned
}

// sweepOnStart runs the orphan sweep once when the age setting is wired.
func (m *Manager) sweepOnStart(ctx context.Context) {
	m.mu.Lock()
	fn := m.orphanAge
	m.mu.Unlock()
	if why := m.orphansHeld(); why != "" {
		m.log.Warn("plugin orphan sweep skipped", "reason", why)
		return
	}
	if fn != nil {
		m.SweepOrphans(ctx, fn())
	}
}
