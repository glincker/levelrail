package api

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type oplogCaptureStore interface {
	SetDatabaseOplogCapture(ctx context.Context, name, targetID, enabledAt string, retentionDays int) error
}

// envOplogRetentionDays seeds the retention of a database enabled without one.
const envOplogRetentionDays = "APP_OPLOG_RETENTION_DAYS"

const (
	defaultOplogRetentionDays = 7
	maxOplogRetentionDays     = 3650
)

func seedOplogRetentionDays() int {
	if n, err := strconv.Atoi(os.Getenv(envOplogRetentionDays)); err == nil && n > 0 && n <= maxOplogRetentionDays {
		return n
	}
	return defaultOplogRetentionDays
}

type oplogWindowSource interface {
	OplogWindow(ctx context.Context, targetID, root string, enabledAt time.Time) (backup.OplogWindow, error)
}

type enableOplogCaptureRequest struct {
	TargetID string `json:"target_id,omitempty"`
	// RetentionDays changes how long chunks are kept; omitted keeps the current value.
	RetentionDays int `json:"retention_days,omitempty"`
}

type oplogGapResource struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type oplogCaptureResource struct {
	Engine    string `json:"engine"`
	Enabled   bool   `json:"enabled"`
	EnabledAt string `json:"enabled_at,omitempty"`
	TargetID  string `json:"target_id,omitempty"`
	// RetentionDays is how long chunks are kept; the captured range shrinks with it.
	RetentionDays int `json:"retention_days,omitempty"`
	// RestoreAvailable reports that there is captured history this server can restore from.
	RestoreAvailable bool   `json:"restore_available"`
	CapturedStart    string `json:"captured_start,omitempty"`
	CapturedEnd      string `json:"captured_end,omitempty"`
	// Gaps lists history that was lost; captured_start is after the latest one.
	Gaps        []oplogGapResource `json:"gaps,omitempty"`
	WindowError string             `json:"window_error,omitempty"`
	Shipping    *walShipResource   `json:"shipping,omitempty"`
	// Notice is set when a change replaces the database container.
	Notice string `json:"notice,omitempty"`
}

const oplogRestartNotice = "the database restarts to apply this; apps bound to it may need a restart to reconnect"

// handleEnableOplogCapture turns on MongoDB oplog capture to a backup target.
func (rt *Router) handleEnableOplogCapture(w http.ResponseWriter, r *http.Request) {
	// ref: dd181750651e
	name := r.PathValue("name")
	db, ok := rt.loadDatabaseForRunner(w, r, name, "api: enable oplog capture: load database failed")
	if !ok {
		return
	}
	if db.Engine != store.EngineMongoDB {
		writeError(w, http.StatusBadRequest, "oplog capture is only supported for mongodb, not "+db.Engine)
		return
	}
	setter, canSet := rt.databases.(oplogCaptureStore)
	if _, canShip := rt.walShipStatus.(oplogWindowSource); !canShip || !canSet {
		writeError(w, http.StatusNotImplemented, "oplog capture is not configured on this control plane (no master key set)")
		return
	}
	if !rt.isLocalNode(db.NodeID) {
		writeError(w, http.StatusConflict, "oplog capture is only supported for databases on the control plane's own node")
		return
	}
	var req enableOplogCaptureRequest
	if r.ContentLength != 0 {
		decoded, ok := decodeJSON[enableOplogCaptureRequest](w, r, maxDecodeBodyBytes, decodeAllowEmpty(), decodeMessage(msgInvalidRequestBody))
		if !ok {
			return
		}
		req = decoded
	}
	if req.RetentionDays < 0 || req.RetentionDays > maxOplogRetentionDays {
		writeError(w, http.StatusBadRequest, "retention_days must be between 1 and "+strconv.Itoa(maxOplogRetentionDays))
		return
	}
	targetID := cmp.Or(req.TargetID, db.OplogTargetID, db.BackupTargetID)
	retention := cmp.Or(req.RetentionDays, db.OplogRetentionDays, seedOplogRetentionDays())
	if targetID == "" {
		writeError(w, http.StatusBadRequest, "target_id is required when the database has no backup target")
		return
	}
	target, err := rt.callerBackupTarget(r, targetID, db.OplogTargetID, db.BackupTargetID)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: enable oplog capture: load backup target failed", err, slog.String("name", name))
		return
	}
	if strings.HasPrefix(target.Endpoint, store.AgentEndpointScheme) || strings.HasPrefix(target.Endpoint, store.LocalEndpointScheme) {
		writeError(w, http.StatusBadRequest, "oplog capture needs an S3 compatible backup target, not a node directory")
		return
	}
	if rt.refuseAzureTarget(w, r, targetID, "oplog capture") {
		return
	}
	var notice string
	if db.OplogTargetID != targetID || db.OplogRetentionDays != retention {
		if db.OplogTargetID == "" {
			notice = oplogRestartNotice
		}
		// Only a new target starts a new history, a retention change keeps it.
		enabledAt := db.OplogEnabledAt
		if db.OplogTargetID != targetID {
			enabledAt = time.Now().UTC().Format(time.RFC3339)
		}
		if err := setter.SetDatabaseOplogCapture(r.Context(), name, targetID, enabledAt, retention); err != nil {
			rt.internalError(w, "api: enable oplog capture failed", err, slog.String("name", name))
			return
		}
		rt.nudgeReconciler()
	}
	rt.writeOplogCapture(w, r, notice)
}

// handleDisableOplogCapture turns MongoDB oplog capture off, keeping shipped chunks.
func (rt *Router) handleDisableOplogCapture(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	setter, ok := rt.databases.(oplogCaptureStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "oplog capture is not supported by this store")
		return
	}
	if err := setter.SetDatabaseOplogCapture(r.Context(), name, "", "", 0); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: disable oplog capture failed", err, slog.String("name", name))
		return
	}
	rt.nudgeReconciler()
	rt.writeOplogCapture(w, r, oplogRestartNotice)
}

// handleGetOplogCapture reports the captured oplog range and its gaps.
func (rt *Router) handleGetOplogCapture(w http.ResponseWriter, r *http.Request) {
	rt.writeOplogCapture(w, r, "")
}

func (rt *Router) writeOplogCapture(w http.ResponseWriter, r *http.Request, notice string) {
	name := r.PathValue("name")
	db, ok := rt.loadDatabaseForRunner(w, r, name, "api: get oplog capture: load database failed")
	if !ok {
		return
	}
	res := oplogCaptureResource{Engine: db.Engine, Enabled: db.OplogTargetID != "", EnabledAt: db.OplogEnabledAt, TargetID: db.OplogTargetID, RetentionDays: db.OplogRetentionDays, Notice: notice}
	if src, ok := rt.walShipStatus.(oplogWindowSource); ok && res.Enabled {
		enabledAt, err := time.Parse(time.RFC3339, db.OplogEnabledAt)
		var win backup.OplogWindow
		if err == nil {
			win, err = src.OplogWindow(r.Context(), db.OplogTargetID, db.WALKeyRoot(), enabledAt)
		}
		switch {
		case err != nil:
			res.WindowError = err.Error()
		case win.Chunks > 0:
			res.RestoreAvailable = rt.mongoPITRRestoreRunner != nil
			res.CapturedStart = win.Start.Format(time.RFC3339)
			res.CapturedEnd = win.End.Format(time.RFC3339)
			for _, g := range win.Gaps {
				res.Gaps = append(res.Gaps, oplogGapResource{From: g.From.Format(time.RFC3339), To: g.To.Format(time.RFC3339)})
			}
		}
		if st, ok := rt.walShipStatus.WALShipStatus(name); ok {
			res.Shipping = toWALShipResource(st)
		}
	}
	writeJSON(w, http.StatusOK, res)
}
