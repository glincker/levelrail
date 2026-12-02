package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// ControlPlaneBackupManager is the surface the /system/backups routes need.
type ControlPlaneBackupManager interface {
	Create(ctx context.Context) (cpbackup.Info, error)
	List() ([]cpbackup.Info, error)
	Open(name string) (*os.File, cpbackup.Info, error)
	Delete(name string) error
	Verify(ctx context.Context, name string) (cpbackup.VerifyResult, error)
}

// WithControlPlaneBackups enables the /api/v1/system/backups routes.
// Without one, they return 501.
func WithControlPlaneBackups(m ControlPlaneBackupManager) Option {
	return func(rt *Router) { rt.cpBackups = m }
}

// WithControlPlaneBackupScheduleDisabled tells the doctor check that
// scheduled snapshots are switched off, so it reports unknown, not a warning.
func WithControlPlaneBackupScheduleDisabled(disabled bool) Option {
	return func(rt *Router) { rt.cpBackupScheduleOff = disabled }
}

// cpBackupScheduleDisabled reads cp_backup.interval live; the boot option is
// only the fallback when no settings service is wired.
func (rt *Router) cpBackupScheduleDisabled() bool {
	if rs := rt.RuntimeSettings(); rs != nil {
		return rs.Duration(context.Background(), runtimesettings.KeyCPBackupInterval) == 0
	}
	return rt.cpBackupScheduleOff
}

func (rt *Router) cpBackupsOrNotImplemented(w http.ResponseWriter) (ControlPlaneBackupManager, bool) {
	if rt.cpBackups == nil {
		writeError(w, http.StatusNotImplemented, "control plane backups are not configured")
		return nil, false
	}
	return rt.cpBackups, true
}

func (rt *Router) writeCPBackupError(w http.ResponseWriter, action string, err error) {
	switch {
	case errors.Is(err, cpbackup.ErrInvalidName), errors.Is(err, cpbackup.ErrNotFound):
		writeError(w, http.StatusNotFound, "backup not found")
	default:
		rt.internalError(w, "api: control plane backup failed", err, slog.String("action", action))
	}
}

func (rt *Router) handleCreateControlPlaneBackup(w http.ResponseWriter, r *http.Request) {
	m, ok := rt.cpBackupsOrNotImplemented(w)
	if !ok {
		return
	}
	if rt.refuseLowDisk(w, diskguard.OpBackup) {
		return
	}
	info, err := m.Create(r.Context())
	if err != nil {
		rt.writeCPBackupError(w, "create", err)
		return
	}
	writeJSON(w, http.StatusCreated, info)
}

func (rt *Router) handleListControlPlaneBackups(w http.ResponseWriter, _ *http.Request) {
	m, ok := rt.cpBackupsOrNotImplemented(w)
	if !ok {
		return
	}
	list, err := m.List()
	if err != nil {
		rt.writeCPBackupError(w, "list", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// controlPlaneBackupStatusResource is the scheduler's last outcome; absent
// fields mean that outcome has not happened in this process.
type controlPlaneBackupStatusResource struct {
	LastOKAt    *time.Time `json:"last_ok_at,omitempty"`
	LastSkipAt  *time.Time `json:"last_skip_at,omitempty"`
	LastSkip    string     `json:"last_skip,omitempty"`
	LastErrorAt *time.Time `json:"last_error_at,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	Retain      int        `json:"retain"`
	ScheduleOff bool       `json:"schedule_off"`
}

// handleControlPlaneBackupStatus sits beside the list route because the list
// is a bare array that existing clients decode as one.
func (rt *Router) handleControlPlaneBackupStatus(w http.ResponseWriter, _ *http.Request) {
	if _, ok := rt.cpBackupsOrNotImplemented(w); !ok {
		return
	}
	st := cpbackup.LocalBackupStatus()
	out := controlPlaneBackupStatusResource{
		LastOKAt: optTime(st.LastOKAt), LastSkipAt: optTime(st.LastSkipAt), LastSkip: st.LastSkip,
		LastErrorAt: optTime(st.LastErrorAt), LastError: st.LastError,
		ScheduleOff: rt.cpBackupScheduleDisabled(),
	}
	if rs := rt.RuntimeSettings(); rs != nil {
		out.Retain = rs.Int(context.Background(), runtimesettings.KeyCPBackupRetain)
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleDownloadControlPlaneBackup(w http.ResponseWriter, r *http.Request) {
	m, ok := rt.cpBackupsOrNotImplemented(w)
	if !ok {
		return
	}
	f, info, err := m.Open(r.PathValue("name"))
	if err != nil {
		rt.writeCPBackupError(w, "download", err)
		return
	}
	defer func() { _ = f.Close() }()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", info.Name))
	w.Header().Set("X-Content-SHA256", info.SHA256)
	if _, err := io.Copy(w, f); err != nil {
		rt.logger.Error("api: stream control plane backup failed", slog.String("error", err.Error()))
	}
}

func (rt *Router) handleVerifyControlPlaneBackup(w http.ResponseWriter, r *http.Request) {
	m, ok := rt.cpBackupsOrNotImplemented(w)
	if !ok {
		return
	}
	res, err := m.Verify(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.writeCPBackupError(w, "verify", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (rt *Router) handleDeleteControlPlaneBackup(w http.ResponseWriter, r *http.Request) {
	m, ok := rt.cpBackupsOrNotImplemented(w)
	if !ok {
		return
	}
	if err := m.Delete(r.PathValue("name")); err != nil {
		rt.writeCPBackupError(w, "delete", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
