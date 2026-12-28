package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// SQLReportStore persists where scheduled query results are sent.
type SQLReportStore interface {
	SaveDatabaseSQLReport(ctx context.Context, r store.DatabaseSQLReport) error
	GetDatabaseSQLReport(ctx context.Context, scheduleID string) (store.DatabaseSQLReport, error)
	SetDatabaseSQLReportStatus(ctx context.Context, scheduleID, status string) error
	DeleteDatabaseSQLReport(ctx context.Context, scheduleID string) error
}

type sqlReportResource struct {
	ChannelID   string `json:"channel_id"`
	When        string `json:"when"`
	Format      string `json:"format"`
	MatchColumn string `json:"match_column,omitempty"`
	MatchOp     string `json:"match_op,omitempty"`
	MatchValue  string `json:"match_value,omitempty"`
	// Stale is set when the query changed after the delivery was approved: nothing is sent.
	Stale      bool   `json:"stale,omitempty"`
	LastStatus string `json:"last_status,omitempty"`
	LastAt     string `json:"last_at,omitempty"`
}

func (rt *Router) sqlReportSchedule(w http.ResponseWriter, r *http.Request) (SQLReportStore, store.DatabaseSQLSchedule, bool) {
	// ref: 498010841099
	var none store.DatabaseSQLSchedule
	reports, ok := rt.databases.(SQLReportStore)
	schedules, ok2 := rt.databases.(SQLScheduleStore)
	if !ok || !ok2 {
		writeError(w, http.StatusNotImplemented, "scheduled queries are not configured")
		return nil, none, false
	}
	s, err := schedules.GetDatabaseSQLSchedule(r.Context(), r.PathValue("name"), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "schedule not found")
		return nil, none, false
	}
	return reports, s, true
}

// handleGetSQLReport handles GET /api/v1/databases/{name}/sql-schedules/{id}/report.
func (rt *Router) handleGetSQLReport(w http.ResponseWriter, r *http.Request) {
	reports, s, ok := rt.sqlReportSchedule(w, r)
	if !ok {
		return
	}
	rep, err := reports.GetDatabaseSQLReport(r.Context(), s.ID)
	if errors.Is(err, store.ErrSQLReportNotFound) {
		writeJSON(w, http.StatusOK, sqlReportResource{})
		return
	}
	if err != nil {
		rt.internalError(w, "api: get sql report failed", err)
		return
	}
	writeJSON(w, http.StatusOK, sqlReportResource{
		ChannelID: rep.ChannelID, When: rep.When, Format: rep.Format, MatchColumn: rep.MatchColumn, MatchOp: rep.MatchOp, MatchValue: rep.MatchValue,
		Stale: rep.Fingerprint != s.Fingerprint, LastStatus: rep.LastStatus, LastAt: rep.LastAt,
	})
}

// handlePutSQLReport handles PUT .../report. Root only: query results leave the box.
func (rt *Router) handlePutSQLReport(w http.ResponseWriter, r *http.Request) {
	reports, s, ok := rt.sqlReportSchedule(w, r)
	if !ok {
		return
	}
	var req sqlReportResource
	if !decodeReq(w, r, &req) {
		return
	}
	if s.Writes {
		writeError(w, http.StatusBadRequest, "only a read-only schedule can be delivered")
		return
	}
	spec := alerting.SQLReport{When: req.When, Format: req.Format, MatchColumn: req.MatchColumn, MatchOp: req.MatchOp, MatchValue: req.MatchValue}
	if err := spec.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if rt.notificationChannels == nil || rt.deviceNotifier == nil {
		writeError(w, http.StatusNotImplemented, "notifications are not configured")
		return
	}
	ch, err := rt.notificationChannels.GetNotificationChannel(r.Context(), req.ChannelID)
	if errors.Is(err, alerting.ErrNotificationChannelNotFound) || (err == nil && !rt.sqlReportChannelAllowed(r.Context(), ch.ProjectID, s.DatabaseName)) {
		writeError(w, http.StatusBadRequest, "choose a notification channel of this database's project, or one that serves every project")
		return
	}
	if err != nil {
		rt.internalError(w, "api: sql report: load channel failed", err)
		return
	}
	if err := reports.SaveDatabaseSQLReport(r.Context(), store.DatabaseSQLReport{
		ScheduleID: s.ID, ChannelID: ch.ID, When: spec.When, Format: spec.Format,
		MatchColumn: spec.MatchColumn, MatchOp: spec.MatchOp, MatchValue: spec.MatchValue, Fingerprint: s.Fingerprint,
	}); err != nil {
		rt.internalError(w, "api: save sql report failed", err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

// handleDeleteSQLReport handles DELETE .../report.
func (rt *Router) handleDeleteSQLReport(w http.ResponseWriter, r *http.Request) {
	reports, s, ok := rt.sqlReportSchedule(w, r)
	if !ok {
		return
	}
	if err := reports.DeleteDatabaseSQLReport(r.Context(), s.ID); err != nil {
		rt.internalError(w, "api: delete sql report failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sqlReportChannelAllowed: a project's channel only receives rows of that project's databases.
func (rt *Router) sqlReportChannelAllowed(ctx context.Context, channelProject, databaseName string) bool {
	if channelProject == "" {
		return true
	}
	d, err := rt.databases.GetDesiredDatabase(ctx, databaseName)
	return err == nil && d != nil && d.ProjectID == channelProject
}

// deliverSQLReport sends a successful run's rows where the schedule asks. Never fails the run.
func (rt *Router) deliverSQLReport(ctx context.Context, s store.DatabaseSQLSchedule, res dbviewer.Result, limits runtimesettings.SQLScheduleLimits) {
	reports, ok := rt.databases.(SQLReportStore)
	if !ok || s.Writes || rt.notificationChannels == nil || rt.deviceNotifier == nil {
		return
	}
	rep, err := reports.GetDatabaseSQLReport(ctx, s.ID)
	if errors.Is(err, store.ErrSQLReportNotFound) {
		return
	}
	if err != nil {
		rt.logger.Warn("api: sql report: load failed", slog.String("schedule", s.ID), slog.String("error", err.Error()))
		return
	}
	status := rt.sendSQLReport(ctx, s, rep, res, limits)
	if err := reports.SetDatabaseSQLReportStatus(context.WithoutCancel(ctx), s.ID, status); err != nil {
		rt.logger.Warn("api: sql report: save status failed", slog.String("schedule", s.ID), slog.String("error", err.Error()))
	}
}

func (rt *Router) sendSQLReport(ctx context.Context, s store.DatabaseSQLSchedule, rep store.DatabaseSQLReport, res dbviewer.Result, limits runtimesettings.SQLScheduleLimits) string {
	if rep.Fingerprint != s.Fingerprint {
		return "skipped: the query changed, save the delivery again"
	}
	spec := alerting.SQLReport{When: rep.When, Format: rep.Format, MatchColumn: rep.MatchColumn, MatchOp: rep.MatchOp, MatchValue: rep.MatchValue}
	data := alerting.SQLReportData{Title: s.Name + " (" + s.DatabaseName + ")", Columns: res.Columns, Rows: res.Rows, Truncated: res.Truncated}
	due, err := spec.Due(data)
	if err != nil {
		return "failed: " + err.Error()
	}
	if !due {
		return "not sent: condition not met"
	}
	ch, err := rt.notificationChannels.GetNotificationChannel(ctx, rep.ChannelID)
	if err != nil || !ch.Enabled || !rt.sqlReportChannelAllowed(ctx, ch.ProjectID, s.DatabaseName) {
		return "failed: the channel is gone or disabled"
	}
	sendCtx := alerting.WithPushAudience(ctx, alerting.PushAudience{RootOnly: true})
	if err := rt.deviceNotifier.SendNotice(sendCtx, *ch, spec.Text(data, limits.SampleRows, limits.SampleBytes)); err != nil {
		// The sender's error can carry the channel URL, so it is not stored or logged.
		rt.logger.Warn("api: sql report: send failed", slog.String("schedule", s.ID), slog.String("channel", ch.ID))
		return "failed: the channel refused the message"
	}
	return "sent"
}
