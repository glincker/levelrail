package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	codeDrillRunning          = "drill_running"
	codeDrillRunningElsewhere = "drill_running_elsewhere"
	codeDrillNothingToProve   = "nothing_to_prove"
	codeDrillNotRunning       = "drill_not_running"

	drillListDefault = 20

	kindProjectDrillFailed  = "project_drill_failed"
	kindProjectDrillOverdue = "project_drill_overdue"
	kindProjectDrillStopped = "project_drill_schedule_stopped"
)

type drillPlanItem struct {
	Kind            string  `json:"kind"`
	Name            string  `json:"name"`
	Method          *string `json:"method"`
	WillProve       bool    `json:"will_prove"`
	ReasonCode      string  `json:"reason_code,omitempty"`
	BackupAt        *string `json:"backup_at"`
	ExpectedSeconds *int64  `json:"expected_seconds"`
	// Database is the linked database an app is proven from, only for callers who may see it.
	Database string `json:"database,omitempty"`
}

type drillPlanResponse struct {
	Items           []drillPlanItem `json:"items"`
	DiskNeededBytes *int64          `json:"disk_needed_bytes"`
	CanStart        bool            `json:"can_start"`
	BlockedReason   string          `json:"blocked_reason,omitempty"`
}

type drillSummary struct {
	ID              string  `json:"id"`
	Status          string  `json:"status"`
	Trigger         string  `json:"trigger"`
	StartedBy       string  `json:"started_by"`
	StartedAt       string  `json:"started_at"`
	FinishedAt      *string `json:"finished_at"`
	Proven          int     `json:"proven"`
	Failed          int     `json:"failed"`
	NotProven       int     `json:"not_proven"`
	MeasuredSeconds *int64  `json:"measured_seconds"`
	DataAgeSeconds  *int64  `json:"data_age_seconds"`
}

type drillDetailItem struct {
	Kind           string  `json:"kind"`
	Name           string  `json:"name"`
	Method         *string `json:"method"`
	State          string  `json:"state"`
	ReasonCode     string  `json:"reason_code,omitempty"`
	RunID          string  `json:"run_id,omitempty"`
	RestoreSeconds *int64  `json:"restore_seconds"`
	StartSeconds   *int64  `json:"start_seconds"`
	BackupAt       *string `json:"backup_at"`
}

type drillDetail struct {
	drillSummary
	Items []drillDetailItem `json:"items"`
}

type drillScheduleBody struct {
	Every      string  `json:"every"`
	EveryHours int     `json:"every_hours"`
	NextDueAt  *string `json:"next_due_at"`
	LastError  string  `json:"last_error,omitempty"`
}

type drillListResponse struct {
	Items    []drillSummary     `json:"items"`
	Schedule *drillScheduleBody `json:"schedule"`
}

func secondsOf(ms *int64) *int64 {
	// ref: 54373749fd65
	if ms == nil {
		return nil
	}
	s := (*ms + 500) / 1000
	return &s
}

// summarizeDrill counts the items of a drill the caller can see. Times stay null until something was measured.
func summarizeDrill(d store.ProjectDrill, seen func(kind, name string) bool, now time.Time) drillSummary {
	s := drillSummary{ID: d.ID, Status: d.Status, Trigger: d.Trigger, StartedBy: d.StartedBy, StartedAt: d.StartedAt, FinishedAt: strOrNil(d.FinishedAt)}
	if at, err := time.Parse(time.RFC3339, d.FinishedAt); err == nil {
		now = at
	}
	var total int64
	measured := false
	var oldest time.Time
	for _, it := range d.Items {
		if !seen(it.Kind, it.Name) {
			continue
		}
		switch it.State {
		case store.DrillItemProven:
			s.Proven++
			if at, err := time.Parse(time.RFC3339, it.BackupAt); err == nil && (oldest.IsZero() || at.Before(oldest)) {
				oldest = at
			}
		case store.DrillItemFailed:
			s.Failed++
		case store.DrillItemNotProven:
			s.NotProven++
		}
		if it.State == store.DrillItemProven || it.State == store.DrillItemFailed {
			for _, ms := range []*int64{it.RestoreMS, it.StartMS} {
				if ms != nil {
					total, measured = total+*ms, true
				}
			}
		}
	}
	if measured {
		s.MeasuredSeconds = secondsOf(&total)
	}
	if !oldest.IsZero() {
		age := max(int64(now.Sub(oldest)/time.Second), 0)
		s.DataAgeSeconds = &age
	}
	return s
}

// drillSeen says which items the caller may be told about.
func (rt *Router) drillSeen(r *http.Request) (func(kind, name string) bool, error) {
	canApp, _, err := rt.callerAppVisibility(r)
	if err != nil {
		return nil, err
	}
	canDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	return func(kind, name string) bool {
		switch kind {
		case drillKindDatabase:
			return canDB(name)
		case drillKindVolume:
			name, _, _ = strings.Cut(name, "/")
		}
		return canApp(name)
	}, nil
}

// requestDrillAccess checks one item for this caller with the abilities its own endpoint asks.
func (rt *Router) requestDrillAccess(r *http.Request, agent bool) drillAllowed {
	return func(_ context.Context, it plannedDrillItem) (bool, error) {
		if agent {
			return false, nil
		}
		for _, n := range drillItemNeeds(it) {
			denied, err := rt.firstDeniedRef(r, n.ability, []resourceRef{n.ref})
			if err != nil || denied != nil {
				return false, err
			}
			if n.dbAdmin != "" {
				if allowed, hidden := rt.dbActionVerdict(r, dbauthz.ActionAdmin, n.dbAdmin); !allowed || hidden {
					return false, nil
				}
			}
		}
		return true, nil
	}
}

func (rt *Router) projectDrillStoreOr501(w http.ResponseWriter) (projectDrillStore, bool) {
	ds, ok := rt.databases.(projectDrillStore)
	if !ok || rt.projects == nil {
		writeError(w, http.StatusNotImplemented, "recovery drills are not available on this control plane")
		return nil, false
	}
	return ds, true
}

func (rt *Router) drillProject(w http.ResponseWriter, r *http.Request) (projectDrillStore, string, bool) {
	ds, ok := rt.projectDrillStoreOr501(w)
	if !ok {
		return nil, "", false
	}
	id := r.PathValue("id")
	if _, err := rt.projects.GetProject(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
		} else {
			rt.internalError(w, "api: project drill: load project failed", err)
		}
		return nil, "", false
	}
	return ds, id, true
}

// drillBlocked says why nothing can start now, empty when it can.
func drillBlocked(ctx context.Context, ds projectDrillStore, projectID string) (string, error) {
	running, ok, err := ds.RunningProjectDrill(ctx)
	if err != nil || !ok {
		return "", err
	}
	if running.ProjectID == projectID {
		return codeDrillRunning, nil
	}
	return codeDrillRunningElsewhere, nil
}

// handlePlanProjectDrill previews what a drill would prove and what it cannot.
func (rt *Router) handlePlanProjectDrill(w http.ResponseWriter, r *http.Request) {
	ds, id, ok := rt.drillProject(w, r)
	if !ok {
		return
	}
	plan, err := rt.planProjectDrill(r.Context(), ds, id)
	if err != nil {
		rt.internalError(w, "api: project drill: plan failed", err)
		return
	}
	seen, err := rt.drillSeen(r)
	if err != nil {
		rt.internalError(w, "api: project drill: resolve caller", err)
		return
	}
	history, err := ds.ListProjectDrills(r.Context(), id, rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyProjectDrillKeep))
	if err != nil {
		rt.internalError(w, "api: project drill: read history failed", err)
		return
	}
	allowed := rt.requestDrillAccess(r, rt.callerIsAgentOrLink(r) || agentNameFrom(r.Context()) != "")
	res := drillPlanResponse{Items: []drillPlanItem{}}
	provable, denied := 0, false
	var disk int64
	for _, p := range plan {
		reason := p.Reason
		if p.provable() {
			provable++
			may, err := allowed(r.Context(), p)
			if err != nil {
				rt.internalError(w, "api: project drill: check access", err)
				return
			}
			if !may {
				denied, reason = true, drillNoAccess
			}
		}
		if !seen(p.Kind, p.Name) {
			continue
		}
		item := drillPlanItem{Kind: p.Kind, Name: p.Name, Method: strOrNil(p.Method), WillProve: reason == "", ReasonCode: reason,
			BackupAt: strOrNil(p.backupAt()), ExpectedSeconds: expectedDrillSeconds(history, p)}
		if p.Kind == drillKindApp && p.Database != "" && seen(drillKindDatabase, p.Database) {
			item.Database = p.Database
		}
		if item.WillProve {
			disk = max(disk, int64(float64(p.Backup.SizeBytes)*envFloat(envRehearsalSizeFactor, defaultRehearsalSizeFactor)))
		}
		res.Items = append(res.Items, item)
	}
	if disk > 0 {
		res.DiskNeededBytes = &disk
	}
	res.BlockedReason, err = drillBlocked(r.Context(), ds, id)
	if err != nil {
		rt.internalError(w, "api: project drill: read running failed", err)
		return
	}
	switch {
	case res.BlockedReason != "":
	case provable == 0:
		res.BlockedReason = codeDrillNothingToProve
	case denied:
		res.BlockedReason = drillNoAccess
	}
	res.CanStart = res.BlockedReason == ""
	writeJSON(w, http.StatusOK, res)
}

// expectedDrillSeconds is what the same item took when it was last proven.
func expectedDrillSeconds(history []store.ProjectDrill, p plannedDrillItem) *int64 {
	if !p.provable() {
		return nil
	}
	for _, d := range history {
		for _, it := range d.Items {
			if it.Kind != p.Kind || it.Name != p.Name || it.State != store.DrillItemProven || it.RestoreMS == nil {
				continue
			}
			total := *it.RestoreMS
			if it.StartMS != nil {
				total += *it.StartMS
			}
			return secondsOf(&total)
		}
	}
	return nil
}

// handleStartProjectDrill checks every item before anything runs, then starts the drill.
func (rt *Router) handleStartProjectDrill(w http.ResponseWriter, r *http.Request) {
	ds, id, ok := rt.drillProject(w, r)
	if !ok || rt.refuseAgentBackupRehearsal(w, r) {
		return
	}
	blocked, err := drillBlocked(r.Context(), ds, id)
	if err != nil {
		rt.internalError(w, "api: project drill: read running failed", err)
		return
	}
	if blocked != "" {
		writeDrillBusy(w, blocked)
		return
	}
	plan, err := rt.planProjectDrill(r.Context(), ds, id)
	if err != nil {
		rt.internalError(w, "api: project drill: plan failed", err)
		return
	}
	provable, ok := rt.requireDrillAccess(w, r, plan)
	if !ok {
		return
	}
	if provable == 0 {
		writeCodedError(w, http.StatusConflict, codeDrillNothingToProve, "nothing in this project can be proven; read the plan for the reasons")
		return
	}
	principalType, principalID, name, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusForbidden, "a drill needs a signed in user or an api token")
		return
	}
	// The run outlives the request, so each item is checked again as the caller is then.
	_, allowed, err := rt.principalDrillAccess(r.Context(), principalType, principalID)
	var refusal creatorRefusal
	if errors.As(err, &refusal) {
		writeError(w, http.StatusForbidden, "a drill cannot run as you: "+refusal.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: project drill: resolve caller", err)
		return
	}
	drillID, err := rt.startProjectDrill(r.Context(), ds, id, drillTriggerManual, name, plan, allowed, r)
	if errors.Is(err, store.ErrProjectDrillRunning) {
		writeDrillBusy(w, codeDrillRunningElsewhere)
		return
	}
	if err != nil {
		rt.internalError(w, "api: project drill: start failed", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"id": drillID})
}

func writeDrillBusy(w http.ResponseWriter, code string) {
	msg := "a recovery drill of this project is already running"
	if code == codeDrillRunningElsewhere {
		msg = "a recovery drill of another project is running; one runs at a time on this server"
	}
	writeCodedError(w, http.StatusConflict, code, msg)
}

// requireDrillAccess refuses unless the caller may run every provable item. It names only items the caller can read.
func (rt *Router) requireDrillAccess(w http.ResponseWriter, r *http.Request, plan []plannedDrillItem) (int, bool) {
	seen, err := rt.drillSeen(r)
	if err != nil {
		rt.internalError(w, "api: project drill: resolve caller", err)
		return 0, false
	}
	allowed := rt.requestDrillAccess(r, false)
	provable, hidden := 0, false
	var named []string
	for _, p := range plan {
		if !p.provable() {
			continue
		}
		provable++
		may, err := allowed(r.Context(), p)
		if err != nil {
			rt.internalError(w, "api: project drill: check access", err)
			return 0, false
		}
		if may {
			continue
		}
		if seen(p.Kind, p.Name) {
			named = append(named, p.Kind+" "+p.Name)
		} else {
			hidden = true
		}
	}
	if len(named) == 0 && !hidden {
		return provable, true
	}
	msg := "you may not run every item of this drill"
	if len(named) > 0 {
		msg += ": " + strings.Join(named, ", ")
	}
	writeCodedError(w, http.StatusForbidden, drillNoAccess, msg)
	return 0, false
}

// handleListProjectDrills lists a project's drills, newest first, with its schedule.
func (rt *Router) handleListProjectDrills(w http.ResponseWriter, r *http.Request) {
	ds, id, ok := rt.drillProject(w, r)
	if !ok {
		return
	}
	keep := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyProjectDrillKeep)
	limit := min(drillListDefault, keep)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		limit = min(n, keep)
	}
	rows, err := ds.ListProjectDrills(r.Context(), id, limit)
	if err != nil {
		rt.internalError(w, "api: project drill: list failed", err)
		return
	}
	schedule, err := rt.projectDrillSchedule(r.Context(), ds, id)
	if err != nil {
		rt.internalError(w, "api: project drill: read schedule failed", err)
		return
	}
	seen, err := rt.drillSeen(r)
	if err != nil {
		rt.internalError(w, "api: project drill: resolve caller", err)
		return
	}
	res := drillListResponse{Items: make([]drillSummary, 0, len(rows)), Schedule: &schedule}
	for _, d := range rows {
		res.Items = append(res.Items, summarizeDrill(d, seen, time.Now()))
	}
	writeJSON(w, http.StatusOK, res)
}

// handleGetProjectDrill returns one drill with the items the caller can read.
func (rt *Router) handleGetProjectDrill(w http.ResponseWriter, r *http.Request) {
	ds, id, ok := rt.drillProject(w, r)
	if !ok {
		return
	}
	d, err := ds.GetProjectDrill(r.Context(), id, r.PathValue("drillId"))
	if errors.Is(err, store.ErrProjectDrillNotFound) {
		writeError(w, http.StatusNotFound, "drill not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: project drill: load failed", err)
		return
	}
	seen, err := rt.drillSeen(r)
	if err != nil {
		rt.internalError(w, "api: project drill: resolve caller", err)
		return
	}
	res := drillDetail{drillSummary: summarizeDrill(d, seen, time.Now()), Items: []drillDetailItem{}}
	for _, it := range d.Items {
		if !seen(it.Kind, it.Name) {
			continue
		}
		res.Items = append(res.Items, drillDetailItem{Kind: it.Kind, Name: it.Name, Method: strOrNil(it.Method), State: it.State, ReasonCode: it.ReasonCode,
			RunID: it.RunID, RestoreSeconds: secondsOf(it.RestoreMS), StartSeconds: secondsOf(it.StartMS), BackupAt: strOrNil(it.BackupAt)})
	}
	writeJSON(w, http.StatusOK, res)
}

// handleCancelProjectDrill stops the running drill, including the item in progress.
func (rt *Router) handleCancelProjectDrill(w http.ResponseWriter, r *http.Request) {
	ds, id, ok := rt.drillProject(w, r)
	if !ok {
		return
	}
	d, err := ds.GetProjectDrill(r.Context(), id, r.PathValue("drillId"))
	if errors.Is(err, store.ErrProjectDrillNotFound) {
		writeError(w, http.StatusNotFound, "drill not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: project drill: load failed", err)
		return
	}
	if d.Status != store.ProjectDrillRunning {
		writeCodedError(w, http.StatusConflict, codeDrillNotRunning, "this drill has already ended")
		return
	}
	if cancel, ok := projectDrillCancels.Load(d.ID); ok {
		cancel.(context.CancelCauseFunc)(errDrillCancelled)
	} else if err := ds.FinishProjectDrill(r.Context(), d.ID, store.ProjectDrillCancelled, drillCancelled, time.Now().UTC().Format(time.RFC3339)); err != nil {
		rt.internalError(w, "api: project drill: cancel failed", err)
		return
	}
	rt.auditProjectDrill(r.Context(), r, auditActionDrillCancel, map[string]any{"project": id, "drill": d.ID})
	writeJSON(w, http.StatusAccepted, map[string]string{"id": d.ID})
}

// projectDrillSchedule reads the saved cadence; none saved means off.
func (rt *Router) projectDrillSchedule(ctx context.Context, ds projectDrillStore, projectID string) (drillScheduleBody, error) {
	all, err := ds.ListProjectDrillSchedules(ctx)
	if err != nil {
		return drillScheduleBody{}, err
	}
	i := slices.IndexFunc(all, func(s store.ProjectDrillSchedule) bool { return s.ProjectID == projectID })
	if i < 0 {
		return drillScheduleBody{Every: backup.DrillEveryOff}, nil
	}
	s := all[i]
	body := drillScheduleBody{Every: backup.FormatDrillEvery(s.EveryHours), EveryHours: s.EveryHours, LastError: s.LastError}
	if s.EveryHours > 0 {
		due, err := rt.drillNextDue(ctx, ds, s)
		if err != nil {
			return body, err
		}
		body.NextDueAt = strOrNil(due.UTC().Format(time.RFC3339))
	}
	return body, nil
}

func (rt *Router) handleGetProjectDrillSchedule(w http.ResponseWriter, r *http.Request) {
	ds, id, ok := rt.drillProject(w, r)
	if !ok {
		return
	}
	body, err := rt.projectDrillSchedule(r.Context(), ds, id)
	if err != nil {
		rt.internalError(w, "api: project drill: read schedule failed", err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// handlePutProjectDrillSchedule saves the cadence. Scheduled drills run with the saver's access as it is at run time.
func (rt *Router) handlePutProjectDrillSchedule(w http.ResponseWriter, r *http.Request) {
	ds, id, ok := rt.drillProject(w, r)
	if !ok || rt.refuseAgentBackupRehearsal(w, r) {
		return
	}
	var req struct {
		Every string `json:"every"`
	}
	if !decodeReq(w, r, &req) {
		return
	}
	hours, err := backup.ParseDrillEvery(req.Every)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	principalType, principalID, _, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusForbidden, "a schedule needs a signed in user or an api token")
		return
	}
	if hours > 0 {
		if least := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyProjectDrillMinEveryHours); hours < least {
			writeError(w, http.StatusBadRequest, "every must be at least "+backup.FormatDrillEvery(least))
			return
		}
		// Refused now rather than at the first run.
		var refusal creatorRefusal
		if _, _, err := rt.principalDrillAccess(r.Context(), principalType, principalID); errors.As(err, &refusal) {
			writeError(w, http.StatusBadRequest, "a schedule cannot run as you: "+refusal.Error())
			return
		} else if err != nil {
			rt.internalError(w, "api: project drill: check creator", err)
			return
		}
		plan, err := rt.planProjectDrill(r.Context(), ds, id)
		if err != nil {
			rt.internalError(w, "api: project drill: plan failed", err)
			return
		}
		if _, ok := rt.requireDrillAccess(w, r, plan); !ok {
			return
		}
	}
	if err := ds.SetProjectDrillSchedule(r.Context(), store.ProjectDrillSchedule{
		ProjectID: id, EveryHours: hours, PrincipalType: principalType, PrincipalID: principalID, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}); err != nil {
		rt.internalError(w, "api: project drill: save schedule failed", err)
		return
	}
	rt.auditProjectDrill(r.Context(), r, auditActionDrillSchedule, map[string]any{"project": id, "every": backup.FormatDrillEvery(hours)})
	rt.handleGetProjectDrillSchedule(w, r)
}

// auditProjectDrill records a drill action; r is nil for what the control plane did by itself.
func (rt *Router) auditProjectDrill(ctx context.Context, r *http.Request, action string, detail map[string]any) {
	if r != nil {
		rt.auditBranch(ctx, r, action, detail)
		return
	}
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: project drill audit id failed", slog.String("error", err.Error()))
		return
	}
	body, _ := json.Marshal(detail)
	e := store.AuditEntry{ID: id, Ability: AbilityWriteSensitive, Action: action, Detail: string(body), CreatedAt: store.FormatAuditTime(time.Now()), ActorType: "system", ActorID: "project-drill", ActorName: "recovery drill"}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), e); err != nil {
		rt.logger.Warn("api: project drill audit failed", slog.String("error", err.Error()))
	}
}

// projectDrillAttentionItems shows a failed or overdue drill and a stopped schedule of projects the caller can read.
func (rt *Router) projectDrillAttentionItems(r *http.Request, now time.Time) []attention.Item {
	ds, ok := rt.databases.(projectDrillStore)
	if !ok || rt.projects == nil || rt.runtimeSettings == nil {
		return nil
	}
	ctx := r.Context()
	warn := func(err error) {
		rt.logger.Warn("api: attention feed: project drills failed", slog.String("error", err.Error()))
	}
	projects, err := rt.projects.ListProjects(ctx)
	if err != nil {
		warn(err)
		return nil
	}
	schedules, err := ds.ListProjectDrillSchedules(ctx)
	if err != nil {
		warn(err)
		return nil
	}
	grace := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyProjectDrillOverdueHours)) * time.Hour
	var items []attention.Item
	for _, p := range projects {
		if denied, err := rt.firstDeniedRef(r, AbilityRead, []resourceRef{projectRef(p.ID)}); err != nil || denied != nil {
			continue
		}
		add := func(kind, title, detail, since string) {
			it := feedItem(attention.Warning, kind, p.ID, detail, map[string]string{"project": p.ID, "since": since})
			it.Title, it.Action = title, "Open the project's recovery drills"
			it.Link = "/projects/" + url.PathEscape(p.ID)
			it.Command = rt.cliName() + " projects drill " + attention.ShellArg(p.Name) + " --plan"
			items = append(items, it)
		}
		rows, err := ds.ListProjectDrills(ctx, p.ID, 1)
		if err != nil {
			warn(err)
			continue
		}
		if len(rows) > 0 && rows[0].Status == store.ProjectDrillFailed {
			add(kindProjectDrillFailed, "Recovery drill of "+p.Name+" failed", "The last recovery drill did not prove that the project comes back.", rows[0].StartedAt)
		}
		i := slices.IndexFunc(schedules, func(s store.ProjectDrillSchedule) bool { return s.ProjectID == p.ID })
		if i < 0 {
			continue
		}
		s := schedules[i]
		if s.LastError != "" {
			add(kindProjectDrillStopped, "Scheduled recovery drill of "+p.Name+" did not run", s.LastError, s.UpdatedAt)
		}
		due, err := rt.drillNextDue(ctx, ds, s)
		if err != nil {
			warn(err)
			continue
		}
		if s.EveryHours > 0 && now.After(due.Add(grace)) {
			add(kindProjectDrillOverdue, "Recovery drill of "+p.Name+" is overdue", "The scheduled recovery drill has not run.", due.UTC().Format(time.RFC3339))
		}
	}
	return items
}
