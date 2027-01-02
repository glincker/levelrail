package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

const (
	maxCoverageDays     = 30
	coverageDayRunLimit = 5000
)

type coverageDayRunStore interface {
	ListBackupHistorySince(ctx context.Context, apps, databases []string, since time.Time, limit int) ([]store.BackupHistory, error)
}

// coverageWindow is the opt-in per day history (?days=N&timezone=IANA); days 0 means not asked.
type coverageWindow struct {
	days int
	loc  *time.Location
}

func parseCoverageWindow(w http.ResponseWriter, r *http.Request) (coverageWindow, bool) {
	// ref: 1e75e07ea23c
	v := r.URL.Query().Get("days")
	if v == "" {
		return coverageWindow{}, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > maxCoverageDays {
		writeError(w, http.StatusBadRequest, "days must be a whole number from 1 to "+strconv.Itoa(maxCoverageDays))
		return coverageWindow{}, false
	}
	loc, err := time.LoadLocation(r.URL.Query().Get("timezone"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "timezone must be an IANA name such as Europe/Berlin")
		return coverageWindow{}, false
	}
	return coverageWindow{days: n, loc: loc}, true
}

// coverageDayKey matches a coverage row to its history records.
func coverageDayKey(kind, app, name string) string {
	if kind == store.BackupResourceKindVolume {
		return kind + ":" + app + ":" + name
	}
	return store.BackupResourceKindDatabase + "::" + name
}

// addCoverageDays fills Days from one query over the rows the caller may already see.
func (rt *Router) addCoverageDays(ctx context.Context, win coverageWindow, out []coverageRowResource) error {
	history, ok := rt.backupHistory.(coverageDayRunStore)
	if win.days == 0 || !ok || len(out) == 0 {
		return nil
	}
	var apps, databases []string
	for _, r := range out {
		if r.Kind == store.BackupResourceKindVolume {
			apps = append(apps, r.AppName)
		} else {
			databases = append(databases, r.Name)
		}
	}
	now := time.Now()
	runs, err := history.ListBackupHistorySince(ctx, apps, databases, store.BackupDaysStart(now, win.loc, win.days), coverageDayRunLimit)
	if err != nil {
		return fmt.Errorf("list backup runs: %w", err)
	}
	points := make(map[string][]store.BackupRunPoint)
	for _, h := range runs {
		name := h.DatabaseName
		if h.ServiceName != "" {
			name = h.VolumeName
		}
		key := coverageDayKey(h.ResourceKind, h.ServiceName, name)
		points[key] = append(points[key], store.BackupRunPoint{StartedAt: h.StartedAt, Status: h.Status})
	}
	cut := ""
	if len(runs) == coverageDayRunLimit {
		if at, err := time.Parse(time.RFC3339, runs[len(runs)-1].StartedAt); err == nil {
			cut = at.In(win.loc).Format(time.DateOnly)
		}
	}
	for i := range out {
		days := store.BucketBackupDays(points[coverageDayKey(out[i].Kind, out[i].AppName, out[i].Name)], now, win.loc, win.days)
		out[i].Days = trimDaysAfter(days, cut)
	}
	return nil
}

// trimDaysAfter keeps the days after cut, the oldest day a capped query only partly read.
func trimDaysAfter(days []store.BackupDay, cut string) []store.BackupDay {
	for len(days) > 0 && cut != "" && days[0].Date <= cut {
		days = days[1:]
	}
	return days
}

// coverageEngines names the engine of each database row.
func (rt *Router) coverageEngines(ctx context.Context, rows []backup.CoverageRow) (map[string]string, error) {
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, d := range dbs {
		out[d.Name] = d.Engine
	}
	return out, nil
}
