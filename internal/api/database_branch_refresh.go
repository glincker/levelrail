package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// Audit actions of branch refreshes. Details carry names and modes, never row data.
const (
	AuditActionDatabaseBranchRefresh         = "database.branch.refresh"
	AuditActionDatabaseBranchRefreshSchedule = "database.branch.refresh.schedule"
	AuditActionDatabaseBranchRefreshPause    = "database.branch.refresh.pause"
	AuditActionDatabaseBranchRefreshRemove   = "database.branch.refresh.remove"
)

const (
	msgBranchRefreshUnavailable = "branch refreshes are not available on this control plane"
	branchRefreshPausedByHand   = "paused by hand"
)

// BranchRefreshStore holds refresh schedules and their runs. *store.DB satisfies it.
type BranchRefreshStore interface {
	SaveDatabaseBranchRefresh(ctx context.Context, s store.DatabaseBranchRefresh) (store.DatabaseBranchRefresh, error)
	GetDatabaseBranchRefresh(ctx context.Context, branchID string) (store.DatabaseBranchRefresh, error)
	ListDatabaseBranchRefreshes(ctx context.Context) ([]store.DatabaseBranchRefresh, error)
	PauseDatabaseBranchRefresh(ctx context.Context, s store.DatabaseBranchRefresh, reason string) error
	DeleteDatabaseBranchRefresh(ctx context.Context, branchID string) error
	ClaimDatabaseBranchRefreshRun(ctx context.Context, run store.DatabaseBranchRefreshRun, keep int) (store.DatabaseBranchRefreshRun, bool, error)
	FinishDatabaseBranchRefreshRun(ctx context.Context, run store.DatabaseBranchRefreshRun) error
	InterruptDatabaseBranchRefreshRuns(ctx context.Context, now time.Time, active []string) (int64, error)
	ListDatabaseBranchRefreshRuns(ctx context.Context, branchID string, limit int) ([]store.DatabaseBranchRefreshRun, error)
	GetDatabaseBranchByID(ctx context.Context, id string) (store.DatabaseBranch, error)
	MarkDatabaseBranchRefreshed(ctx context.Context, id string, from store.DatabaseBranch, now string) error
}

type branchRefreshRequest struct {
	Cron     string `json:"cron,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	// Enabled false pauses the saved schedule and ignores the other fields.
	Enabled *bool `json:"enabled,omitempty"`
	// Confirm must equal the branch name to turn a schedule on, because every run replaces the branch's data.
	Confirm string `json:"confirm,omitempty"`
}

type branchRefreshResource struct {
	// Available is false when a refresh would be refused right now; Reason says why.
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	// Masked means every refresh applies the newest masking rules before the data reaches the branch.
	Masked      bool                       `json:"masked"`
	MinInterval string                     `json:"min_interval"`
	Schedule    *branchRefreshSchedule     `json:"schedule,omitempty"`
	Runs        []branchRefreshRunResource `json:"runs"`
}

type branchRefreshSchedule struct {
	Cron         string `json:"cron"`
	Timezone     string `json:"timezone"`
	Enabled      bool   `json:"enabled"`
	PausedReason string `json:"paused_reason,omitempty"`
	// NewColumns are the columns of the parent without a masking rule that paused the schedule. Saving it again accepts them.
	NewColumns []string   `json:"new_columns,omitempty"`
	NextRunAt  *time.Time `json:"next_run_at,omitempty"`
}

type branchRefreshRunResource struct {
	ID        string    `json:"id"`
	StartedBy string    `json:"started_by"`
	DueAt     time.Time `json:"due_at"`
	Status    string    `json:"status"`
	// Reason says why a run did not succeed. It never holds database text.
	Reason string `json:"reason,omitempty"`
	// RulesetVersion is the version of the masking rules the new data was masked with, 0 for an unmasked copy.
	RulesetVersion int        `json:"ruleset_version,omitempty"`
	DurationMs     int64      `json:"duration_ms"`
	StartedAt      time.Time  `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
}

func branchRefreshRunView(r store.DatabaseBranchRefreshRun) branchRefreshRunResource {
	// ref: 73d40d232a11
	out := branchRefreshRunResource{ID: r.ID, StartedBy: r.StartedBy, DueAt: r.DueAt, Status: r.Status, Reason: r.Reason,
		RulesetVersion: r.RulesetVersion, DurationMs: r.DurationMs, StartedAt: r.StartedAt}
	if !r.FinishedAt.IsZero() {
		out.FinishedAt = &r.FinishedAt
	}
	return out
}

func (rt *Router) branchRefreshes() BranchRefreshStore {
	s, _ := rt.databases.(BranchRefreshStore)
	return s
}

// loadRefreshBranch is loadPathBranch for the refresh routes.
func (rt *Router) loadRefreshBranch(w http.ResponseWriter, r *http.Request, action dbauthz.Action) (store.DatabaseBranch, BranchRefreshStore, bool) {
	st := rt.branchRefreshes()
	if st == nil {
		writeError(w, http.StatusNotImplemented, msgBranchRefreshUnavailable)
		return store.DatabaseBranch{}, nil, false
	}
	b, _, ok := rt.loadPathBranch(w, r, action)
	return b, st, ok
}

// requireBranchCopyRight needs the right on the parent that its first copy needed, since the parent is copied again.
func (rt *Router) requireBranchCopyRight(w http.ResponseWriter, r *http.Request, b store.DatabaseBranch) bool {
	need := dbauthz.ActionAdmin
	if b.Mode == dbbranch.ModeSchema {
		need = dbauthz.ActionWrite
	}
	if !rt.agentMayReachDatabase(r, dbauthz.EffectiveAbility(need), b.ParentName) {
		noteDenied(r)
		writeError(w, http.StatusNotFound, "database not found")
		return false
	}
	return rt.requireDBAction(w, r, need, b.ParentName)
}

// handleGetBranchRefresh handles GET /api/v1/databases/{name}/branches/{branch}/refresh.
func (rt *Router) handleGetBranchRefresh(w http.ResponseWriter, r *http.Request) {
	if b, st, ok := rt.loadRefreshBranch(w, r, dbauthz.ActionRead); ok {
		rt.writeBranchRefresh(w, r, st, b)
	}
}

func (rt *Router) writeBranchRefresh(w http.ResponseWriter, r *http.Request, st BranchRefreshStore, b store.DatabaseBranch) {
	ctx := r.Context()
	limits := rt.runtimeSettings.BranchRefreshLimits(ctx)
	out := branchRefreshResource{Available: true, Masked: b.Mode == dbbranch.ModeAnonymized, MinInterval: limits.MinInterval.String(), Runs: []branchRefreshRunResource{}}
	var stop *refreshStop
	if _, err := rt.branchRefreshPlan(ctx, b); errors.As(err, &stop) {
		out.Available, out.Reason = false, stop.reason
	} else if err != nil {
		rt.internalError(w, "api: branch refresh: check branch failed", err, slog.String("name", b.DatabaseName))
		return
	}
	s, err := st.GetDatabaseBranchRefresh(ctx, b.ID)
	if err != nil && !errors.Is(err, store.ErrBranchRefreshNotFound) {
		rt.internalError(w, "api: branch refresh: load schedule failed", err, slog.String("name", b.DatabaseName))
		return
	}
	if err == nil {
		out.Schedule = &branchRefreshSchedule{Cron: s.Cron, Timezone: s.Timezone, Enabled: s.Enabled, PausedReason: s.PausedReason, NewColumns: s.NewColumns}
		if sched, loc, perr := parseSQLScheduleCron(s.Cron, s.Timezone); perr == nil && s.Enabled {
			if next := cronexpr.NextInLocation(sched, time.Now(), loc); !next.IsZero() {
				next = next.UTC()
				out.Schedule.NextRunAt = &next
			}
		}
	}
	runs, err := st.ListDatabaseBranchRefreshRuns(ctx, b.ID, limits.RunsKept+1)
	if err != nil {
		rt.internalError(w, "api: branch refresh: list runs failed", err, slog.String("name", b.DatabaseName))
		return
	}
	for _, run := range runs {
		out.Runs = append(out.Runs, branchRefreshRunView(run))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetBranchRefresh sets the schedule that refreshes a branch from its parent. The caller becomes the owner,
// whose access is checked again before every run.
func (rt *Router) handleSetBranchRefresh(w http.ResponseWriter, r *http.Request) {
	var req branchRefreshRequest
	if !decodeReq(w, r, &req) {
		return
	}
	b, st, ok := rt.loadRefreshBranch(w, r, dbauthz.ActionAdmin)
	if !ok {
		return
	}
	if req.Enabled != nil && !*req.Enabled {
		rt.pauseBranchRefresh(w, r, st, b)
		return
	}
	pt, pid, ok := rt.branchRefreshStarter(w, r, b)
	if !ok {
		return
	}
	req.Cron, req.Timezone = strings.TrimSpace(req.Cron), strings.TrimSpace(req.Timezone)
	if req.Timezone == "" {
		req.Timezone = "UTC"
	}
	now := time.Now()
	shortest := rt.runtimeSettings.BranchRefreshLimits(r.Context()).MinInterval
	sched, loc, err := parseSQLScheduleCron(req.Cron, req.Timezone)
	switch {
	case req.Confirm != b.DatabaseName:
		writeError(w, http.StatusBadRequest, "confirm must be the branch name "+b.DatabaseName+", because every refresh replaces its data")
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case cronexpr.Validate(req.Cron, loc, now) != nil:
		writeError(w, http.StatusBadRequest, "this cron expression never runs")
		return
	case sqlScheduleTooOften(sched, loc, now, shortest):
		writeError(w, http.StatusBadRequest, "refreshes must be at least "+shortest.String()+" apart")
		return
	}
	if !rt.branchRefreshMayRun(w, r, b, pt, pid) {
		return
	}
	var known []string
	if b.Mode == dbbranch.ModeAnonymized {
		if known, err = rt.refreshColumns(r.Context(), b.DatabaseName, b.ParentName); err != nil {
			writeCodedError(w, http.StatusConflict, "branch_refresh_unavailable", "the columns of the parent database could not be read, so the schedule was not saved; try again")
			return
		}
	}
	_, err = st.SaveDatabaseBranchRefresh(r.Context(), store.DatabaseBranchRefresh{BranchID: b.ID, PrincipalType: pt, PrincipalID: pid,
		Cron: req.Cron, Timezone: req.Timezone, Enabled: true, KnownColumns: known, LastDue: now})
	if errors.Is(err, store.ErrDatabaseBranchNotFound) {
		writeError(w, http.StatusNotFound, "branch not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: branch refresh: save schedule failed", err, slog.String("name", b.DatabaseName))
		return
	}
	rt.auditBranch(r.Context(), r, AuditActionDatabaseBranchRefreshSchedule, map[string]any{"parent": b.ParentName, "branch": b.DatabaseName, "mode": b.Mode, "cron": req.Cron, "timezone": req.Timezone})
	rt.writeBranchRefresh(w, r, st, b)
}

func (rt *Router) pauseBranchRefresh(w http.ResponseWriter, r *http.Request, st BranchRefreshStore, b store.DatabaseBranch) {
	s, err := st.GetDatabaseBranchRefresh(r.Context(), b.ID)
	if err == nil && s.Enabled {
		err = st.PauseDatabaseBranchRefresh(r.Context(), s, branchRefreshPausedByHand)
	}
	if !rt.branchRefreshChanged(w, b, err) {
		return
	}
	rt.auditBranch(r.Context(), r, AuditActionDatabaseBranchRefreshPause, map[string]any{"branch": b.DatabaseName})
	rt.writeBranchRefresh(w, r, st, b)
}

// handleDeleteBranchRefresh removes a branch's refresh schedule. The branch keeps its data.
func (rt *Router) handleDeleteBranchRefresh(w http.ResponseWriter, r *http.Request) {
	b, st, ok := rt.loadRefreshBranch(w, r, dbauthz.ActionAdmin)
	if !ok {
		return
	}
	if !rt.branchRefreshChanged(w, b, st.DeleteDatabaseBranchRefresh(r.Context(), b.ID)) {
		return
	}
	rt.auditBranch(r.Context(), r, AuditActionDatabaseBranchRefreshRemove, map[string]any{"branch": b.DatabaseName})
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) branchRefreshChanged(w http.ResponseWriter, b store.DatabaseBranch, err error) bool {
	if errors.Is(err, store.ErrBranchRefreshNotFound) {
		writeError(w, http.StatusNotFound, "this branch has no refresh schedule, or it was just changed")
		return false
	}
	if err != nil {
		rt.internalError(w, "api: branch refresh: change schedule failed", err, slog.String("name", b.DatabaseName))
		return false
	}
	return true
}

// handleRunBranchRefresh refreshes a branch from its parent now.
func (rt *Router) handleRunBranchRefresh(w http.ResponseWriter, r *http.Request) {
	if !requireTypedConfirm(w, r, r.PathValue("branch")) {
		return
	}
	b, st, ok := rt.loadRefreshBranch(w, r, dbauthz.ActionAdmin)
	if !ok {
		return
	}
	pt, pid, ok := rt.branchRefreshStarter(w, r, b)
	if !ok || !rt.branchRefreshMayRun(w, r, b, pt, pid) {
		return
	}
	now := time.Now()
	run, err := rt.branchRefresher.start(r.Context(), context.WithoutCancel(r.Context()), rt, st, branchRefreshJob{
		run: store.DatabaseBranchRefreshRun{BranchID: b.ID, StartedBy: store.BranchRefreshByHand, PrincipalType: pt, PrincipalID: pid,
			DueAt: now, StartedAt: now, Status: store.BranchRefreshRunning},
	})
	switch {
	case errors.Is(err, errBranchRefreshFull):
		writeError(w, http.StatusConflict, "the most branch refreshes allowed at once are already running, retry when one finishes")
	case errors.Is(err, store.ErrBranchRefreshRunning):
		writeError(w, http.StatusConflict, "a refresh of this branch is already running")
	case err != nil:
		rt.internalError(w, "api: branch refresh: start failed", err, slog.String("name", b.DatabaseName))
	default:
		writeJSON(w, http.StatusAccepted, branchRefreshRunView(*run))
	}
}

// branchRefreshStarter resolves who a refresh runs as. Agents and session links are refused: the work outlives the
// request, so they cannot leave one running.
func (rt *Router) branchRefreshStarter(w http.ResponseWriter, r *http.Request, b store.DatabaseBranch) (pt, pid string, ok bool) {
	pt, pid, _, err := rt.callerPrincipal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return "", "", false
	}
	if _, pinned := rt.currentPinnedSession(r); pinned || rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "a branch refresh must be started or scheduled by a person or a regular API token")
		return "", "", false
	}
	return pt, pid, rt.requireBranchCopyRight(w, r, b)
}

// branchRefreshMayRun applies the checks of a run, so a refresh that would be refused is refused now.
func (rt *Router) branchRefreshMayRun(w http.ResponseWriter, r *http.Request, b store.DatabaseBranch, pt, pid string) bool {
	_, err := rt.branchRefreshPlan(r.Context(), b)
	if err == nil {
		err = rt.branchRefreshRefusal(r.Context(), b, pt, pid)
	}
	var stop *refreshStop
	var no creatorRefusal
	switch {
	case err == nil:
		return true
	case errors.As(err, &stop):
		writeCodedError(w, http.StatusConflict, "branch_refresh_unavailable", "this branch cannot be refreshed: "+stop.reason)
	case errors.As(err, &no):
		writeError(w, http.StatusForbidden, "this branch cannot be refreshed: "+no.Error())
	default:
		rt.internalError(w, "api: branch refresh: check failed", err, slog.String("name", b.DatabaseName))
	}
	return false
}

// holdBranch marks a branch database busy, so a change cannot meet a refresh that is loading its new data.
func (rt *Router) holdBranch(w http.ResponseWriter, name string) (release func(), ok bool) {
	if release, ok = tryHoldDatabase(name); !ok {
		writeError(w, http.StatusConflict, msgDatabaseBusy)
	}
	return release, ok
}

// errBranchBusy refuses a change of a branch that is being loaded, restored or put to sleep.
var errBranchBusy = errors.New(msgDatabaseBusy)

// holdBranches is holdBranch for work that names any databases. Only branches are held, since no refresh replaces the
// data of another database.
func (rt *Router) holdBranches(ctx context.Context, names ...string) (release func(), err error) {
	var held []func()
	release = func() {
		for _, free := range held {
			free()
		}
	}
	bs, ok := rt.databases.(branchAPIStore)
	if !ok {
		return release, nil
	}
	for _, name := range slices.Compact(slices.Sorted(slices.Values(names))) {
		_, err := bs.GetDatabaseBranch(ctx, name)
		if errors.Is(err, store.ErrDatabaseBranchNotFound) {
			continue
		}
		if err != nil {
			release()
			return nil, fmt.Errorf("api: hold branch %q: %w", name, err)
		}
		free, ok := tryHoldDatabase(name)
		if !ok {
			release()
			return nil, errBranchBusy
		}
		held = append(held, free)
	}
	return release, nil
}

// holdLinkedBranch keeps a refresh away from a database while an app is linked to it. It writes the refusal itself.
func (rt *Router) holdLinkedBranch(w http.ResponseWriter, r *http.Request, name string) (release func(), ok bool) {
	release, err := rt.holdBranches(r.Context(), name)
	if errors.Is(err, errBranchBusy) {
		writeError(w, http.StatusConflict, msgDatabaseBusy)
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: link database: hold branch failed", err, slog.String("database", name))
		return nil, false
	}
	return release, true
}

// branchRefreshToKeep reads the schedule of a branch about to be reset, whose row is deleted with the old database. The
// returned func saves it again once the row is back.
func (rt *Router) branchRefreshToKeep(ctx context.Context, b store.DatabaseBranch) (restore func(), err error) {
	st := rt.branchRefreshes()
	if st == nil {
		return func() {}, nil
	}
	s, err := st.GetDatabaseBranchRefresh(ctx, b.ID)
	if errors.Is(err, store.ErrBranchRefreshNotFound) {
		return func() {}, nil
	}
	if err != nil {
		return nil, err
	}
	return func() {
		if _, err := st.SaveDatabaseBranchRefresh(context.WithoutCancel(ctx), s); err != nil {
			rt.logger.Error("api: reset branch: keep refresh schedule failed", slog.String("name", b.DatabaseName), slog.String("error", err.Error()))
		}
	}, nil
}
