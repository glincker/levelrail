package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// logDrainResenders holds each router's resender.
var logDrainResenders sync.Map

// SetLogDrainResend enables sending missed log lines again. Call before serving.
func (rt *Router) SetLogDrainResend(r *telemetry.DrainResender) { logDrainResenders.Store(rt, r) }

func (rt *Router) logDrainResender(w http.ResponseWriter) (*telemetry.DrainResender, bool) {
	// ref: 805f59c15be3
	v, ok := logDrainResenders.Load(rt)
	if !ok {
		writeError(w, http.StatusNotImplemented, "log drains are not running on this control plane")
		return nil, false
	}
	r, ok := v.(*telemetry.DrainResender)
	return r, ok
}

type logHole struct {
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
	Lines int64     `json:"lines"`
}

// logResendPlan is what a resend would do. Lines counts stored lines, not every line that was written.
type logResendPlan struct {
	AppName string     `json:"app_name"`
	Type    string     `json:"type"`
	Host    string     `json:"host"`
	Holes   []logHole  `json:"holes"`
	Lines   int64      `json:"lines"`
	First   *time.Time `json:"first,omitempty"`
	Last    *time.Time `json:"last,omitempty"`
	// Expired is true when part of the range is older than the log retention and cannot be sent.
	Expired  bool   `json:"expired,omitempty"`
	MaxLines int    `json:"max_lines"`
	PlanID   string `json:"plan_id"`
}

type logResendStatus struct {
	State       string     `json:"state"`
	Sent        int64      `json:"sent"`
	Total       int64      `json:"total"`
	Error       string     `json:"error,omitempty"`
	ResumeSince *time.Time `json:"resume_since,omitempty"`
	Until       *time.Time `json:"until,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// startLogResendRequest takes no destination: lines only ever go to the saved drain.
type startLogResendRequest struct {
	Since  *time.Time `json:"since,omitempty"`
	Until  *time.Time `json:"until,omitempty"`
	DryRun bool       `json:"dry_run,omitempty"`
	PlanID string     `json:"plan_id,omitempty"`
}

const logResendIdle = "idle"

func toLogResendStatus(s telemetry.ResendStatus) logResendStatus {
	return logResendStatus{
		State: s.State, Sent: s.Sent, Total: s.Total, Error: s.Error,
		ResumeSince: optionalTime(s.ResumeSince), Until: optionalTime(s.Until),
		StartedAt: optionalTime(s.StartedAt), FinishedAt: optionalTime(s.FinishedAt),
	}
}

func (rt *Router) logResendMaxLines(ctx context.Context) int {
	return rt.runtimeSettings.Int(ctx, runtimesettings.KeyLogDrainResendMaxLines)
}

var errLogResendNoAge = errors.New("the app's creation time is unknown")

// logResendWindow is what may be sent now: nothing past the retention, or from before this app existed.
type logResendWindow struct {
	cutoff, floor time.Time
}

func (rt *Router) logResendWindow(ctx context.Context, app string) (logResendWindow, error) {
	created, err := rt.logResendSince(ctx, app)
	if err != nil {
		return logResendWindow{}, err
	}
	w := logResendWindow{cutoff: time.Now().Add(-rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLogsRetention))}
	w.floor = w.cutoff
	if created.After(w.floor) {
		w.floor = created
	}
	return w, nil
}

// logResendSince is the time from which stored lines of this name belong to this service. An app group can be
// far older than a service added to it, so the service's oldest deploy attempt bounds it too; a delete drops
// attempts, so none are left from an earlier service of the name.
func (rt *Router) logResendSince(ctx context.Context, app string) (time.Time, error) {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return time.Time{}, err
	}
	var group time.Time
	if svc.AppID != "" {
		if group, err = (rotationBackend{rt}).AppCreatedAt(ctx, app); err != nil {
			return time.Time{}, err
		}
		if group.IsZero() {
			return time.Time{}, errLogResendNoAge
		}
		if svc.AppID == app {
			return group, nil
		}
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return time.Time{}, err
	}
	var oldest time.Time
	for _, a := range attempts {
		if oldest.IsZero() || a.StartedAt.Before(oldest) {
			oldest = a.StartedAt
		}
	}
	if oldest.IsZero() {
		return time.Time{}, errLogResendNoAge
	}
	if group.After(oldest) {
		return group, nil
	}
	return oldest, nil
}

// clipLogSpans keeps each span inside [floor, now], then sorts and merges them so no line counts twice.
func clipLogSpans(spans []telemetry.LogSpan, floor, now time.Time) []telemetry.LogSpan {
	slices.SortFunc(spans, func(a, b telemetry.LogSpan) int { return a.From.Compare(b.From) })
	var out []telemetry.LogSpan
	for _, s := range spans {
		if s.From.Before(floor) {
			s.From = floor
		}
		if s.To.After(now) {
			s.To = now
		}
		if s.To.Before(s.From) {
			continue
		}
		if n := len(out); n > 0 && !s.From.After(out[n-1].To) {
			if s.To.After(out[n-1].To) {
				out[n-1].To = s.To
			}
			continue
		}
		out = append(out, s)
	}
	return out
}

// logResendPlanFor plans the asked range, or else the recorded holes. The host is blank where GET log-drain
// would mask the whole target.
func (rt *Router) logResendPlanFor(r *http.Request, resender *telemetry.DrainResender, app string, since, until *time.Time) (logResendPlan, error) {
	ctx := r.Context()
	dest, err := resender.Destination(ctx, app)
	if err != nil {
		return logResendPlan{}, err
	}
	window, err := rt.logResendWindow(ctx, app)
	if err != nil {
		return logResendPlan{}, err
	}
	host := dest.Host
	if !dest.Web && !rt.callerHasAbility(r, AbilityReadSensitive) {
		host = ""
	}
	plan := logResendPlan{AppName: app, Type: string(dest.Type), Host: host, Holes: []logHole{}, MaxLines: rt.logResendMaxLines(ctx)}
	var asked []telemetry.LogSpan
	for _, g := range resender.Gaps(app, dest.Incarnation, window.cutoff) {
		plan.Holes = append(plan.Holes, logHole{From: g.From, To: g.To, Lines: g.Lines})
		if since == nil {
			asked = append(asked, telemetry.LogSpan{From: g.From, To: g.To})
			plan.Expired = plan.Expired || g.Expired
		}
	}
	if since != nil && until != nil {
		asked = []telemetry.LogSpan{{From: *since, To: *until}}
		plan.Expired = since.Before(window.cutoff)
	}
	spans := clipLogSpans(asked, window.floor, time.Now())
	for _, s := range spans {
		n, first, last, err := resender.Count(ctx, app, s)
		if err != nil {
			return logResendPlan{}, err
		}
		if n == 0 {
			continue
		}
		plan.Lines += n
		if plan.First == nil || first.Before(*plan.First) {
			plan.First = &first
		}
		if plan.Last == nil || last.After(*plan.Last) {
			plan.Last = &last
		}
	}
	if plan.Lines > 0 {
		plan.PlanID = resender.PlanID(dest, spans, plan.Lines)
	}
	return plan, nil
}

func (rt *Router) writeLogResendError(w http.ResponseWriter, app string, err error) {
	switch {
	case errors.Is(err, telemetry.ErrResendNoDrain):
		writeError(w, http.StatusNotFound, "no enabled log drain for this app")
	case errors.Is(err, telemetry.ErrResendRunning):
		writeError(w, http.StatusConflict, "a resend is already running for this app")
	case errors.Is(err, telemetry.ErrResendChanged):
		writeError(w, http.StatusConflict, "the log drain or the lines changed since the plan, look at the plan again")
	case errors.Is(err, telemetry.ErrResendNothing):
		writeError(w, http.StatusConflict, "no stored lines to send in this range")
	case errors.Is(err, errLogResendNoAge):
		writeError(w, http.StatusConflict, "it is not known since when this app exists, so its stored lines cannot be sent; deploy it once, then lines from that deploy on can be")
	default:
		rt.internalError(w, "api: log drain resend failed", err, slog.String("name", app))
	}
}

// handleGetMissedLogs returns the time ranges in which the log drain lost logs.
// Route: GET /api/v1/apps/{name}/log-drain/missed.
func (rt *Router) handleGetMissedLogs(w http.ResponseWriter, r *http.Request) {
	resender, ok := rt.logDrainResender(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	plan, err := rt.logResendPlanFor(r, resender, name, nil, nil)
	if err != nil {
		rt.writeLogResendError(w, name, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// logResendIncarnation names the current life of the app, so an earlier app's run is never shown.
func (rt *Router) logResendIncarnation(w http.ResponseWriter, r *http.Request, app string) (string, bool) {
	svc, err := rt.apps.GetDesiredService(r.Context(), app)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return "", false
	}
	if err != nil {
		rt.internalError(w, "api: log drain resend: get app", err, slog.String("name", app))
		return "", false
	}
	return svc.Incarnation, true
}

// handleGetLogResend returns the running or last resend of an app's stored logs.
// Route: GET /api/v1/apps/{name}/log-drain/resend.
func (rt *Router) handleGetLogResend(w http.ResponseWriter, r *http.Request) {
	resender, ok := rt.logDrainResender(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	incarnation, ok := rt.logResendIncarnation(w, r, name)
	if !ok {
		return
	}
	status, found := resender.Status(name, incarnation)
	if !found {
		status.State = logResendIdle
	}
	writeJSON(w, http.StatusOK, toLogResendStatus(status))
}

// refuseAgentResend keeps agent tokens from sending stored logs out.
func (rt *Router) refuseAgentResend(w http.ResponseWriter, r *http.Request) bool {
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		rt.internalError(w, "api: log drain resend: resolve caller", err)
		return true
	}
	if agentNameFrom(r.Context()) != "" || rt.callerIsAgent(r) || isAgentToken(rec) {
		writeError(w, http.StatusForbidden, "sending logs again is not available to agent tokens, a person must start it")
		return true
	}
	return false
}

// logResendAllowed reads the caller and the app's lock again, since a run outlives its request.
func (rt *Router) logResendAllowed(r *http.Request, app string) func(context.Context) error {
	probe := r.Clone(context.WithoutCancel(r.Context()))
	return func(ctx context.Context) error {
		fresh := authMemoBypass(withoutProjectAccessMemo(ctx))
		if !rt.stillAuthorized(fresh, probe.WithContext(fresh), AbilityWriteSensitive, "app:"+app) {
			return errors.New("the person who started this may no longer do it, so nothing more is sent")
		}
		if rt.appLockError(ctx, app) != nil {
			return errors.New("the app is protected, so nothing more is sent")
		}
		return nil
	}
}

const logResendFinishedAction = "app.log_drain.resend_finished"

// logResendDone records how a run ended, under the person who started it.
func (rt *Router) logResendDone(r *http.Request, app string) func(telemetry.ResendStatus) {
	req := r.Clone(context.WithoutCancel(r.Context()))
	actor := rt.accessActor(r)
	return func(s telemetry.ResendStatus) {
		result, code := s.State, http.StatusOK
		switch {
		case s.Revoked:
			result, code = "access_revoked", http.StatusForbidden
		case s.State == telemetry.ResendFailed:
			code = http.StatusBadGateway
		}
		detail, err := json.Marshal(map[string]string{
			"app": app, "result": result, "lines": strconv.FormatInt(s.Sent, 10), "total": strconv.FormatInt(s.Total, 10),
		})
		if err != nil {
			rt.logger.Warn("api: log drain resend audit detail", slog.String("error", err.Error()))
			return
		}
		rt.recordAuditDetail(req.Context(), req, AbilityWriteSensitive, actor.kind, actor.id, actor.name, code, "", logResendFinishedAction, string(detail))
	}
}

// handleStartLogResend sends the stored logs of a time range to the app's log drain again.
// Route: POST /api/v1/apps/{name}/log-drain/resend.
func (rt *Router) handleStartLogResend(w http.ResponseWriter, r *http.Request) {
	resender, ok := rt.logDrainResender(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	var req startLogResendRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if (req.Since == nil) != (req.Until == nil) || (req.Since != nil && !req.Since.Before(*req.Until)) {
		writeError(w, http.StatusBadRequest, "give both since and until, with since before until, or neither")
		return
	}
	if req.Since != nil && (!validLogTime(*req.Since) || !validLogTime(*req.Until)) {
		writeError(w, http.StatusBadRequest, "since and until must be between the years 1970 and 2200")
		return
	}
	if req.DryRun {
		plan, err := rt.logResendPlanFor(r, resender, name, req.Since, req.Until)
		if err != nil {
			rt.writeLogResendError(w, name, err)
			return
		}
		writeJSON(w, http.StatusOK, plan)
		return
	}
	if rt.refuseAgentResend(w, r) || rt.refuseIfProtected(w, r, name) {
		return
	}
	window, err := rt.logResendWindow(r.Context(), name)
	if err != nil {
		rt.writeLogResendError(w, name, err)
		return
	}
	maxLines := rt.logResendMaxLines(r.Context())
	// The range comes from the plan id, so a start sends what was shown.
	status, err := resender.Start(r.Context(), telemetry.ResendRequest{
		App: name, PlanID: req.PlanID, Floor: window.floor, MaxLines: maxLines,
		Pause:   rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyLogDrainResendPause),
		Allowed: rt.logResendAllowed(r, name),
		Done:    rt.logResendDone(r, name),
	})
	if err != nil {
		rt.writeLogResendError(w, name, err)
		return
	}
	setAuditDetail(w, map[string]string{
		"app": name, "since": status.Since.Format(time.RFC3339), "until": status.Until.Format(time.RFC3339),
		"lines": strconv.FormatInt(min(status.Total, int64(maxLines)), 10),
	})
	writeJSON(w, http.StatusAccepted, toLogResendStatus(status))
}

// validLogTime keeps a time inside what nanoseconds since 1970 can hold.
func validLogTime(t time.Time) bool { return t.Year() >= 1970 && t.Year() <= 2200 }

// handleStopLogResend stops a running resend; logs already sent stay sent.
// Route: DELETE /api/v1/apps/{name}/log-drain/resend.
func (rt *Router) handleStopLogResend(w http.ResponseWriter, r *http.Request) {
	resender, ok := rt.logDrainResender(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	incarnation, ok := rt.logResendIncarnation(w, r, name)
	if !ok {
		return
	}
	status, running := resender.Stop(name, incarnation)
	if !running {
		writeError(w, http.StatusNotFound, "no resend is running for this app")
		return
	}
	setAuditDetail(w, map[string]string{"app": name, "lines": strconv.FormatInt(status.Sent, 10)})
	writeJSON(w, http.StatusOK, toLogResendStatus(status))
}
