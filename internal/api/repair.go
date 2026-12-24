package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/lognorm"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// repairStore persists repair sessions; *store.DB satisfies it.
type repairStore interface {
	InsertRepairSession(ctx context.Context, r store.RepairSessionRow) error
	UpdateRepairSession(ctx context.Context, r store.RepairSessionRow) error
	GetRepairSession(ctx context.Context, app, id string) (store.RepairSessionRow, error)
	ListRepairSessions(ctx context.Context, app string, limit int) ([]store.RepairSessionRow, error)
}

const (
	// repairHistory is how many sessions of one app are read back.
	repairHistory      = 20
	repairDetailMax    = 300
	repairSecretMinLen = 4
	auditRepairApprove = "app.repair.approve"
)

// repairOpenLocks serializes opening a session per app, so two opens cannot double the cap.
var repairOpenLocks sync.Map

// repairApplyLocks allows one approval per app; repairInFlight marks the session
// it is applying, so a read cannot time it out underneath the handler.
var repairApplyLocks, repairInFlight sync.Map

// repairKey scopes the locks to one router's app.
type repairKey struct {
	rt  *Router
	app string
}

func repairLock(locks *sync.Map, key repairKey) *sync.Mutex {
	// ref: ff559ac8d044
	lock, _ := locks.LoadOrStore(key, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

type openRepairRequest struct {
	DeployID string `json:"deploy_id,omitempty"`
}

type approveRepairRequest struct {
	Proposal int `json:"proposal"`
	// Rev echoes the session revision the approver reviewed.
	Rev int `json:"rev"`
	// Inputs are values the proposal asks for, by field; they are applied and never stored.
	Inputs  map[string]string `json:"inputs,omitempty"`
	Confirm bool              `json:"confirm,omitempty"`
	freezeOverride
}

type repairListResource struct {
	Sessions []fixit.RepairSession `json:"sessions"`
}

func (rt *Router) repairs(w http.ResponseWriter) (repairStore, bool) {
	st, ok := rt.apps.(repairStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "repair sessions are not available on this control plane")
	}
	return st, ok
}

func (rt *Router) repairMaxAttempts(ctx context.Context) int {
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeyRepairMaxAttempts)
}

func (rt *Router) repairVerifyLimits(ctx context.Context) fixit.VerifyLimits {
	return fixit.VerifyLimits{
		Settle:  time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyRepairSettleSeconds)) * time.Second,
		Timeout: time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyRepairVerifyTimeoutSeconds)) * time.Second,
	}
}

func decodeRepairSession(row store.RepairSessionRow) (*fixit.RepairSession, error) {
	var s fixit.RepairSession
	if err := json.Unmarshal(row.Data, &s); err != nil {
		return nil, fmt.Errorf("api: decode repair session %q: %w", row.ID, err)
	}
	s.Rev = row.Rev
	return &s, nil
}

func repairRow(s *fixit.RepairSession) (store.RepairSessionRow, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return store.RepairSessionRow{}, fmt.Errorf("api: encode repair session %q: %w", s.ID, err)
	}
	return store.RepairSessionRow{
		ID: s.ID, App: s.App, Status: string(s.Status), Rev: s.Rev, Data: data,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}, nil
}

// saveRepair writes s if nobody else changed it since it was read.
func saveRepair(ctx context.Context, st repairStore, s *fixit.RepairSession) error {
	row, err := repairRow(s)
	if err != nil {
		return err
	}
	if err := st.UpdateRepairSession(context.WithoutCancel(ctx), row); err != nil {
		return err
	}
	s.Rev++
	return nil
}

func (rt *Router) writeRepairSaveError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrRepairSessionConflict) {
		writeError(w, http.StatusConflict, "the repair session changed at the same time, read it again")
		return
	}
	rt.internalError(w, "api: repair: save session failed", err)
}

// repairCleaner masks secrets, including this app's own sensitive env values, in text that gets stored.
func repairCleaner(svc *store.DesiredService) func(string) string {
	secrets := repairSecrets(svc)
	return func(s string) string { return lognorm.Scrub(envredact.Secrets(s, secrets...)) }
}

// repairSecrets lists the sensitive env values of svc, longest first.
func repairSecrets(svc *store.DesiredService) []string {
	var secrets []string
	for k, v := range svc.Env {
		if len(v) >= repairSecretMinLen && (envredact.SensitiveName(k) || envredact.SensitiveValue(k, v)) {
			secrets = append(secrets, v)
		}
	}
	// Longest first, so a value contained in another leaves nothing behind.
	slices.SortFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	return secrets
}

func repairLine(clean func(string) string, s string) string {
	s = clean(strings.TrimSpace(s))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > repairDetailMax {
		s = strings.ToValidUTF8(s[:repairDetailMax], "")
	}
	return s
}

func (rt *Router) repairProposals(ctx context.Context, svc *store.DesiredService, deployID string) ([]fixit.RepairProposal, error) {
	attempt, err := rt.resolveDiagnosisAttempt(ctx, svc.Name, deployID)
	if err != nil {
		return nil, fmt.Errorf("api: repair: load deploy: %w", err)
	}
	in, _, err := rt.diagnosisInput(ctx, svc, attempt)
	if err != nil {
		return nil, fmt.Errorf("api: repair: diagnose: %w", err)
	}
	return repairProposals(core.Diagnose(ctx, in).Causes, repairCleaner(svc)), nil
}

func (rt *Router) repairApp(w http.ResponseWriter, r *http.Request) (*store.DesiredService, bool) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: repair: load app failed", err, slog.String("name", name))
		return nil, false
	}
	return svc, true
}

func (rt *Router) repairSession(w http.ResponseWriter, r *http.Request, st repairStore, app string) (*fixit.RepairSession, bool) {
	row, err := st.GetRepairSession(r.Context(), app, r.PathValue("id"))
	if errors.Is(err, store.ErrRepairSessionNotFound) {
		writeError(w, http.StatusNotFound, "repair session not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: repair: load session failed", err)
		return nil, false
	}
	s, err := decodeRepairSession(row)
	if err != nil {
		rt.internalError(w, "api: repair: load session failed", err)
		return nil, false
	}
	return s, true
}

func (rt *Router) listRepairSessions(ctx context.Context, st repairStore, app string) ([]*fixit.RepairSession, error) {
	rows, err := st.ListRepairSessions(ctx, app, repairHistory)
	if err != nil {
		return nil, err
	}
	out := make([]*fixit.RepairSession, 0, len(rows))
	for _, row := range rows {
		s, err := decodeRepairSession(row)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// handleOpenRepair handles POST /api/v1/apps/{name}/repairs. It only records
// proposals for a failed deploy; nothing on the app changes until one is approved.
func (rt *Router) handleOpenRepair(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.repairs(w)
	if !ok {
		return
	}
	var req openRepairRequest
	if !decodeReq(w, r, &req) {
		return
	}
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	mu := repairLock(&repairOpenLocks, repairKey{rt, svc.Name})
	mu.Lock()
	defer mu.Unlock()

	attempt, err := rt.resolveDiagnosisAttempt(ctx, svc.Name, req.DeployID)
	if errors.Is(err, store.ErrDeployAttemptNotFound) || (err == nil && attempt == nil) {
		writeError(w, http.StatusNotFound, "deploy attempt not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: repair: load deploy failed", err, slog.String("name", svc.Name))
		return
	}
	sessions, err := rt.listRepairSessions(ctx, st, svc.Name)
	if err != nil {
		rt.internalError(w, "api: repair: list sessions failed", err, slog.String("name", svc.Name))
		return
	}
	for _, s := range sessions {
		if s.Covers(attempt.ID) {
			rt.resumeRepair(w, r, st, svc, s)
			return
		}
	}

	conditions, err := rt.appStatusConditions(ctx, *svc)
	if err != nil {
		rt.internalError(w, "api: repair: load conditions failed", err, slog.String("name", svc.Name))
		return
	}
	newest, err := rt.resolveDiagnosisAttempt(ctx, svc.Name, "")
	if err != nil {
		rt.internalError(w, "api: repair: load deploy failed", err, slog.String("name", svc.Name))
		return
	}
	if computeDeployOutcome(*attempt, newest != nil && newest.ID == attempt.ID, conditions) != OutcomeFailed {
		writeError(w, http.StatusConflict, "a repair session needs a failed deploy")
		return
	}
	now := time.Now().UTC()
	for _, s := range sessions {
		if !s.Active() {
			continue
		}
		if s.Status != fixit.RepairOpen {
			writeError(w, http.StatusConflict, "repair session "+s.ID+" of this app is still in progress")
			return
		}
		if err := s.Close(now); err == nil {
			s.Detail = "replaced by a session for a newer failed deploy"
			if err := saveRepair(ctx, st, s); err != nil {
				rt.writeRepairSaveError(w, err)
				return
			}
		}
	}
	proposals, err := rt.repairProposals(ctx, svc, attempt.ID)
	if err != nil {
		rt.internalError(w, "api: repair: build proposals failed", err, slog.String("name", svc.Name))
		return
	}
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		rt.internalError(w, "api: repair: mint id failed", err)
		return
	}
	s := &fixit.RepairSession{
		ID: "rep_" + base64.RawURLEncoding.EncodeToString(buf), App: svc.Name, FailedDeployID: attempt.ID, CurrentDeploy: attempt.ID,
		Status: fixit.RepairOpen, MaxAttempts: rt.repairMaxAttempts(ctx), Attempts: []fixit.RepairAttempt{},
		CreatedBy: rt.actorLabel(r), CreatedAt: now, UpdatedAt: now, Rev: 1,
	}
	s.SetProposals(proposals)
	deploys, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
	if err != nil {
		rt.internalError(w, "api: repair: list deploys failed", err, slog.String("name", svc.Name))
		return
	}
	s.PriorAttempts = repairChainAttempts(deploys, sessions, *attempt)
	if s.Used() >= s.MaxAttempts {
		s.Exhaust(s.MaxAttempts)
	}
	row, err := repairRow(s)
	if err == nil {
		err = st.InsertRepairSession(ctx, row)
	}
	if err != nil {
		rt.internalError(w, "api: repair: save session failed", err, slog.String("name", svc.Name))
		return
	}
	writeJSON(w, http.StatusCreated, s)
}

// repairChainAttempts counts attempts spent since the app last served a release
// that no repair is still answering for, so a new session cannot reset the cap.
func repairChainAttempts(deploys []store.DeployAttempt, sessions []*fixit.RepairSession, failed store.DeployAttempt) int {
	unproven := map[string]bool{}
	for _, s := range sessions {
		for _, a := range s.Attempts {
			unproven[a.DeployID] = a.Outcome != fixit.RepairAttemptFixed
		}
	}
	var since time.Time
	for _, d := range deploys {
		served := d.Status == store.DeployAttemptStatusSucceeded && d.RolloutState == store.RolloutStateServing
		if served && !unproven[d.ID] && d.StartedAt.Before(failed.StartedAt) && d.StartedAt.After(since) {
			since = d.StartedAt
		}
	}
	n := 0
	for _, s := range sessions {
		for _, a := range s.Attempts {
			if a.StartedAt.After(since) {
				n++
			}
		}
	}
	return n
}

// resumeRepair answers an open request for a deploy a session already covers.
func (rt *Router) resumeRepair(w http.ResponseWriter, r *http.Request, st repairStore, svc *store.DesiredService, s *fixit.RepairSession) {
	ctx := r.Context()
	if err := rt.evaluateRepair(ctx, st, svc, s); err != nil {
		rt.writeRepairSaveError(w, err)
		return
	}
	s.Reopen(rt.repairMaxAttempts(ctx), time.Now().UTC())
	if s.Status == fixit.RepairOpen {
		proposals, err := rt.repairProposals(ctx, svc, s.CurrentDeploy)
		if err != nil {
			rt.internalError(w, "api: repair: build proposals failed", err, slog.String("name", svc.Name))
			return
		}
		s.SetProposals(proposals)
		s.UpdatedAt = time.Now().UTC()
		if err := saveRepair(ctx, st, s); err != nil {
			rt.writeRepairSaveError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, s)
}

// handleListRepairs lists the repair proposals recorded for one app.
func (rt *Router) handleListRepairs(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.repairs(w)
	if !ok {
		return
	}
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	sessions, err := rt.listRepairSessions(r.Context(), st, svc.Name)
	if err != nil {
		rt.internalError(w, "api: repair: list sessions failed", err, slog.String("name", svc.Name))
		return
	}
	out := repairListResource{Sessions: []fixit.RepairSession{}}
	for _, s := range sessions {
		s = rt.refreshedRepair(r.Context(), st, svc, s)
		out.Sessions = append(out.Sessions, *s)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetRepair handles GET /api/v1/apps/{name}/repairs/{id}. Reading a
// session records what the repair deploy has since turned out to be.
func (rt *Router) handleGetRepair(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.repairs(w)
	if !ok {
		return
	}
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	s, ok := rt.repairSession(w, r, st, svc.Name)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, rt.refreshedRepair(r.Context(), st, svc, s))
}

// refreshedRepair evaluates s, falling back to the stored copy when that fails.
func (rt *Router) refreshedRepair(ctx context.Context, st repairStore, svc *store.DesiredService, s *fixit.RepairSession) *fixit.RepairSession {
	err := rt.evaluateRepair(ctx, st, svc, s)
	if err == nil {
		return s
	}
	if !errors.Is(err, store.ErrRepairSessionConflict) {
		rt.logger.Warn("api: repair: evaluate failed", slog.String("session", s.ID), slog.String("error", err.Error()))
	}
	row, err := st.GetRepairSession(ctx, svc.Name, s.ID)
	if err != nil {
		return s
	}
	stored, err := decodeRepairSession(row)
	if err != nil {
		return s
	}
	return stored
}

// evaluateRepair moves a waiting session forward from observed state and saves it when it changed.
func (rt *Router) evaluateRepair(ctx context.Context, st repairStore, svc *store.DesiredService, s *fixit.RepairSession) error {
	last := s.Last()
	if last == nil {
		return nil
	}
	now := time.Now().UTC()
	limits := rt.repairVerifyLimits(ctx)
	limit := rt.repairMaxAttempts(ctx)
	var err error
	switch s.Status {
	case fixit.RepairApplying:
		if id, busy := repairInFlight.Load(repairKey{rt, svc.Name}); (busy && id == s.ID) || now.Sub(s.UpdatedAt) < limits.Timeout {
			return nil
		}
		err = s.NotFixed(fixit.RepairAttemptUnverified, "applying was interrupted; check the app before approving again", "", limit, now)
	case fixit.RepairAwaitingApproval:
		changed, aerr := rt.followRepairApproval(ctx, svc, s, limits, limit, now)
		if aerr != nil || !changed {
			return aerr
		}
	case fixit.RepairVerifying:
		changed, verr := rt.verifyRepair(ctx, svc, s, limits, limit, now)
		if verr != nil || !changed {
			return verr
		}
	default:
		return nil
	}
	if err != nil {
		return err
	}
	if s.Status == fixit.RepairOpen {
		proposals, perr := rt.repairProposals(ctx, svc, s.CurrentDeploy)
		if perr != nil {
			return perr
		}
		s.SetProposals(proposals)
	}
	return saveRepair(ctx, st, s)
}

func (rt *Router) followRepairApproval(ctx context.Context, svc *store.DesiredService, s *fixit.RepairSession, limits fixit.VerifyLimits, limit int, now time.Time) (bool, error) {
	approval, err := rt.deployApprovals.GetDeployApproval(ctx, s.Last().ApprovalID)
	if errors.Is(err, store.ErrDeployApprovalNotFound) {
		return true, s.NotFixed(fixit.RepairAttemptBlocked, "the deploy approval no longer exists", "", limit, now)
	}
	if err != nil {
		return false, fmt.Errorf("api: repair: load approval: %w", err)
	}
	switch approval.Status {
	case store.DeployApprovalStatusRejected, store.DeployApprovalStatusExpired:
		return true, s.NotFixed(fixit.RepairAttemptBlocked, "the redeploy approval was "+approval.Status+"; the saved change is still in place", "", limit, now)
	case store.DeployApprovalStatusApproved:
	default:
		return false, nil
	}
	decided, err := time.Parse(time.RFC3339Nano, approval.DecidedAt)
	if err != nil {
		return false, fmt.Errorf("api: repair: parse approval time: %w", err)
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
	if err != nil {
		return false, fmt.Errorf("api: repair: list deploys: %w", err)
	}
	// Newest first, so the last match is the first deploy after the decision.
	id := ""
	for _, a := range attempts {
		if a.Image == approval.Image && !a.StartedAt.Before(decided.Truncate(time.Second)) {
			id = a.ID
		}
	}
	if id != "" {
		return true, s.Redeployed(id, now)
	}
	if now.Sub(decided) < limits.Timeout {
		return false, nil
	}
	return true, s.NotFixed(fixit.RepairAttemptUnverified, "the approved redeploy never appeared", "", limit, now)
}

// verifyRepair reports fixed only when the repair deploy is the newest, healthy, and has stayed healthy.
func (rt *Router) verifyRepair(ctx context.Context, svc *store.DesiredService, s *fixit.RepairSession, limits fixit.VerifyLimits, limit int, now time.Time) (bool, error) {
	last := s.Last()
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
	if err != nil {
		return false, fmt.Errorf("api: repair: list deploys: %w", err)
	}
	i := slices.IndexFunc(attempts, func(a store.DeployAttempt) bool { return a.ID == last.DeployID })
	if i < 0 {
		if now.Sub(last.StartedAt) < limits.Timeout {
			return false, nil
		}
		return true, s.NotFixed(fixit.RepairAttemptUnverified, "the repair deploy was never recorded", "", limit, now)
	}
	attempt := attempts[i]
	conditions, err := rt.appStatusConditions(ctx, *svc)
	if err != nil {
		return false, fmt.Errorf("api: repair: load conditions: %w", err)
	}
	var res deployAttemptResource
	applyDeployOutcome(&res, attempt, i == 0, conditions)
	obs := fixit.Observation{
		Outcome: res.Outcome, Reason: repairLine(repairCleaner(svc), res.OutcomeReason), Newest: i == 0,
		AppHealthy: summarizeAppConditions(conditions).Label == "Healthy", Elapsed: now.Sub(last.StartedAt),
	}
	if attempt.FinishedAt != nil {
		obs.SinceFinish = now.Sub(*attempt.FinishedAt)
	}
	verdict, detail := fixit.Judge(obs, limits)
	switch verdict {
	case fixit.VerdictFixed:
		return true, s.Fixed(detail, now)
	case fixit.VerdictStillFailing:
		return true, s.NotFixed(fixit.RepairAttemptStillFailing, detail, attempt.ID, limit, now)
	case fixit.VerdictUnverified:
		return true, s.NotFixed(fixit.RepairAttemptUnverified, detail, "", limit, now)
	}
	return false, nil
}

// handleCloseRepair handles POST /api/v1/apps/{name}/repairs/{id}/close.
func (rt *Router) handleCloseRepair(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.repairs(w)
	if !ok {
		return
	}
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	s, ok := rt.repairSession(w, r, st, svc.Name)
	if !ok {
		return
	}
	if err := s.Close(time.Now().UTC()); err != nil {
		writeError(w, http.StatusConflict, "this repair session cannot be closed now")
		return
	}
	if err := saveRepair(r.Context(), st, s); err != nil {
		rt.writeRepairSaveError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

// repairStillCurrent refuses a session whose deploy is no longer the app's newest
// failure, and closes it so a stale fix cannot be applied over a later release.
func (rt *Router) repairStillCurrent(w http.ResponseWriter, r *http.Request, st repairStore, svc *store.DesiredService, s *fixit.RepairSession) bool {
	ctx := r.Context()
	newest, err := rt.resolveDiagnosisAttempt(ctx, svc.Name, "")
	if err != nil {
		rt.internalError(w, "api: repair: load deploy failed", err, slog.String("name", svc.Name))
		return false
	}
	if newest != nil && newest.ID == s.CurrentDeploy {
		conditions, err := rt.appStatusConditions(ctx, *svc)
		if err != nil {
			rt.internalError(w, "api: repair: load conditions failed", err, slog.String("name", svc.Name))
			return false
		}
		if computeDeployOutcome(*newest, true, conditions) == OutcomeFailed {
			return true
		}
		// A repair release that came up but never turned healthy still counts as failed.
		judged := slices.ContainsFunc(s.Attempts, func(a fixit.RepairAttempt) bool {
			return a.DeployID == newest.ID && a.Outcome == fixit.RepairAttemptStillFailing
		})
		if judged && summarizeAppConditions(conditions).Label != "Healthy" {
			return true
		}
	}
	if err := s.Close(time.Now().UTC()); err != nil {
		writeError(w, http.StatusConflict, "this repair session is superseded")
		return false
	}
	s.Detail = "superseded: its deploy is no longer the newest failed deploy"
	if err := saveRepair(ctx, st, s); err != nil {
		rt.writeRepairSaveError(w, err)
		return false
	}
	writeError(w, http.StatusConflict, "repair session "+s.Detail+"; open a repair for the current deploy")
	return false
}

// repairCall is one REST request an approval makes with the approver's own credentials.
type repairCall struct {
	method, path string
	body         any
}

// handleApproveRepair handles POST /api/v1/apps/{name}/repairs/{id}/approve. The
// change and the redeploy run as ordinary requests of the approver, so abilities,
// resource policies, protection, approvals, freeze, agent limits and audit apply
// exactly as if they had been made by hand.
func (rt *Router) handleApproveRepair(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.repairs(w)
	if !ok {
		return
	}
	var req approveRepairRequest
	if !decodeReq(w, r, &req) {
		return
	}
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return
	}
	mu := repairLock(&repairApplyLocks, repairKey{rt, svc.Name})
	if !mu.TryLock() {
		writeError(w, http.StatusConflict, "another repair approval of this app is being applied")
		return
	}
	defer mu.Unlock()
	s, ok := rt.repairSession(w, r, st, svc.Name)
	if !ok {
		return
	}
	ctx := r.Context()
	if err := rt.evaluateRepair(ctx, st, svc, s); err != nil {
		rt.writeRepairSaveError(w, err)
		return
	}
	p, found := s.Proposal(req.Proposal)
	if !found {
		writeError(w, http.StatusNotFound, "unknown proposal")
		return
	}
	if s.Status == fixit.RepairOpen && !rt.repairStillCurrent(w, r, st, svc, s) {
		return
	}
	if req.Rev != s.Rev {
		writeError(w, http.StatusConflict, "the repair session changed since you reviewed it, read it again")
		return
	}
	values, msg := repairValues(p, req.Inputs)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if msg := staleRepairChange(svc, p); msg != "" {
		writeError(w, http.StatusConflict, "the app changed since this proposal ("+msg+"); open the repair again to refresh it")
		return
	}
	redeploy, ok := rt.planRepairRedeploy(w, r, svc, s, req)
	if !ok {
		return
	}

	limit := rt.repairMaxAttempts(ctx)
	if _, err := s.Begin(req.Proposal, rt.actorLabel(r), limit, time.Now().UTC()); err != nil {
		writeError(w, http.StatusConflict, strings.TrimPrefix(err.Error(), "fixit: "))
		return
	}
	repairInFlight.Store(repairKey{rt, svc.Name}, s.ID)
	defer repairInFlight.Delete(repairKey{rt, svc.Name})
	if err := saveRepair(ctx, st, s); err != nil {
		rt.writeRepairSaveError(w, err)
		return
	}
	clean := repairCleaner(svc)
	changed := false
	// refused ends the attempt: free when nothing changed, counted once something did.
	refused := func(status int, why string) {
		now := time.Now().UTC()
		why = repairLine(clean, why)
		var err error
		if changed {
			err = s.NotFixed(fixit.RepairAttemptBlocked, "the change is saved but the next step was refused: "+why, "", limit, now)
		} else {
			err = s.Abort("nothing was changed: "+why, now)
		}
		if err == nil {
			err = saveRepair(ctx, st, s)
		}
		rt.auditRepair(r, s, p, status)
		if err != nil {
			rt.writeRepairSaveError(w, err)
			return
		}
		writeError(w, status, s.Detail)
	}

	calls, err := rt.repairChangeCalls(r, svc.Name, p, values)
	if err != nil {
		var se *repairStatusError
		if errors.As(err, &se) {
			refused(se.status, se.msg)
			return
		}
		rt.logger.Error("api: repair: prepare change failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		refused(http.StatusInternalServerError, "the change could not be prepared")
		return
	}
	for _, c := range calls {
		if _, err := rt.runRepairCall(r, c); err != nil {
			refused(repairFailure(rt, svc.Name, err))
			return
		}
		changed = true
	}
	// The change may have altered what the redeploy body needs, such as the current image.
	body, err := rt.runRepairCall(r, redeploy)
	if err != nil {
		refused(repairFailure(rt, svc.Name, err))
		return
	}
	var started struct {
		ID              string                  `json:"id"`
		DeployID        string                  `json:"deploy_id"`
		PendingApproval *deployApprovalResource `json:"pending_approval"`
	}
	if err := json.Unmarshal(body, &started); err != nil {
		rt.logger.Warn("api: repair: decode redeploy response failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
	}
	now := time.Now().UTC()
	switch {
	case started.PendingApproval != nil:
		err = s.HeldForApproval(started.PendingApproval.ID, now)
	case started.DeployID != "":
		err = s.Redeployed(started.DeployID, now)
	case started.ID != "":
		err = s.Redeployed(started.ID, now)
	default:
		err = s.NotFixed(fixit.RepairAttemptUnverified, "the redeploy was accepted without a deploy id to verify", "", limit, now)
	}
	if err == nil {
		err = saveRepair(ctx, st, s)
	}
	rt.auditRepair(r, s, p, http.StatusAccepted)
	if err != nil {
		rt.writeRepairSaveError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, s)
}

type repairStatusError struct {
	status int
	msg    string
}

func (e *repairStatusError) Error() string { return e.msg }

func repairFailure(rt *Router, app string, err error) (int, string) {
	var se *repairStatusError
	if errors.As(err, &se) {
		return se.status, se.msg
	}
	rt.logger.Error("api: repair: request failed", slog.String("name", app), slog.String("error", err.Error()))
	return http.StatusInternalServerError, "the request could not be made"
}

// runRepairCall makes one call as the caller and turns a non 2xx reply into repairStatusError.
func (rt *Router) runRepairCall(r *http.Request, c repairCall) ([]byte, error) {
	status, body, err := rt.callAsCaller(r, c.method, c.path, c.body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, &repairStatusError{status: status, msg: errorMessage(body, status)}
	}
	return body, nil
}

// repairValues resolves the value of every change, taking operator inputs where asked.
func repairValues(p fixit.RepairProposal, inputs map[string]string) (map[string]string, string) {
	out := map[string]string{}
	for _, c := range p.Changes {
		if !c.NeedsInput {
			out[c.Field] = c.To
			continue
		}
		v := inputs[c.Field]
		if strings.TrimSpace(v) == "" {
			return nil, "a value is required for " + c.Field
		}
		if envredact.IsPlaceholder(v) {
			return nil, "a masked placeholder is not a value for " + c.Field
		}
		out[c.Field] = v
	}
	for field := range inputs {
		if !slices.ContainsFunc(p.Changes, func(c fixit.RepairChange) bool { return c.Field == field && c.NeedsInput }) {
			return nil, "this proposal takes no input for " + field
		}
	}
	return out, ""
}

// staleRepairChange names the first field whose current value is no longer what the proposal saw.
func staleRepairChange(svc *store.DesiredService, p fixit.RepairProposal) string {
	for _, c := range p.Changes {
		switch {
		case c.Field == fixit.FieldPort:
			if c.From != "" && strconv.Itoa(svc.Port) != c.From {
				return "port"
			}
		case c.Field == fixit.FieldMemory:
			if svc.Resources == nil || (c.From != "" && strconv.FormatInt(svc.Resources.MemoryBytes, 10) != c.From) {
				return "memory limit"
			}
		case c.Field == fixit.FieldHealthPath:
			if svc.Health == nil || svc.Health.Readiness == nil || svc.Health.Readiness.Path != c.From {
				return "readiness path"
			}
		case strings.HasPrefix(c.Field, fixit.FieldEnvPrefix):
			key := strings.TrimPrefix(c.Field, fixit.FieldEnvPrefix)
			if !c.FromHidden && svc.Env[key] != c.From {
				return key
			}
		}
	}
	return ""
}

// repairChangeCalls turns a proposal into the app update and env merge requests it stands for.
func (rt *Router) repairChangeCalls(r *http.Request, app string, p fixit.RepairProposal, values map[string]string) ([]repairCall, error) {
	base := "/api/v1/apps/" + url.PathEscape(app)
	env := map[string]string{}
	var config []fixit.RepairChange
	for _, c := range p.Changes {
		if key, ok := strings.CutPrefix(c.Field, fixit.FieldEnvPrefix); ok {
			env[key] = values[c.Field]
			continue
		}
		config = append(config, c)
	}
	var out []repairCall
	if len(config) > 0 {
		body, err := rt.runRepairCall(r, repairCall{method: http.MethodGet, path: base})
		if err != nil {
			return nil, err
		}
		patch, err := repairAppPatch(body, config, values)
		if err != nil {
			return nil, err
		}
		out = append(out, repairCall{method: http.MethodPut, path: base, body: patch})
	}
	if len(env) > 0 {
		out = append(out, repairCall{method: http.MethodPut, path: base + "/env", body: envMergeRequest{Set: env}})
	}
	return out, nil
}

// repairAppPatch builds a partial app update carrying only the blocks the changes touch.
func repairAppPatch(current []byte, changes []fixit.RepairChange, values map[string]string) (map[string]json.RawMessage, error) {
	var app struct {
		Resources map[string]json.RawMessage `json:"resources"`
		Health    map[string]json.RawMessage `json:"health"`
	}
	if err := json.Unmarshal(current, &app); err != nil {
		return nil, fmt.Errorf("api: repair: decode app: %w", err)
	}
	patch := map[string]json.RawMessage{}
	number := func(field string) (json.RawMessage, error) {
		n, err := strconv.ParseInt(strings.TrimSpace(values[field]), 10, 64)
		if err != nil || n <= 0 {
			return nil, &repairStatusError{status: http.StatusBadRequest, msg: field + " must be a positive number"}
		}
		return json.RawMessage(strconv.FormatInt(n, 10)), nil
	}
	set := func(key string, block map[string]json.RawMessage) error {
		raw, err := json.Marshal(block)
		if err != nil {
			return fmt.Errorf("api: repair: encode %s: %w", key, err)
		}
		patch[key] = raw
		return nil
	}
	for _, c := range changes {
		switch c.Field {
		case fixit.FieldPort:
			n, err := number(c.Field)
			if err != nil {
				return nil, err
			}
			patch["port"] = n
		case fixit.FieldMemory:
			n, err := number(c.Field)
			if err != nil {
				return nil, err
			}
			if app.Resources == nil {
				app.Resources = map[string]json.RawMessage{}
			}
			app.Resources["memory_bytes"] = n
			if err := set("resources", app.Resources); err != nil {
				return nil, err
			}
		case fixit.FieldHealthPath:
			probe := map[string]json.RawMessage{}
			if err := json.Unmarshal(app.Health["readiness"], &probe); err != nil {
				return nil, fmt.Errorf("api: repair: decode readiness probe: %w", err)
			}
			path, err := json.Marshal(values[c.Field])
			if err != nil {
				return nil, fmt.Errorf("api: repair: encode path: %w", err)
			}
			probe["path"] = path
			raw, err := json.Marshal(probe)
			if err != nil {
				return nil, fmt.Errorf("api: repair: encode probe: %w", err)
			}
			app.Health["readiness"] = raw
			if err := set("health", app.Health); err != nil {
				return nil, err
			}
		default:
			return nil, &repairStatusError{status: http.StatusConflict, msg: "this proposal edits a field repair cannot change"}
		}
	}
	return patch, nil
}

// planRepairRedeploy picks the redeploy request and refuses up front what would
// be refused after the change, so a gate never leaves a half applied repair.
func (rt *Router) planRepairRedeploy(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, s *fixit.RepairSession, req approveRepairRequest) (repairCall, bool) {
	ctx := r.Context()
	name := svc.Name
	base := "/api/v1/apps/" + url.PathEscape(name)
	none := repairCall{}
	attempt, err := rt.resolveDiagnosisAttempt(ctx, name, s.CurrentDeploy)
	if err != nil {
		rt.internalError(w, "api: repair: load deploy failed", err, slog.String("name", name))
		return none, false
	}
	if rt.hasRunningDeployAttempt(ctx, name) {
		writeError(w, http.StatusConflict, "a deploy for this app is already running")
		return none, false
	}
	if rt.emergencyLockedNow(ctx) {
		writeError(w, http.StatusLocked, "deploys are under an emergency lock")
		return none, false
	}
	if rt.refuseIfProtected(w, r, name) {
		return none, false
	}
	frozen, reason, err := rt.freezeCheck(ctx, name)
	if err != nil {
		rt.internalError(w, "api: repair: check freeze failed", err, slog.String("name", name))
		return none, false
	}
	if frozen && (!req.Override || strings.TrimSpace(req.Reason) == "") {
		writeError(w, http.StatusLocked, "deploys are frozen ("+reason+"); nothing was changed. To repair anyway pass override_freeze and override_reason")
		return none, false
	}
	_, protected, err := rt.protectedEnvironmentOf(ctx, name)
	if err != nil {
		rt.internalError(w, "api: repair: check protected environment failed", err, slog.String("name", name))
		return none, false
	}
	rebuild := attemptFailedDuringBuild(attempt)
	if protected && rebuild {
		writeError(w, http.StatusConflict, "this app is in a protected environment: "+hintBuildProtected)
		return none, false
	}
	if protected && !req.Confirm {
		writeError(w, http.StatusConflict, "this app is in a protected environment: approve with confirm to request the redeploy approval")
		return none, false
	}
	if !rebuild {
		return repairCall{method: http.MethodPost, path: base + "/deploys", body: deployTriggerRequest{
			Image: attempt.Image, Confirm: req.Confirm, RerunOf: attempt.ID, freezeOverride: req.freezeOverride,
		}}, true
	}
	body, err := rt.runRepairCall(r, repairCall{method: http.MethodGet, path: base + "/git-source"})
	var gs gitSourceResource
	if err == nil {
		err = json.Unmarshal(body, &gs)
	}
	if err != nil {
		writeError(w, http.StatusConflict, "this build cannot be repeated from here: the app's git source could not be read with your access")
		return none, false
	}
	ref := attempt.CommitSHA
	if ref == "" {
		ref = gs.Branch
	}
	return repairCall{method: http.MethodPost, path: base + "/builds", body: triggerBuildRequest{
		RepoURL: gs.RepoURL, Ref: ref, RerunOf: attempt.ID, freezeOverride: req.freezeOverride,
		Build: triggerBuildBuildInput{Type: gs.BuildType, Path: gs.BuildPath, BaseDirectory: gs.BaseDirectory},
	}}, true
}

// auditRepair records field names only, never a value.
func (rt *Router) auditRepair(r *http.Request, s *fixit.RepairSession, p fixit.RepairProposal, status int) {
	detail, err := json.Marshal(map[string]any{"app": s.App, "session": s.ID, "kind": p.Kind, "code": p.Code, "fields": p.Fields(), "status": s.Status})
	if err != nil {
		rt.logger.Warn("api: repair: encode audit detail failed", slog.String("error", err.Error()))
		return
	}
	a := rt.accessActor(r)
	rt.saveAppExpiryAudit(context.WithoutCancel(r.Context()), store.AuditEntry{
		ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityDeploy, Method: http.MethodPost, Path: "/api/v1/apps/" + s.App + "/repairs/" + s.ID + "/approve",
		StatusCode: status, RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: auditRepairApprove, Detail: string(detail),
	})
}
