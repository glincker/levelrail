package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
)

// BackupTargetHealth remembers which backup targets failed their last connection test.
type BackupTargetHealth interface {
	Failing() map[string]time.Time
	Record(targetID string, testErr error) bool
}

// SetBackupTargetHealth wires the periodic backup target probe.
func (rt *Router) SetBackupTargetHealth(h BackupTargetHealth) { rt.backupTargetHealth = h }

// recordBackupTargetTest lets a manual test clear or raise the attention item right away.
func (rt *Router) recordBackupTargetTest(ctx context.Context, id string, testErr error) {
	// ref: 5ace61045f8f
	// A caller who went away says nothing about the target.
	if testErr != nil && ctx.Err() != nil {
		return
	}
	if rt.backupTargetHealth != nil {
		rt.backupTargetHealth.Record(id, testErr)
	}
}

// backupTargetAttentionItems lists targets failing their connection test. It never carries the test error.
func (rt *Router) backupTargetAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.backupTargetHealth == nil || rt.backupTargets == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	failing := rt.backupTargetHealth.Failing()
	if len(failing) == 0 {
		return nil
	}
	hidden, err := rt.backupTargetsHidden(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: backup target visibility failed", slog.String("error", err.Error()))
		return nil
	}
	if hidden {
		return nil
	}
	targets, err := rt.backupTargets.ListBackupTargets(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list backup targets failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, t := range targets {
		if _, ok := failing[t.ID]; !ok {
			continue
		}
		it := feedItem(attention.Warning, attention.KindBackupTargetFailing, t.ID,
			"The last connection test failed, so backups sent here are likely to fail.",
			map[string]string{"name": t.Name})
		it.Title = "Backup target " + t.Name + " is failing"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
