package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/glincker/levelrail/internal/domainmove"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	domainMoveBodyLimit = 1 << 16
	domainMoveListLimit = 20
)

// domainMoveRunning holds, per router, the id of the one move whose job is alive in this process.
var domainMoveRunning sync.Map

type undoDomainMoveRequest struct {
	// AsOf is the updated_at of the move as the operator saw it.
	AsOf time.Time `json:"as_of"`
}

func (rt *Router) domainMoves(w http.ResponseWriter) (domainMoveStore, bool) {
	// ref: 6ead1019b3f0
	st, ok := rt.apps.(domainMoveStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "moving domains is not supported by this store")
	}
	return st, ok
}

// refuseAgentMove stops agent tokens: these routes name no app, so the per app agent limits never see them.
func (rt *Router) refuseAgentMove(w http.ResponseWriter, r *http.Request) bool {
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		rt.internalError(w, "api: domain move: resolve caller", err)
		return true
	}
	if agentNameFrom(r.Context()) != "" || (rec != nil && (rec.AgentName != "" || rec.AgentID != "")) {
		writeError(w, http.StatusForbidden, "domain moves are not available to agent tokens, a person must start, resume or undo one")
		return true
	}
	return false
}

// claimDomainMove takes the one job slot of this process for id. The caller gives it back or passes it to a job.
func (rt *Router) claimDomainMove(w http.ResponseWriter, id string) bool {
	if _, busy := domainMoveRunning.LoadOrStore(rt, id); busy {
		writeCodedError(w, http.StatusConflict, "move_running", "another domain move is running, wait for it to finish")
		return false
	}
	return true
}

// pruneMoveValues drops old variable values past the undo window.
func (rt *Router) pruneMoveValues(ctx context.Context, st domainMoveStore) {
	window := rt.moveRuntime().Duration(ctx, runtimesettings.KeyDomainMovesUndoWindow)
	if err := st.PruneDomainMoveValues(ctx, time.Now().Add(-window)); err != nil {
		rt.logger.Warn("api: prune domain move values failed", slog.String("error", err.Error()))
	}
}

// authorizeMovePlan validates the two domains and that the caller may change every app they named.
func (rt *Router) authorizeMovePlan(w http.ResponseWriter, r *http.Request, req *domainmove.PlanRequest) bool {
	req.From, req.To = domainmove.Normalize(req.From), domainmove.Normalize(req.To)
	if err := domainmove.Validate(req.From, req.To); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	return rt.authorizeRefs(w, r, AbilityWrite, refDenial{status: http.StatusNotFound}, appRefs(req.Apps)...)
}

func (rt *Router) writeDomainMovePlanError(w http.ResponseWriter, err error) {
	if errors.Is(err, errDomainMoveTooLarge) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rt.internalError(w, "api: plan domain move failed", err)
}

// handlePlanDomainMove answers what a move would do and changes nothing.
func (rt *Router) handlePlanDomainMove(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[domainmove.PlanRequest](w, r, domainMoveBodyLimit)
	if !ok {
		return
	}
	st, ok := rt.domainMoves(w)
	if !ok || !rt.authorizeMovePlan(w, r, &req) {
		return
	}
	plan, err := rt.planDomainMove(r, st, req)
	if err != nil {
		rt.writeDomainMovePlanError(w, err)
		return
	}
	rt.addMoveDNS(r, &plan)
	for i := range plan.Hosts {
		plan.Hosts[i].Fingerprint = ""
	}
	for i := range plan.Apps {
		plan.Apps[i].ValuesHash = ""
	}
	writeJSON(w, http.StatusOK, plan)
}

// handleStartDomainMove starts the job only for the plan the caller was shown.
func (rt *Router) handleStartDomainMove(w http.ResponseWriter, r *http.Request) {
	if rt.refuseAgentMove(w, r) {
		return
	}
	body, ok := decodeJSON[domainmove.StartRequest](w, r, domainMoveBodyLimit)
	if !ok {
		return
	}
	st, ok := rt.domainMoves(w)
	req := domainmove.PlanRequest{From: body.From, To: body.To, Apps: body.Apps}
	if !ok || !rt.authorizeMovePlan(w, r, &req) {
		return
	}
	// Planned while holding the slot, so no other move changes what is confirmed here.
	id := ulid.Make().String()
	if !rt.claimDomainMove(w, id) {
		return
	}
	launched := false
	defer func() {
		if !launched {
			domainMoveRunning.Delete(rt)
		}
	}()
	plan, err := rt.planDomainMove(r, st, req)
	if err != nil {
		rt.writeDomainMovePlanError(w, err)
		return
	}
	if body.PlanHash == "" || body.PlanHash != plan.Hash {
		writeCodedError(w, http.StatusConflict, "plan_changed", "the plan changed since it was shown, read it again and confirm it")
		return
	}
	if !slices.ContainsFunc(plan.Hosts, func(h domainmove.HostPlan) bool { return len(h.Blockers) == 0 }) {
		writeError(w, http.StatusBadRequest, "no host can be moved, the plan says why for each")
		return
	}
	now := time.Now().UTC()
	rec := domainmove.Record{AllowProxied: body.AllowProxied, Selected: req.Apps, Wrote: map[string]bool{}, Move: domainmove.Move{
		ID: id, From: req.From, To: req.To, Status: domainmove.StatusRunning, Hidden: plan.Hidden,
		Hosts: []domainmove.HostState{}, Apps: []domainmove.AppState{}, CreatedAt: now, UpdatedAt: now,
	}}
	for _, h := range plan.Hosts {
		s := domainmove.HostState{HostPlan: h, State: domainmove.StatePending}
		if len(h.Blockers) > 0 {
			s.State, s.Reason = domainmove.StateBlocked, h.Blockers[0]
		}
		rec.Move.Hosts = append(rec.Move.Hosts, s)
	}
	for _, a := range plan.Apps {
		s := domainmove.AppState{AppPlan: a, State: domainmove.StatePending}
		switch {
		case len(a.Blockers) > 0:
			s.State, s.Reason = domainmove.StateBlocked, a.Blockers[0]
		case len(a.Variables) == 0:
			s.State = domainmove.StateUnchanged
		}
		rec.Move.Apps = append(rec.Move.Apps, s)
	}
	launched = rt.launchDomainMove(w, r, st, rec, rt.runDomainMove)
}

type domainMoveJob func(r *http.Request, st domainMoveStore, rec *domainmove.Record)

// launchDomainMove saves the record and runs job detached from the request but as its caller:
// every step signs in again with the same credentials and re-checks the app. The caller holds the slot;
// true means the job owns it now.
func (rt *Router) launchDomainMove(w http.ResponseWriter, r *http.Request, st domainMoveStore, rec domainmove.Record, job domainMoveJob) bool {
	rt.pruneMoveValues(r.Context(), st)
	if err := rt.saveDomainMove(r.Context(), st, &rec); err != nil {
		rt.internalError(w, "api: save domain move failed", err, slog.String("move_id", rec.Move.ID))
		return false
	}
	answer := rt.visibleMove(r, rec.Move)
	detached := r.Clone(authMemoBypass(context.WithoutCancel(r.Context())))
	go func() {
		defer domainMoveRunning.Delete(rt)
		job(detached, st, &rec)
	}()
	writeJSON(w, http.StatusAccepted, answer)
	return true
}

func (rt *Router) saveDomainMove(ctx context.Context, st domainMoveStore, rec *domainmove.Record) error {
	rec.Move.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	m := rec.Move
	return st.SaveDomainMove(ctx, store.DomainMove{ID: m.ID, From: m.From, To: m.To, Status: m.Status, Record: raw, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt})
}

// readDomainMove decodes a stored move and says when its job died with an earlier process. held means the
// caller has the slot itself, so no job is alive.
func (rt *Router) readDomainMove(m store.DomainMove, held bool) (domainmove.Record, error) {
	var rec domainmove.Record
	if err := json.Unmarshal(m.Record, &rec); err != nil {
		return rec, err
	}
	if rec.Wrote == nil {
		rec.Wrote = map[string]bool{}
	}
	if s := rec.Move.Status; s == domainmove.StatusRunning || s == domainmove.StatusUndoing {
		if id, ok := domainMoveRunning.Load(rt); held || !ok || id != rec.Move.ID {
			rec.Move.Status, rec.Move.Reason = domainmove.StatusInterrupted, domainmove.ReasonInterrupted
		}
	}
	return rec, nil
}

// visibleMove drops the rows of apps the caller cannot read, counts them, and drops the hashes only the server compares.
func (rt *Router) visibleMove(r *http.Request, m domainmove.Move) domainmove.Move {
	seen := map[string]bool{}
	hidden := map[string]bool{}
	can := func(app string) bool {
		ok, known := seen[app]
		if !known {
			allowed, err := rt.moveSees(r, app)
			ok = err == nil && allowed
			seen[app] = ok
		}
		if !ok {
			hidden[app] = true
		}
		return ok
	}
	m.Hosts = slices.DeleteFunc(slices.Clone(m.Hosts), func(h domainmove.HostState) bool { return !can(h.App) })
	m.Apps = slices.DeleteFunc(slices.Clone(m.Apps), func(a domainmove.AppState) bool { return !can(a.App) })
	for i := range m.Hosts {
		m.Hosts[i].Fingerprint = ""
	}
	for i := range m.Apps {
		m.Apps[i].ValuesHash = ""
	}
	m.Hidden += len(hidden)
	return m
}

// handleListDomainMoves lists past and running domain moves, without the apps the caller cannot read.
func (rt *Router) handleListDomainMoves(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.domainMoves(w)
	if !ok {
		return
	}
	rt.pruneMoveValues(r.Context(), st)
	rows, err := st.ListDomainMoves(r.Context(), domainMoveListLimit)
	if err != nil {
		rt.internalError(w, "api: list domain moves failed", err)
		return
	}
	out := domainmove.List{Moves: []domainmove.Move{}}
	for _, row := range rows {
		rec, err := rt.readDomainMove(row, false)
		if err != nil {
			rt.internalError(w, "api: read domain move failed", err, slog.String("move_id", row.ID))
			return
		}
		out.Moves = append(out.Moves, rt.visibleMove(r, rec.Move))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) loadDomainMove(w http.ResponseWriter, r *http.Request, held bool) (domainMoveStore, domainmove.Record, bool) {
	st, ok := rt.domainMoves(w)
	if !ok {
		return nil, domainmove.Record{}, false
	}
	row, err := st.GetDomainMove(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrDomainMoveNotFound) {
		writeError(w, http.StatusNotFound, "move not found")
		return nil, domainmove.Record{}, false
	}
	var rec domainmove.Record
	if err == nil {
		rec, err = rt.readDomainMove(row, held)
	}
	if err != nil {
		rt.internalError(w, "api: read domain move failed", err, slog.String("move_id", r.PathValue("id")))
		return nil, domainmove.Record{}, false
	}
	return st, rec, true
}

// handleGetDomainMove shows how far one domain move is, step by step.
func (rt *Router) handleGetDomainMove(w http.ResponseWriter, r *http.Request) {
	if _, rec, ok := rt.loadDomainMove(w, r, false); ok {
		writeJSON(w, http.StatusOK, rt.visibleMove(r, rec.Move))
	}
}

// requireMoveRights refuses a caller who may not change every app this move would still touch.
func (rt *Router) requireMoveRights(w http.ResponseWriter, r *http.Request, m domainmove.Move) bool {
	apps := map[string]bool{}
	for _, h := range m.Hosts {
		if h.State != domainmove.StateBlocked {
			apps[h.App] = true
		}
	}
	for _, a := range m.Apps {
		if a.State != domainmove.StateBlocked && a.State != domainmove.StateUnchanged {
			apps[a.App] = true
		}
	}
	denied := 0
	for app := range apps {
		for _, ability := range []string{AbilityWrite, AbilityDeploy} {
			ok, err := rt.moveMay(r, ability, app)
			if err != nil {
				rt.internalError(w, "api: authorize domain move", err)
				return false
			}
			if !ok {
				denied++
				break
			}
		}
	}
	if denied > 0 {
		writeError(w, http.StatusForbidden, "you may not change every app in this move")
		return false
	}
	return true
}

// changeDomainMove takes the slot, then reads the move, so allowed judges what no job can still change.
// A move whose undo was accepted never goes forward again.
func (rt *Router) changeDomainMove(w http.ResponseWriter, r *http.Request, undo bool, allowed func(domainmove.Move) bool) {
	if !rt.claimDomainMove(w, r.PathValue("id")) {
		return
	}
	launched := false
	defer func() {
		if !launched {
			domainMoveRunning.Delete(rt)
		}
	}()
	st, rec, ok := rt.loadDomainMove(w, r, true)
	if !ok || !rt.requireMoveRights(w, r, rec.Move) || !allowed(rec.Move) {
		return
	}
	status, job := domainmove.StatusRunning, rt.runDomainMove
	if undo || rec.Move.Undoing {
		status, job, rec.Move.Undoing = domainmove.StatusUndoing, rt.undoDomainMove, true
	}
	rec.Move.Status, rec.Move.Reason = status, ""
	launched = rt.launchDomainMove(w, r, st, rec, job)
}

// handleResumeDomainMove goes on in the direction already confirmed; each step checks it still holds.
func (rt *Router) handleResumeDomainMove(w http.ResponseWriter, r *http.Request) {
	if rt.refuseAgentMove(w, r) {
		return
	}
	rt.changeDomainMove(w, r, false, func(m domainmove.Move) bool {
		if m.Status != domainmove.StatusInterrupted && m.Status != domainmove.StatusAttention {
			writeError(w, http.StatusConflict, "this move has nothing to resume")
			return false
		}
		return true
	})
}

// handleUndoDomainMove reverses what the move did, never removing an old host.
func (rt *Router) handleUndoDomainMove(w http.ResponseWriter, r *http.Request) {
	if rt.refuseAgentMove(w, r) {
		return
	}
	body, ok := decodeJSON[undoDomainMoveRequest](w, r, domainMoveBodyLimit)
	if !ok {
		return
	}
	rt.changeDomainMove(w, r, true, func(m domainmove.Move) bool {
		if m.Status == domainmove.StatusUndone {
			writeError(w, http.StatusConflict, "this move cannot be undone now")
			return false
		}
		if !body.AsOf.Equal(m.UpdatedAt) {
			writeCodedError(w, http.StatusConflict, "plan_changed", "the move changed since it was shown, read it again and confirm")
			return false
		}
		return true
	})
}
