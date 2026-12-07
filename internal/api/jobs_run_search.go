package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const auditActionJobRerun = "jobs.run.rerun"

// runSearchScanMax is the store's list cap, so a text or date search looks at
// the newest runs only and never walks the whole history.
const runSearchScanMax = 500

// parseRunTime reads an RFC3339 time, a YYYY-MM-DD date, or an age such as 90m, 12h or 7d.
func parseRunTime(raw string, now time.Time) (time.Time, error) {
	// ref: d52c06d47f7d
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t, nil
	}
	if n := len(raw); n > 1 && raw[n-1] == 'd' {
		if days, err := strconv.Atoi(raw[:n-1]); err == nil && days >= 0 {
			return now.Add(-time.Duration(days) * 24 * time.Hour), nil
		}
	}
	if d, err := time.ParseDuration(raw); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("invalid time %q: use RFC3339, YYYY-MM-DD or an age like 7d", raw)
}

// runSearch holds the optional text and date filters of a run listing.
type runSearch struct {
	grep         string
	since, until time.Time
}

func (s runSearch) active() bool { return s.grep != "" || !s.since.IsZero() || !s.until.IsZero() }

func parseRunSearch(r *http.Request) (runSearch, error) {
	q := r.URL.Query()
	s := runSearch{grep: q.Get("grep")}
	now := time.Now().UTC()
	var err error
	if v := q.Get("since"); v != "" {
		if s.since, err = parseRunTime(v, now); err != nil {
			return s, err
		}
	}
	if v := q.Get("until"); v != "" {
		if s.until, err = parseRunTime(v, now); err != nil {
			return s, err
		}
	}
	return s, nil
}

// searchRuns applies the date range, then a case-insensitive scan of the
// stored output of the remaining runs, newest first, up to limit hits.
func (rt *Router) searchRuns(ctx context.Context, runs []store.ScheduledTaskRun, s runSearch, limit int) []store.ScheduledTaskRun {
	needle := strings.ToLower(s.grep)
	out := make([]store.ScheduledTaskRun, 0, len(runs))
	for _, run := range runs {
		if (!s.since.IsZero() && run.StartedAt.Before(s.since)) || (!s.until.IsZero() && run.StartedAt.After(s.until)) {
			continue
		}
		if needle != "" {
			full, err := rt.scheduledTasks.GetScheduledTaskRun(ctx, run.ID)
			if err != nil || !strings.Contains(strings.ToLower(full.Output), needle) {
				continue
			}
		}
		out = append(out, run)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

type rerunRequest struct {
	Command []string          `json:"command,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type rerunCaptureWriter struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (c *rerunCaptureWriter) Header() http.Header { return c.header }
func (c *rerunCaptureWriter) WriteHeader(code int) {
	if c.code == 0 {
		c.code = code
	}
}
func (c *rerunCaptureWriter) Write(b []byte) (int, error) { return c.body.Write(b) }

// handleRerunScheduledTaskRun serves POST .../jobs/{id}/runs/{run}/rerun: one
// new one-off run of the past run's command with optional changes. The job
// definition is never modified.
func (rt *Router) handleRerunScheduledTaskRun(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !rt.requireJobApp(w, r, name, "rerun job run") {
		return
	}
	task, ok := rt.loadJobForRuns(w, r, name, r.PathValue("id"), "rerun job run")
	if !ok || !rt.requireJobExecAccess(w, r, name) {
		return
	}
	run, err := rt.scheduledTasks.GetScheduledTaskRun(r.Context(), r.PathValue("run"))
	if err != nil || run.TaskID != task.ID {
		writeError(w, http.StatusNotFound, "job run not found")
		return
	}
	var req rerunRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.Env) > 0 {
		writeError(w, http.StatusBadRequest, "env overrides are not supported yet")
		return
	}
	command := task.Command
	if len(req.Command) > 0 {
		command = req.Command
	}
	if len(command) == 0 {
		writeError(w, http.StatusBadRequest, "this job has no command to re-run")
		return
	}
	argv := command
	body, err := json.Marshal(oneShotRequest{App: name, Command: argv, TimeoutSeconds: task.TimeoutSeconds})
	if err != nil {
		rt.internalError(w, "api: rerun job run: encode failed", err)
		return
	}
	inner := r.Clone(r.Context())
	inner.Body = io.NopCloser(bytes.NewReader(body))
	cw := &rerunCaptureWriter{header: http.Header{}}
	rt.handleStartOneShotJob(cw, inner)
	if cw.code == http.StatusAccepted {
		var started oneShotResponse
		_ = json.Unmarshal(cw.body.Bytes(), &started)
		rt.auditJobRerun(r, name, started.ID, run.ID, task.Command, req.Command)
	}
	for k, v := range cw.header {
		w.Header()[k] = v
	}
	if cw.code == 0 {
		cw.code = http.StatusOK
	}
	w.WriteHeader(cw.code)
	_, _ = w.Write(cw.body.Bytes())
}

// auditJobRerun records the redacted command diff of a re-run.
func (rt *Router) auditJobRerun(r *http.Request, app, jobID, runID string, orig, changed []string) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: rerun audit id failed", slog.String("error", err.Error()))
		return
	}
	detail := fmt.Sprintf("app=%s job=%s rerun_of=%s", app, jobID, runID)
	if len(changed) > 0 {
		detail += " command_from=" + redactRunArgv(orig) + " command_to=" + redactRunArgv(changed)
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: http.MethodPost, Path: r.URL.Path, StatusCode: http.StatusAccepted,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: auditActionJobRerun, Detail: detail,
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: rerun audit save failed", slog.String("error", err.Error()), slog.String("app", app))
	}
}
