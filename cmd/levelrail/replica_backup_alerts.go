package main

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// replicaLagAlertSource feeds kind=replica_lag rules from the reported state of every read copy.
type replicaLagAlertSource struct{ db *store.DB }

func (s replicaLagAlertSource) ReplicaLags(ctx context.Context) ([]alerting.ReplicaLag, error) {
	// ref: 8bac532940c3
	copies, err := s.db.ListReplicaDatabaseCopies(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]alerting.ReplicaLag, 0, len(copies))
	for _, c := range copies {
		out = append(out, alerting.ReplicaLag{Database: c.DatabaseName, NodeID: c.NodeID, LagSeconds: c.LagSeconds})
	}
	return out, nil
}

// backupDurationAlertSource feeds kind=backup_duration rules from recent backup history.
type backupDurationAlertSource struct{ db *store.DB }

func (s backupDurationAlertSource) RecentBackupDurations(ctx context.Context) ([]alerting.BackupDurationSeries, error) {
	rows, err := s.db.ListAllBackupHistory(ctx, backupSizeHistoryRows, nil)
	if err != nil {
		return nil, err
	}
	return backupDurationSeries(rows), nil
}

// backupDurationSeries keeps the history's newest-first order and skips rows without both timestamps.
func backupDurationSeries(rows []store.BackupHistory) []alerting.BackupDurationSeries {
	idx := map[string]int{}
	var out []alerting.BackupDurationSeries
	for _, h := range rows {
		if h.Status != store.BackupStatusSucceeded {
			continue
		}
		started, err := time.Parse(time.RFC3339, h.StartedAt)
		if err != nil {
			continue
		}
		finished, err := time.Parse(time.RFC3339, h.FinishedAt)
		if err != nil || finished.Before(started) {
			continue
		}
		name := h.DatabaseName
		if h.ResourceKind == store.BackupResourceKindVolume {
			name = h.ServiceName + "/" + h.VolumeName
		}
		i, ok := idx[name]
		if !ok {
			i = len(out)
			idx[name] = i
			out = append(out, alerting.BackupDurationSeries{Resource: name})
		}
		out[i].Seconds = append(out[i].Seconds, int64(finished.Sub(started).Seconds()))
	}
	return out
}

func wireReplicaAndDurationAlerts(engine *alerting.Engine, db *store.DB, live *runtimesettings.Service) {
	engine.SetReplicaLag(replicaLagAlertSource{db: db}, func(c context.Context) int {
		return live.Int(c, runtimesettings.KeyDatabaseReplicaLagAlert)
	})
	engine.SetBackupDuration(backupDurationAlertSource{db: db}, func(c context.Context) alerting.BackupDurationPolicy {
		return alerting.BackupDurationPolicy{
			Percent:    live.Int(c, runtimesettings.KeyBackupDurationPercent),
			Baseline:   live.Int(c, runtimesettings.KeyBackupDurationBaseline),
			MinSeconds: live.Int(c, runtimesettings.KeyBackupDurationMinSeconds),
		}
	})
}
