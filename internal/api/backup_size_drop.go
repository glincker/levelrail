package api

import (
	"context"
	"slices"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// attachBackupSizeDrops marks backups far smaller than usual, a common sign of lost data or a partial dump.
func (rt *Router) attachBackupSizeDrops(ctx context.Context, out []backupHistoryResource) {
	// ref: 62e408d3012c
	if rt.runtimeSettings == nil {
		return
	}
	markBackupSizeDrops(out, sizeDropRule{
		percent:    rt.runtimeSettings.Int(ctx, runtimesettings.KeyBackupSizeDropPercent),
		window:     rt.runtimeSettings.Int(ctx, runtimesettings.KeyBackupSizeDropWindow),
		minHistory: rt.runtimeSettings.Int(ctx, runtimesettings.KeyBackupSizeDropMinHistory),
	})
}

type sizeDropRule struct {
	percent, window, minHistory int
}

// markBackupSizeDrops expects newest first; only same target and codec are compared, and 0 percent turns it off.
func markBackupSizeDrops(out []backupHistoryResource, rule sizeDropRule) {
	if rule.percent <= 0 {
		return
	}
	// Env seeds skip the range check, and a minimum above the window would silence every warning.
	window := max(rule.window, 1)
	minHistory := min(max(rule.minHistory, 1), window)
	for i := range out {
		cur := &out[i]
		if cur.Status != store.BackupStatusSucceeded {
			continue
		}
		var prior []int64
		for _, old := range out[i+1:] {
			if old.Status == store.BackupStatusSucceeded && old.TargetID == cur.TargetID && old.Codec == cur.Codec {
				prior = append(prior, old.SizeBytes)
				if len(prior) == window {
					break
				}
			}
		}
		if len(prior) < minHistory {
			continue
		}
		slices.Sort(prior)
		usual := prior[len(prior)/2]
		if usual <= 0 {
			continue
		}
		if drop := int((usual - cur.SizeBytes) * 100 / usual); drop >= rule.percent {
			cur.ShrunkPercent = drop
		}
	}
}
