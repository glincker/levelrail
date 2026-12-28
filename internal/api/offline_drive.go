package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/offlinedrive"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const offlineDriveStateFile = "offline-drive.json"

type offlineDriveStatus struct {
	Path      string                  `json:"path"`
	Present   bool                    `json:"present"`
	Approved  bool                    `json:"approved"`
	Problem   string                  `json:"problem,omitempty"`
	Source    string                  `json:"mount_source,omitempty"`
	LastSeen  time.Time               `json:"last_seen,omitzero"`
	Inventory *offlinedrive.Inventory `json:"inventory,omitempty"`
}

// offlineDriveStatusNow only reads: it never writes to the drive.
func (rt *Router) offlineDriveStatusNow(ctx context.Context) offlineDriveStatus {
	// ref: 538ad8259489
	cfg := rt.runtimeSettings.OfflineDrive(ctx)
	st := offlineDriveStatus{Path: cfg.Path}
	if cfg.Path == "" || rt.dataDir == "" {
		return st
	}
	st.LastSeen = offlinedrive.LastSeen(filepath.Join(rt.dataDir, offlineDriveStateFile), cfg.Path)
	drive, err := offlinedrive.Open(cfg.Path, []string{rt.dataDir}, nil)
	if err != nil {
		switch {
		case errors.Is(err, offlinedrive.ErrNoMarker), errors.Is(err, fs.ErrNotExist):
			st.Problem = "no approved drive is mounted there"
		default:
			st.Problem = err.Error()
		}
		st.Source = offlinedrive.MountSource(cfg.Path)
		return st
	}
	defer func() { _ = drive.Close() }()
	st.Present, st.Source = true, offlinedrive.MountSource(cfg.Path)
	st.Approved = slices.Contains(cfg.DriveIDs, drive.Marker.ID)
	if inv, err := drive.Inventory(); err != nil {
		st.Problem = err.Error()
	} else {
		st.Inventory = &inv
	}
	return st
}

// offlineDriveItems is the status item for a drive that has not been seen for too long.
func (rt *Router) offlineDriveItems(ctx context.Context, now time.Time) []attention.Item {
	cfg := rt.runtimeSettings.OfflineDrive(ctx)
	if cfg.Path == "" || rt.dataDir == "" {
		return nil
	}
	seen := offlinedrive.LastSeen(filepath.Join(rt.dataDir, offlineDriveStateFile), cfg.Path)
	return attention.OfflineDriveItem(cfg.Path, seen, now, cfg.UnseenAfter)
}

func (rt *Router) handleGetOfflineDrive(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, rt.offlineDriveStatusNow(r.Context()))
}

// handleApproveOfflineDrive marks and approves the drive at the saved folder. The request names no path on purpose.
func (rt *Router) handleApproveOfflineDrive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg := rt.runtimeSettings.OfflineDrive(ctx)
	if cfg.Path == "" || rt.dataDir == "" {
		writeError(w, http.StatusConflict, "set the backup drive folder ("+runtimesettings.KeyOfflineDrivePath+") first")
		return
	}
	m, _, err := offlinedrive.Init(cfg.Path, []string{rt.dataDir}, nil, time.Now())
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if !slices.Contains(cfg.DriveIDs, m.ID) {
		raw, err := json.Marshal(append(slices.Clone(cfg.DriveIDs), m.ID))
		if err != nil {
			rt.internalError(w, "api: offline drive: encode ids", err)
			return
		}
		if _, err := rt.runtimeSettings.Set(ctx, runtimesettings.KeyOfflineDriveIDs, raw, rt.accessActor(r).name); err != nil {
			rt.internalError(w, "api: offline drive: approve", err)
			return
		}
	}
	offlinedrive.RequestPass()
	writeJSON(w, http.StatusOK, rt.offlineDriveStatusNow(ctx))
}

func (rt *Router) handleSyncOfflineDrive(w http.ResponseWriter, r *http.Request) {
	st := rt.offlineDriveStatusNow(r.Context())
	if !st.Present || !st.Approved {
		writeError(w, http.StatusConflict, "no approved drive is mounted")
		return
	}
	offlinedrive.RequestPass()
	writeJSON(w, http.StatusAccepted, st)
}
