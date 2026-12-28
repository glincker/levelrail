package backup

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// GFSStore is the store surface grandfather-father-son pruning needs.
type GFSStore interface {
	ListSucceededVolumeBackups(ctx context.Context, serviceName, volumeName string) ([]store.BackupHistory, error)
	KeptBackups(ctx context.Context, ids []string) (map[string]string, error)
	DeleteBackupHistory(ctx context.Context, id string) error
}

// pinReader is optional on the GFS store so a fake need not implement it.
type pinReader interface {
	PinnedBackups(ctx context.Context, ids []string) (map[string]bool, error)
}

// pruneGFS removes the succeeded backups of one volume that its daily,
// weekly and monthly policy no longer wants, and returns what it removed. The row
// goes first, so a backup pinned or restored meanwhile keeps its object.
func (s *Scheduler) pruneGFS(ctx context.Context, v store.ServiceVolumeBackupConfig) PruneNotice {
	if s.GFS == nil || s.Policies == nil {
		return PruneNotice{}
	}
	label := volumeScheduleKey(v.ServiceName, v.VolumeName)
	policy, err := s.Policies.GetVolumeBackupPolicy(ctx, v.ServiceName, v.VolumeName)
	if errors.Is(err, store.ErrVolumeBackupPolicyNotFound) || (err == nil && !policy.HasRetention()) {
		return PruneNotice{}
	}
	if err != nil {
		s.log().Error("backup: scheduled volume retention: load policy failed", slog.String("service_volume", label), slog.String("error", err.Error()))
		return PruneNotice{}
	}
	rows, err := s.GFS.ListSucceededVolumeBackups(ctx, v.ServiceName, v.VolumeName)
	if err != nil {
		s.log().Error("backup: scheduled volume retention: list backups failed", slog.String("service_volume", label), slog.String("error", err.Error()))
		return PruneNotice{}
	}
	ids := make([]string, len(rows))
	for i, h := range rows {
		ids[i] = h.ID
	}
	kept, err := s.GFS.KeptBackups(ctx, ids)
	if err != nil {
		s.log().Error("backup: scheduled volume retention: read backups still needed failed", slog.String("service_volume", label), slog.String("error", err.Error()))
		return PruneNotice{}
	}
	pinned := map[string]bool{}
	if pr, ok := s.GFS.(pinReader); ok {
		if pinned, err = pr.PinnedBackups(ctx, ids); err != nil {
			// Never prune when pins are unreadable: a pinned backup must not be lost to a read error.
			s.log().Error("backup: scheduled volume retention: read pins failed", slog.String("service_volume", label), slog.String("error", err.Error()))
			return PruneNotice{}
		}
	}
	items := make([]RetentionItem, 0, len(rows))
	byID := make(map[string]store.BackupHistory, len(rows))
	for _, h := range rows {
		if pinned[h.ID] {
			continue
		}
		at, perr := time.Parse(time.RFC3339, h.StartedAt)
		if perr != nil {
			s.log().Warn("backup: scheduled volume retention: skipping backup with unreadable start time",
				slog.String("service_volume", label), slog.String("id", h.ID), slog.String("error", perr.Error()))
			continue
		}
		items = append(items, RetentionItem{ID: h.ID, At: at, Empty: h.Empty})
		byID[h.ID] = h
	}
	expired := ExpiredByPolicy(items, RetentionPolicy{Daily: policy.RetainDaily, Weekly: policy.RetainWeekly, Monthly: policy.RetainMonthly})
	removed, needed := 0, 0
	for _, id := range expired {
		if kept[id] != "" {
			needed++
			continue
		}
		if err := s.GFS.DeleteBackupHistory(ctx, id); err != nil {
			s.log().Error("backup: scheduled volume retention: delete failed",
				slog.String("service_volume", label), slog.String("id", id), slog.String("error", err.Error()))
			continue
		}
		removed++
		s.deletePrunedObjects(ctx, label, []store.PrunedBackup{{TargetID: byID[id].TargetID, ObjectKey: byID[id].ObjectKey}})
	}
	if needed > 0 {
		s.log().Info("backup: scheduled volume retention kept backups that are still needed", slog.String("service_volume", label), slog.Int("kept", needed))
	}
	if removed == 0 {
		return PruneNotice{}
	}
	s.log().Info("backup: scheduled volume retention pruned backups", slog.String("service_volume", label), slog.Int("deleted", removed))
	return PruneNotice{Count: removed, Daily: policy.RetainDaily, Weekly: policy.RetainWeekly, Monthly: policy.RetainMonthly}
}
