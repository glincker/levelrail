package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cronimport"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type crontabPreviewRequest struct {
	Crontab  string `json:"crontab"`
	Timezone string `json:"timezone"`
	// System marks the /etc/crontab format, which has a user column.
	System bool `json:"system"`
}

// crontabPreviewSkip carries a code only: the client words the reason in its own language.
type crontabPreviewSkip struct {
	Line int    `json:"line"`
	Code string `json:"code"`
	Ref  int    `json:"ref_line,omitempty"`
}

type crontabPreviewResponse struct {
	Timezone string               `json:"timezone"`
	Jobs     []cronimport.Job     `json:"jobs"`
	Skipped  []crontabPreviewSkip `json:"skipped"`
	EnvNames []string             `json:"env_names"`
}

// handlePreviewCrontabImport previews the jobs a pasted crontab would create.
// It writes nothing: each job is created through the normal create route.
func (rt *Router) handlePreviewCrontabImport(w http.ResponseWriter, r *http.Request) {
	// ref: 372f2f4790fc
	name := r.PathValue("name")
	if !rt.requireJobApp(w, r, name, "preview crontab import") || !rt.requireJobExecAccess(w, r, name) {
		return
	}
	maxBytes := int64(rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyScheduledTasksImportMaxBytes))
	req, ok := decodeJSON[crontabPreviewRequest](w, r, maxBytes, decodeTooLarge())
	if !ok {
		return
	}
	maxLines := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyScheduledTasksImportMaxLines)
	if strings.Count(strings.TrimRight(req.Crontab, "\n"), "\n") >= maxLines {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("the crontab has more than %d lines (%s)", maxLines, runtimesettings.KeyScheduledTasksImportMaxLines))
		return
	}
	loc, err := time.LoadLocation(orUTC(req.Timezone))
	if err != nil || req.Timezone == "Local" {
		writeError(w, http.StatusBadRequest, "timezone is not a known IANA time zone")
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: preview crontab import: load app failed", err, slog.String("name", name))
		return
	}
	existing, err := rt.scheduledTasks.ListScheduledTasksForService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: preview crontab import: list jobs failed", err, slog.String("name", name))
		return
	}

	opts := cronimport.Options{Timezone: req.Timezone, Location: loc, Now: time.Now()}
	for _, v := range svc.Volumes {
		opts.Mounts = append(opts.Mounts, v.ContainerPath)
	}
	for i := range existing {
		opts.Existing = append(opts.Existing, existing[i].Name)
	}
	parsed := cronimport.Parse(req.Crontab, req.System)
	jobs, skipped := cronimport.Plan(parsed, opts)

	out := crontabPreviewResponse{Timezone: loc.String(), Jobs: jobs, Skipped: []crontabPreviewSkip{}, EnvNames: append([]string{}, parsed.Envs...)}
	for _, s := range skipped {
		out.Skipped = append(out.Skipped, crontabPreviewSkip{Line: s.Line, Code: s.Code, Ref: s.Ref})
	}
	writeJSON(w, http.StatusOK, out)
}
