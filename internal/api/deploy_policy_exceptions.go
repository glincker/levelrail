package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	appEventPolicyException   = "policy.exception"
	kindPolicyExceptionEnding = "policy_exception_ending"
	policyExceptionReasonMax  = 500
	// A date picked in a calendar may cross a clock change.
	policyExceptionExpirySlack = 24 * time.Hour
)

// policyExceptionStore is the persistence exceptions need; *store.DB satisfies it.
type policyExceptionStore interface {
	AddPolicyException(ctx context.Context, e store.PolicyException) (store.PolicyException, error)
	ListPolicyExceptions(ctx context.Context, app string) ([]store.PolicyException, error)
	DeletePolicyException(ctx context.Context, id int64) error
}

func (rt *Router) policyExceptionDB() policyExceptionStore {
	// ref: d6d3ba9be9b4
	s, _ := rt.apps.(policyExceptionStore)
	return s
}

func toPolicyException(e store.PolicyException) policy.Exception {
	return policy.Exception{ID: e.ID, Rule: e.Rule, Reason: e.Reason, CreatedBy: e.CreatedBy, ExpiresAt: e.ExpiresAt}
}

// appExceptions reads app's exceptions. A failed read yields none, so the rules apply.
func (rt *Router) appExceptions(ctx context.Context, app string) []policy.Exception {
	db := rt.policyExceptionDB()
	if db == nil || app == "" {
		return nil
	}
	rows, err := db.ListPolicyExceptions(ctx, app)
	if err != nil {
		rt.logger.Warn("api: deploy policy: read exceptions failed, rules apply", slog.String("name", app), slog.String("error", err.Error()))
		return nil
	}
	out := make([]policy.Exception, 0, len(rows))
	for _, e := range rows {
		out = append(out, toPolicyException(e))
	}
	return out
}

// splitPolicy judges app and is the one place gates apply its exceptions.
func (rt *Router) splitPolicy(ctx context.Context, app string, set policy.Set, subj policy.Subject) (open, excepted []policy.Violation) {
	vs := policy.Evaluate(set, subj)
	if len(vs) == 0 {
		return nil, nil
	}
	return policy.ApplyExceptions(vs, rt.appExceptions(ctx, app), time.Now())
}

// evaluatePolicy is the violations of app that still count.
func (rt *Router) evaluatePolicy(ctx context.Context, app string, set policy.Set, subj policy.Subject) []policy.Violation {
	open, _ := rt.splitPolicy(ctx, app, set, subj)
	return open
}

func exceptionEvent(app string, waived []policy.Violation) store.AppEvent {
	codes := make([]string, 0, len(waived))
	for _, v := range waived {
		codes = append(codes, v.Code)
	}
	return store.AppEvent{AppName: app, Kind: appEventPolicyException, Title: "Deploy policy exception applied", Detail: "not blocked: " + strings.Join(codes, ", "), Keys: codes}
}

// effectiveReadOnlyRootfs is the app's choice, else the fleet default.
func effectiveReadOnlyRootfs(svc store.DesiredService) bool {
	if svc.Resources != nil && svc.Resources.ReadOnlyRootfs != nil {
		return *svc.Resources.ReadOnlyRootfs
	}
	// A malformed value reads as off, the same as for containers.
	cfg, _ := docker.HardeningFromEnv(docker.RuntimeInfo{})
	return cfg.ReadOnlyRootfs
}

// sameHardening reports that two subjects agree on what the hardening rules read.
func sameHardening(a, b policy.Subject) bool {
	sameRoot := (a.ReadOnlyRootfs == nil) == (b.ReadOnlyRootfs == nil) && (a.ReadOnlyRootfs == nil || *a.ReadOnlyRootfs == *b.ReadOnlyRootfs)
	sameMode := (a.EgressMode == nil) == (b.EgressMode == nil) && (a.EgressMode == nil || *a.EgressMode == *b.EgressMode)
	return sameRoot && sameMode
}

type policyExceptionResource struct {
	ID        int64     `json:"id"`
	App       string    `json:"app"`
	Rule      string    `json:"rule"`
	Reason    string    `json:"reason"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Active    bool      `json:"active"`
}

func toPolicyExceptionResource(e store.PolicyException, now time.Time) policyExceptionResource {
	return policyExceptionResource{ID: e.ID, App: e.App, Rule: e.Rule, Reason: e.Reason, CreatedBy: e.CreatedBy,
		CreatedAt: e.CreatedAt, ExpiresAt: e.ExpiresAt, Active: toPolicyException(e).Active(now)}
}

func (rt *Router) policyExceptionsOr501(w http.ResponseWriter) (policyExceptionStore, bool) {
	db := rt.policyExceptionDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "policy exceptions are not available on this control plane")
	}
	return db, db != nil
}

func (rt *Router) policyExceptionMaxDays(ctx context.Context) int {
	return rt.runtimeSettings.Int(ctx, runtimesettings.KeyPolicyExceptionMaxDays)
}

// handleListPolicyExceptions handles GET /api/v1/deploy-policies/exceptions.
func (rt *Router) handleListPolicyExceptions(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.policyExceptionsOr501(w)
	if !ok {
		return
	}
	app := r.URL.Query().Get("app")
	if app != "" && !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "not found"), appRef(app)) {
		return
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: policy exceptions: resolve caller", err)
		return
	}
	rows, err := db.ListPolicyExceptions(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: policy exceptions: list", err)
		return
	}
	now := time.Now()
	out := []policyExceptionResource{}
	for _, e := range rows {
		if canRead(e.App) {
			out = append(out, toPolicyExceptionResource(e, now))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"exceptions": out})
}

// handleAddPolicyException allows one app to break one rule until a date, and needs root.
func (rt *Router) handleAddPolicyException(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.policyExceptionsOr501(w)
	if !ok {
		return
	}
	var body struct {
		App       string `json:"app"`
		Rule      string `json:"rule"`
		Reason    string `json:"reason"`
		ExpiresAt string `json:"expires_at"`
	}
	if !decodeReq(w, r, &body) {
		return
	}
	if !rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusNotFound, "app not found"), appRef(body.App)) {
		return
	}
	now := time.Now()
	reason := strings.TrimSpace(body.Reason)
	if !policy.Exceptable(body.Rule) {
		writeCodedError(w, http.StatusBadRequest, "rule_not_exceptable", "this rule cannot be waived")
		return
	}
	if reason == "" || len(reason) > policyExceptionReasonMax {
		writeCodedError(w, http.StatusBadRequest, "reason_required", "a reason of up to "+strconv.Itoa(policyExceptionReasonMax)+" characters is required")
		return
	}
	until, err := time.Parse(time.RFC3339, body.ExpiresAt)
	if err != nil || !until.After(now) {
		writeCodedError(w, http.StatusBadRequest, "expiry_required", "expires_at must be a future RFC 3339 time")
		return
	}
	days := rt.policyExceptionMaxDays(r.Context())
	if until.After(now.AddDate(0, 0, days).Add(policyExceptionExpirySlack)) {
		writeCodedError(w, http.StatusBadRequest, "expiry_too_far", "an exception lasts at most "+strconv.Itoa(days)+" days")
		return
	}
	// Under the app's lock, so a delete cannot run between the check and the insert.
	defer lockAppName(body.App)()
	if _, err := rt.apps.GetDesiredService(r.Context(), body.App); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: policy exceptions: load app", err)
		return
	}
	e, err := db.AddPolicyException(r.Context(), store.PolicyException{App: body.App, Rule: body.Rule, Reason: reason, CreatedBy: rt.eventActor(r), CreatedAt: now.UTC(), ExpiresAt: until.UTC()})
	if err != nil {
		rt.internalError(w, "api: policy exceptions: save", err)
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: e.App, Kind: appEventPolicyException, Title: "Deploy policy exception granted", Detail: reason, Keys: []string{e.Rule}})
	writeJSON(w, http.StatusCreated, toPolicyExceptionResource(e, now))
}

// handleDeletePolicyException removes an exception, so the rule applies to the app again.
func (rt *Router) handleDeletePolicyException(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.policyExceptionsOr501(w)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "the exception id must be a number")
		return
	}
	rows, err := db.ListPolicyExceptions(r.Context(), "")
	if err != nil {
		rt.internalError(w, "api: policy exceptions: load", err)
		return
	}
	i := slices.IndexFunc(rows, func(e store.PolicyException) bool { return e.ID == id })
	if i < 0 {
		writeError(w, http.StatusNotFound, "no such exception")
		return
	}
	if !rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusNotFound, "no such exception"), appRef(rows[i].App)) {
		return
	}
	err = db.DeletePolicyException(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrPolicyExceptionNotFound):
		writeError(w, http.StatusNotFound, "no such exception")
	case err != nil:
		rt.internalError(w, "api: policy exceptions: delete", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// policyExceptionAttentionItems warns before an exception ends and its rule blocks again.
func (rt *Router) policyExceptionAttentionItems(r *http.Request, now time.Time) []attention.Item {
	db := rt.policyExceptionDB()
	if db == nil {
		return nil
	}
	rows, err := db.ListPolicyExceptions(r.Context(), "")
	if err != nil {
		rt.logger.Warn("api: attention feed: list policy exceptions failed", slog.String("error", err.Error()))
		return nil
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: policy exceptions: resolve caller failed", slog.String("error", err.Error()))
		return nil
	}
	horizon := now.AddDate(0, 0, rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyPolicyExceptionWarnDays))
	var items []attention.Item
	for _, e := range rows {
		if !e.ExpiresAt.After(now) || e.ExpiresAt.After(horizon) || !canRead(e.App) {
			continue
		}
		date := e.ExpiresAt.UTC().Format(time.DateOnly)
		it := feedItem(attention.Warning, kindPolicyExceptionEnding, e.App+"/"+e.Rule, "The exception for "+e.Rule+" ends on "+date+".",
			map[string]string{"app": e.App, "rule": e.Rule, "date": date})
		it.Title = "Policy exception of " + e.App + " ends on " + date
		it.Action = "Fix the finding or grant a new exception"
		it.Link = "/settings/deploy-policies"
		it.Class = attention.ClassRecommendation
		items = append(items, it)
	}
	return items
}
