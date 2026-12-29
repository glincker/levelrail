package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

// Loss statuses beyond the restore proof states. Only proofProven means a restore worked.
const (
	lossNoBackup  = "no_backup"
	lossLocalOnly = "local_only"
	lossUnknown   = "unknown"
	lossHostPath  = "host_path"
)

// serverLossItem is one piece of data stored on a lost server.
type serverLossItem struct {
	Kind   string `json:"kind"`
	App    string `json:"app,omitempty"`
	Name   string `json:"name"`
	Status string `json:"status"`
	// BackupAgeSeconds is the age of the newest backup, left out when no usable copy is known.
	BackupAgeSeconds int64  `json:"backup_age_seconds,omitempty"`
	LastProvenAt     string `json:"last_proven_at,omitempty"`
}

type serverLossData struct {
	Items    []serverLossItem `json:"items"`
	Proven   int              `json:"proven"`
	Unproven int              `json:"unproven"`
	NoBackup int              `json:"no_backup"`
	Unknown  int              `json:"unknown"`
	// OldestProvenBackupAgeSeconds covers proven items only.
	OldestProvenBackupAgeSeconds int64 `json:"oldest_proven_backup_age_seconds,omitempty"`
}

func (d *serverLossData) add(it serverLossItem) {
	// ref: c83f271c0cac
	switch it.Status {
	case proofProven:
		d.Proven++
		d.OldestProvenBackupAgeSeconds = max(d.OldestProvenBackupAgeSeconds, it.BackupAgeSeconds)
	case lossNoBackup:
		d.NoBackup++
	case lossUnknown:
		d.Unknown++
	default:
		d.Unproven++
	}
	d.Items = append(d.Items, it)
}

// lossItemFrom judges one resource. A local backup copy may sit on the lost server, so it never counts.
func lossItemFrom(res restoreProofResource, app string, known, onlyLocal bool) serverLossItem {
	it := serverLossItem{Kind: res.Kind, App: app, Name: res.Name}
	switch {
	case !known:
		it.Status = lossUnknown
	case res.LatestBackupID == "" || res.LatestBackupEmpty:
		it.Status = lossNoBackup
	case onlyLocal:
		it.Status = lossLocalOnly
	default:
		it.Status, it.BackupAgeSeconds, it.LastProvenAt = res.State, res.RPOSeconds, res.LastPassedAt
	}
	return it
}

// serverLossData lists the volumes, host paths and databases stored on the lost nodes.
// Unreadable backup health makes every backup unknown instead of failing the report.
func (rt *Router) serverLossData(ctx context.Context, lost map[string]bool, now time.Time) (serverLossData, error) {
	out := serverLossData{Items: []serverLossItem{}}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return out, err
	}
	databases, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return out, err
	}
	var rows []backup.ResourceHealth
	known := rt.backupProtection != nil
	if known {
		if rows, err = rt.backupHealth(ctx); err != nil {
			rt.logger.Warn("api: server loss: backup health", slog.Any("error", err))
			known = false
		}
	}
	local := rt.localBackupTargetIDs(ctx)
	interval := time.Duration(rt.globalDrillHours(ctx)) * time.Hour
	for _, s := range services {
		if !lost[rt.homeNodeID(s.NodeID)] {
			continue
		}
		// The attached database is counted where the database itself runs.
		volumesOnly := s
		volumesOnly.DatabaseAttachment = nil
		for _, res := range appRestoreProofFromRows(rows, nil, volumesOnly, now, interval) {
			out.add(lossItemFrom(res, s.Name, known, onlyLocalTargets(rows, local, res.Kind, s.Name, res.Name)))
		}
		for _, m := range s.BindMounts {
			if !m.ReadOnly {
				out.add(serverLossItem{Kind: lossHostPath, App: s.Name, Name: m.HostPath, Status: lossUnknown})
			}
		}
	}
	for _, d := range databases {
		if !lost[rt.homeNodeID(d.NodeID)] {
			continue
		}
		svc := store.DesiredService{DatabaseAttachment: &store.DatabaseAttachment{DatabaseName: d.Name}}
		for _, res := range appRestoreProofFromRows(rows, nil, svc, now, interval) {
			out.add(lossItemFrom(res, "", known, onlyLocalTargets(rows, local, res.Kind, "", res.Name)))
		}
	}
	return out, nil
}
