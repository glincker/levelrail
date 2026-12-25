package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/jobhealth"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	jobPlanKeyPurpose = "job-health-plan"
	jobUpdatePattern  = "PUT /api/v1/apps/{name}/jobs/{id}"
	jobRunPattern     = "POST /api/v1/apps/{name}/jobs/{id}/run"
	// jobRunPollStep is how often a just started run is re-read while it is confirmed.
	jobRunPollStep = 50 * time.Millisecond
)

// Results of one applied job.
const (
	jobTuneApplied    = "applied"
	jobTuneWouldApply = "would_apply"
	jobTuneChanged    = "changed"
	jobTuneRefused    = "refused"
	jobTuneNotFound   = "not_found"
	jobTuneInvalid    = "invalid"
	jobTuneFailed     = "failed"
)

type jobTuneItem struct {
	App      string `json:"app"`
	JobID    string `json:"job_id"`
	Field    string `json:"field"`
	From     string `json:"from"`
	To       string `json:"to"`
	PlanHash string `json:"plan_hash"`
}

type jobTuneRequest struct {
	Items []jobTuneItem `json:"items"`
	// Run starts each changed job once. It is off unless asked for, since a run can send mail or charge money.
	Run    bool `json:"run,omitempty"`
	DryRun bool `json:"dry_run,omitempty"`
}

type jobTuneResult struct {
	App     string `json:"app"`
	JobID   string `json:"job_id"`
	Field   string `json:"field"`
	From    string `json:"from"`
	To      string `json:"to"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	// UndoHash authorizes putting From back while To is still the stored value.
	UndoHash   string `json:"undo_hash,omitempty"`
	RunStarted bool   `json:"run_started,omitempty"`
}

type jobTuneResponse struct {
	DryRun  bool            `json:"dry_run,omitempty"`
	Applied int             `json:"applied"`
	Results []jobTuneResult `json:"results"`
}

// fallbackJobPlanKey serves a control plane without a master key; plans then expire on restart.
var fallbackJobPlanKey = sync.OnceValue(func() []byte {
	key := make([]byte, sha256.Size)
	_, _ = rand.Read(key)
	return key
})

func (rt *Router) jobPlanMAC(parts ...string) string {
	// ref: d651ba87e486
	var key []byte
	if d, ok := rt.secrets.(interface{ DeriveKey(string) []byte }); ok {
		key = d.DeriveKey(jobPlanKeyPurpose)
	}
	if len(key) == 0 {
		key = fallbackJobPlanKey()
	}
	raw, _ := json.Marshal(parts) // a string slice always encodes
	h := hmac.New(sha256.New, key)
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}

// jobPlanHash covers the whole configuration, so any edit since the plan skips the job.
func (rt *Router) jobPlanHash(t store.ScheduledTask, c jobHealthChange) string {
	config, _ := json.Marshal([]any{t.Command, t.Name, t.Mode, t.Schedule, t.Timezone, t.Enabled, t.ConcurrencyPolicy,
		t.TimeoutSeconds, t.MaxRetries, t.RetryBackoffSeconds, t.CatchUp, t.CatchUpLookbackSeconds,
		t.CPULimitMillis, t.MemoryLimitMB, t.WarnAfterSeconds}) // plain values always encode
	return rt.jobPlanMAC("plan", t.ServiceName, t.ID, c.Field, c.From, c.To, string(config))
}

func (rt *Router) jobUndoHash(app, id, field, from, to string) string {
	return rt.jobPlanMAC("undo", app, id, field, from, to)
}

func jobFieldValue(t store.ScheduledTask, field string) (string, bool) {
	switch field {
	case jobhealth.FieldTimeout:
		return strconv.Itoa(t.TimeoutSeconds), true
	case jobhealth.FieldConcurrency:
		return t.ConcurrencyPolicy, true
	case jobhealth.FieldMemory:
		return strconv.Itoa(t.MemoryLimitMB), true
	case jobhealth.FieldWarnAfter:
		return strconv.Itoa(t.WarnAfterSeconds), true
	}
	return "", false
}

// handleApplyJobHealth serves POST /api/v1/jobs/health/apply. Each job goes through the single job
// routes as the same caller, so their rights, agent rules and audit apply per job.
func (rt *Router) handleApplyJobHealth(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[jobTuneRequest](w, r, 1<<20)
	if !ok {
		return
	}
	if len(req.Items) == 0 {
		writeError(w, http.StatusBadRequest, "name at least one job to change")
		return
	}
	if limit := rt.bulkLimit(r.Context(), runtimesettings.KeyBulkMaxApps); len(req.Items) > limit {
		writeError(w, http.StatusBadRequest, "too many jobs, at most "+strconv.Itoa(limit))
		return
	}
	if rt.scheduledTasks == nil {
		writeError(w, http.StatusNotImplemented, "scheduled jobs are not configured on this control plane")
		return
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		rt.internalError(w, "api: apply job health: resolve caller", err)
		return
	}
	out := jobTuneResponse{DryRun: req.DryRun, Results: make([]jobTuneResult, 0, len(req.Items))}
	for _, it := range req.Items {
		res := rt.tuneJob(r, actor, it, req)
		if res.Status == jobTuneApplied {
			out.Applied++
		}
		out.Results = append(out.Results, res)
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) tuneJob(r *http.Request, actor sleepActor, it jobTuneItem, req jobTuneRequest) jobTuneResult {
	ctx := r.Context()
	res := jobTuneResult{App: it.App, JobID: it.JobID, Field: it.Field, From: it.From, To: it.To}
	done := func(status, msg string) jobTuneResult {
		res.Status, res.Message = status, msg
		return res
	}
	gate := sleepBulkItem{Kind: bulkKindApp, Name: it.App}
	allowed, err := rt.authorizeItemRoute(ctx, actor, AbilityRoot, jobUpdatePattern, &gate)
	if err != nil {
		rt.logger.Error("api: apply job health: access check", slog.String("error", err.Error()), slog.String("name", it.App))
		return done(jobTuneFailed, "access check failed, nothing changed")
	}
	if !allowed {
		if gate.Status == bulkNotFound {
			return done(jobTuneNotFound, "job not found")
		}
		return done(jobTuneRefused, gate.Reasons[0].Detail)
	}
	defer lockAppName(it.App)()
	task, err := rt.scheduledTasks.GetScheduledTask(ctx, it.JobID)
	if errors.Is(err, store.ErrScheduledTaskNotFound) || (err == nil && (task.ServiceName != it.App || isOneShotTask(task))) {
		return done(jobTuneNotFound, "job not found")
	}
	if err != nil {
		rt.logger.Error("api: apply job health: load job", slog.String("error", err.Error()), slog.String("id", it.JobID))
		return done(jobTuneFailed, "loading the job failed, nothing changed")
	}
	current, known := jobFieldValue(task, it.Field)
	if !known {
		return done(jobTuneInvalid, "this field cannot be changed here")
	}
	change := jobHealthChange{Field: it.Field, From: it.From, To: it.To}
	signed := hmac.Equal([]byte(it.PlanHash), []byte(rt.jobPlanHash(task, change))) ||
		hmac.Equal([]byte(it.PlanHash), []byte(rt.jobUndoHash(it.App, it.JobID, it.Field, it.From, it.To)))
	if current != it.From || !signed {
		return done(jobTuneChanged, "the job changed since the plan, so it was left as it is")
	}
	if task.Source == store.ScheduledTaskSourceSpec {
		return done(jobTuneRefused, "this job is declared in app.yaml; change it there")
	}
	if why := rt.appProtectedReason(ctx, it.App); why != "" {
		return done(jobTuneRefused, why)
	}
	svc, err := rt.apps.GetDesiredService(ctx, it.App)
	if err != nil {
		return done(jobTuneFailed, "loading the app failed, nothing changed")
	}
	if !svc.ExecEnabled {
		return done(jobTuneRefused, "console exec is disabled for this app, so its jobs cannot be changed")
	}
	if req.DryRun {
		return done(jobTuneWouldApply, "")
	}
	var value any = it.To
	if it.Field != jobhealth.FieldConcurrency {
		n, err := strconv.Atoi(it.To)
		if err != nil {
			return done(jobTuneInvalid, "the new value must be a number")
		}
		value = n
	}
	path := "/api/v1/apps/" + it.App + "/jobs/" + it.JobID
	update := rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleUpdateScheduledTask)
	if _, msg := replayJobRoute(ctx, r, update, jobUpdatePattern, path, it, map[string]any{it.Field: value}); msg != "" {
		// The route can fail after the value was stored, and that change still needs its undo.
		saved, err := rt.scheduledTasks.GetScheduledTask(context.WithoutCancel(ctx), it.JobID)
		if now, _ := jobFieldValue(saved, it.Field); err != nil || now != it.To {
			return done(jobTuneRefused, msg)
		}
		res.UndoHash = rt.jobUndoHash(it.App, it.JobID, it.Field, it.To, it.From)
		return done(jobTuneApplied, "saved, but the request then failed: "+msg)
	}
	res.UndoHash = rt.jobUndoHash(it.App, it.JobID, it.Field, it.To, it.From)
	res.Status = jobTuneApplied
	if req.Run {
		if why := rt.startTunedJob(r, task, path, it); why != "" {
			res.Message = "changed, not started: " + why
		} else {
			res.RunStarted = true
		}
	}
	return res
}

// startTunedJob runs the job once through the run route. It answers why no run started, empty when one did.
func (rt *Router) startTunedJob(r *http.Request, task store.ScheduledTask, path string, it jobTuneItem) string {
	ctx := r.Context()
	running, err := rt.scheduledTasks.ListScheduledTaskRuns(ctx, store.ScheduledTaskRunFilter{
		ServiceName: task.ServiceName, TaskID: task.ID, Status: store.ScheduledTaskStatusRunning, Limit: 1})
	if err != nil {
		return "whether a run is in progress could not be read"
	}
	if len(running) > 0 {
		return "a run is in progress"
	}
	if b, ok := rt.scheduledTaskRunner.(interface {
		Busy(store.ScheduledTask) string
	}); ok {
		if why := b.Busy(task); why != "" {
			return why
		}
	}
	run := rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleRunScheduledTaskNow)
	body, msg := replayJobRoute(ctx, r, run, jobRunPattern, path+"/run", it, nil)
	if msg != "" {
		return msg
	}
	var started struct {
		RunID string `json:"run_id"`
	}
	if json.Unmarshal(body, &started) != nil || started.RunID == "" {
		return ""
	}
	return rt.jobRunSkipped(ctx, started.RunID)
}

// jobRunSkipped watches a new run briefly: a skip is recorded right away, anything still running did start.
func (rt *Router) jobRunSkipped(ctx context.Context, runID string) string {
	wait := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyJobHealthRunConfirmMillis)) * time.Millisecond
	deadline := time.Now().Add(wait)
	for {
		run, err := rt.scheduledTasks.GetScheduledTaskRun(ctx, runID)
		if err == nil && run.Status == store.ScheduledTaskStatusSkippedConcurrency {
			return run.Message
		}
		if (err == nil && run.Status != store.ScheduledTaskStatusRunning) || !time.Now().Before(deadline) {
			return ""
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(jobRunPollStep):
		}
	}
}

// replayJobRoute sends one request through a single job route with the caller's own credentials.
// It answers with the response body and the refusal text, empty on success.
func replayJobRoute(ctx context.Context, r *http.Request, h http.HandlerFunc, pattern, path string, it jobTuneItem, body map[string]any) ([]byte, string) {
	var raw []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, "could not encode the value"
		}
		raw = encoded
	}
	req := r.Clone(ctx)
	req.Method, req.Pattern = http.MethodPost, pattern
	if body != nil {
		req.Method = http.MethodPut
	}
	req.URL = &url.URL{Path: path}
	req.Body, req.ContentLength = io.NopCloser(bytes.NewReader(raw)), int64(len(raw))
	req.SetPathValue("name", it.App)
	req.SetPathValue("id", it.JobID)
	rec := httptest.NewRecorder()
	h(rec, req)
	// A 202 from the update route is a change waiting for approval, not a change made.
	if rec.Code == http.StatusOK || (body == nil && rec.Code == http.StatusAccepted) {
		return rec.Body.Bytes(), ""
	}
	return nil, responseErrorMessage(rec, "refused with status "+strconv.Itoa(rec.Code))
}
