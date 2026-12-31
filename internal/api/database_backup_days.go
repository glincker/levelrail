package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultBackupCalendarDays = 30
	maxBackupCalendarDays     = 366
)

type backupRunPointStore interface {
	ListBackupRunPoints(ctx context.Context, databaseName string, since time.Time) ([]store.BackupRunPoint, error)
}

type backupDaysResponse struct {
	Database string            `json:"database"`
	Timezone string            `json:"timezone"`
	Days     []store.BackupDay `json:"days"`
}

// handleDatabaseBackupDays counts backup runs per day, gaps included (?days=N&timezone=IANA).
func (rt *Router) handleDatabaseBackupDays(w http.ResponseWriter, r *http.Request) {
	runs, ok := rt.backupHistory.(backupRunPointStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "backup history is not configured")
		return
	}
	days := defaultBackupCalendarDays
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxBackupCalendarDays {
			writeError(w, http.StatusBadRequest, "days must be a whole number from 1 to "+strconv.Itoa(maxBackupCalendarDays))
			return
		}
		days = n
	}
	loc, err := time.LoadLocation(r.URL.Query().Get("timezone"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "timezone must be an IANA name such as Europe/Berlin")
		return
	}
	name := r.PathValue("name")
	if _, ok := rt.loadDatabaseForRunner(w, r, name, "api: backup days: load database failed"); !ok {
		return
	}
	now := time.Now()
	points, err := runs.ListBackupRunPoints(r.Context(), name, store.BackupDaysStart(now, loc, days))
	if err != nil {
		rt.internalError(w, "api: backup days: list failed", err)
		return
	}
	writeJSON(w, http.StatusOK, backupDaysResponse{Database: name, Timezone: loc.String(), Days: store.BucketBackupDays(points, now, loc, days)})
}
