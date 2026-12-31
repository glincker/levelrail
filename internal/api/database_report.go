package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/slowquery"
)

const reportSlowQueryWindow = 24 * time.Hour

// A section with Available false has no other fields: nothing is guessed.
type reportSize struct {
	Available bool       `json:"available"`
	Bytes     int64      `json:"bytes,omitempty"`
	SampledAt *time.Time `json:"sampled_at,omitempty"`
}

type reportGrowth struct {
	Available   bool       `json:"available"`
	Since       *time.Time `json:"since,omitempty"`
	ChangeBytes int64      `json:"change_bytes,omitempty"`
}

type reportBackup struct {
	Available     bool   `json:"available"`
	Status        string `json:"status,omitempty"`
	StartedAt     string `json:"started_at,omitempty"`
	LastSuccessAt string `json:"last_success_at,omitempty"`
	SizeBytes     int64  `json:"size_bytes,omitempty"`
}

type reportDrill struct {
	Available bool   `json:"available"`
	Status    string `json:"status,omitempty"`
	StartedAt string `json:"started_at,omitempty"`
}

type reportSlowQueries struct {
	Available   bool  `json:"available"`
	Count       int   `json:"count"`
	MaxMs       int64 `json:"max_ms"`
	WindowHours int   `json:"window_hours"`
}

type databaseReportResponse struct {
	Database    string            `json:"database"`
	Engine      string            `json:"engine"`
	GeneratedAt time.Time         `json:"generated_at"`
	Size        reportSize        `json:"size"`
	Growth      reportGrowth      `json:"growth"`
	LastBackup  reportBackup      `json:"last_backup"`
	LastDrill   reportDrill       `json:"last_drill"`
	SlowQueries reportSlowQueries `json:"slow_queries"`
}

// handleDatabaseReport returns size, growth, backup, drill and slow query facts. It never carries query text or error text.
func (rt *Router) handleDatabaseReport(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format != "" && format != "json" && format != schemaFormatMarkdown {
		writeError(w, http.StatusBadRequest, "format must be json or markdown")
		return
	}
	name := r.PathValue("name")
	db, ok := rt.loadDatabaseForRunner(w, r, name, "api: database report: load database failed")
	if !ok {
		return
	}
	rep := databaseReportResponse{Database: name, Engine: db.Engine, GeneratedAt: time.Now().UTC()}
	rep.Size, rep.Growth = rt.reportSizeAndGrowth(r, name)
	rep.LastBackup = rt.reportLastBackup(r, name)
	rep.LastDrill = rt.reportLastDrill(r, name)
	rep.SlowQueries = rt.reportSlowQueries(r, name, db.Engine, db.NodeID)
	if format == schemaFormatMarkdown {
		writeAttachment(w, "text/markdown; charset=utf-8", name+"-report.md", reportMarkdown(rep))
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (rt *Router) reportWarn(section, name string, err error) {
	rt.logger.Warn("api: database report: "+section+" unavailable", slog.String("name", name), slog.String("error", err.Error()))
}

func (rt *Router) reportSizeAndGrowth(r *http.Request, name string) (reportSize, reportGrowth) {
	gs, ok := rt.databases.(growthStore)
	if !ok {
		return reportSize{}, reportGrowth{}
	}
	cfg := rt.runtimeSettings.DBGrowth(r.Context())
	passes := int(cfg.Retention/max(cfg.Interval, time.Minute)) + 1
	pts, err := gs.ListGrowth(r.Context(), name, time.Now().Add(-cfg.Retention), passes)
	if err != nil {
		rt.reportWarn("size", name, err)
		return reportSize{}, reportGrowth{}
	}
	return summarizeGrowth(pts)
}

// summarizeGrowth totals table rows (index rows are part of them) of the first and newest pass; pts is oldest first.
func summarizeGrowth(pts []store.GrowthPoint) (reportSize, reportGrowth) {
	var first, last time.Time
	var firstBytes, lastBytes int64
	for _, p := range pts {
		if p.IndexName != "" {
			continue
		}
		if first.IsZero() {
			first = p.SampledAt
		}
		if p.SampledAt.Equal(first) {
			firstBytes += p.SizeBytes
		}
		if !p.SampledAt.Equal(last) {
			last, lastBytes = p.SampledAt, 0
		}
		lastBytes += p.SizeBytes
	}
	if first.IsZero() {
		return reportSize{}, reportGrowth{}
	}
	size := reportSize{Available: true, Bytes: lastBytes, SampledAt: &last}
	if first.Equal(last) {
		return size, reportGrowth{}
	}
	return size, reportGrowth{Available: true, Since: &first, ChangeBytes: lastBytes - firstBytes}
}

func (rt *Router) reportLastBackup(r *http.Request, name string) reportBackup {
	if rt.backupHistory == nil {
		return reportBackup{}
	}
	runs, err := rt.backupHistory.ListBackupHistory(r.Context(), name, maxBackupHistoryLimit, nil)
	if err != nil {
		rt.reportWarn("last backup", name, err)
		return reportBackup{}
	}
	if len(runs) == 0 {
		return reportBackup{}
	}
	out := reportBackup{Available: true, Status: runs[0].Status, StartedAt: runs[0].StartedAt}
	for _, h := range runs {
		if h.Status == store.BackupStatusSucceeded {
			out.LastSuccessAt, out.SizeBytes = h.FinishedAt, h.SizeBytes
			break
		}
	}
	return out
}

func (rt *Router) reportLastDrill(r *http.Request, name string) reportDrill {
	if rt.backupProtectionStore == nil {
		return reportDrill{}
	}
	drills, err := rt.backupProtectionStore.ListBackupDrills(r.Context(), "", "", name, 1)
	if err != nil {
		rt.reportWarn("last drill", name, err)
		return reportDrill{}
	}
	if len(drills) == 0 {
		return reportDrill{}
	}
	return reportDrill{Available: true, Status: drills[0].Status, StartedAt: drills[0].StartedAt}
}

// discardResponse swallows the error a slow query helper writes: the report marks the section unavailable instead.
type discardResponse struct{ header http.Header }

func (d discardResponse) Header() http.Header         { return d.header }
func (d discardResponse) Write(b []byte) (int, error) { return len(b), nil }
func (d discardResponse) WriteHeader(int)             {}

func (rt *Router) reportSlowQueries(r *http.Request, name, engine, nodeID string) reportSlowQueries {
	sink := discardResponse{header: http.Header{}}
	to := time.Now()
	var entries []slowquery.Entry
	var ok bool
	switch engine {
	case store.EnginePostgres:
		entries, ok = rt.postgresSlowQueryEntries(sink, r, name, to.Add(-reportSlowQueryWindow), to)
	case store.EngineMySQL, store.EngineMariaDB:
		entries, ok = rt.mysqlSlowQueryEntries(sink, r, name, nodeID)
		// The MySQL log is read by line count, so the window is applied here.
		entries = slices.DeleteFunc(entries, func(e slowquery.Entry) bool { return e.Timestamp.Before(to.Add(-reportSlowQueryWindow)) })
	}
	if !ok {
		return reportSlowQueries{}
	}
	out := reportSlowQueries{Available: true, Count: len(entries), WindowHours: int(reportSlowQueryWindow / time.Hour)}
	for _, e := range entries {
		out.MaxMs = max(out.MaxMs, int64(e.DurationMs))
	}
	return out
}

func reportMarkdown(rep databaseReportResponse) string {
	const unavailable = "unavailable"
	var b strings.Builder
	fmt.Fprintf(&b, "# Health report: %s\n\nEngine: %s\nGenerated: %s\n", rep.Database, rep.Engine, rep.GeneratedAt.Format(time.RFC3339))
	section := func(title string, available bool, text func() string) {
		body := unavailable
		if available {
			body = text()
		}
		fmt.Fprintf(&b, "\n## %s\n\n%s\n", title, body)
	}
	section("Size", rep.Size.Available, func() string {
		return fmt.Sprintf("%d bytes in tracked tables, sampled %s", rep.Size.Bytes, rep.Size.SampledAt.Format(time.RFC3339))
	})
	section("Growth", rep.Growth.Available, func() string {
		return fmt.Sprintf("%+d bytes since %s", rep.Growth.ChangeBytes, rep.Growth.Since.Format(time.RFC3339))
	})
	section("Last backup", rep.LastBackup.Available, func() string {
		success := unavailable
		if rep.LastBackup.LastSuccessAt != "" {
			success = fmt.Sprintf("%s (%d bytes)", rep.LastBackup.LastSuccessAt, rep.LastBackup.SizeBytes)
		}
		return fmt.Sprintf("Newest run: %s, started %s\nLast success: %s", rep.LastBackup.Status, rep.LastBackup.StartedAt, success)
	})
	section("Last restore drill", rep.LastDrill.Available, func() string {
		return fmt.Sprintf("%s, started %s", rep.LastDrill.Status, rep.LastDrill.StartedAt)
	})
	section("Slow queries", rep.SlowQueries.Available, func() string {
		return fmt.Sprintf("%d in the last %d hours, slowest %d ms", rep.SlowQueries.Count, rep.SlowQueries.WindowHours, rep.SlowQueries.MaxMs)
	})
	return b.String()
}
