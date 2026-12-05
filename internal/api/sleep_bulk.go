package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/dbsleep"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	sleepActionSleep = "sleep"
	sleepActionWake  = "wake"

	bulkKindApp      = "app"
	bulkKindDatabase = "database"

	bulkReady    = "ready"
	bulkSkipped  = "skipped"
	bulkBlocked  = "blocked"
	bulkDenied   = "denied"
	bulkNotFound = "not_found"
	bulkDone     = "done"
	bulkFailed   = "failed"
)

type sleepBulkRequest struct {
	Action    string   `json:"action"`
	Apps      []string `json:"apps,omitempty"`
	Databases []string `json:"databases,omitempty"`
	// ExpectedPlanHash refuses an apply whose plan no longer matches the dry run.
	ExpectedPlanHash string `json:"expected_plan_hash,omitempty"`
}

type sleepBulkReason struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

type sleepBulkItem struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Wave is the execution order: lower waves finish first.
	Wave    int               `json:"wave"`
	Status  string            `json:"status"`
	Reasons []sleepBulkReason `json:"reasons"`
	// Dependents are the apps that use a database; HiddenDependents counts those the caller cannot view.
	Dependents       []string `json:"dependents,omitempty"`
	HiddenDependents int      `json:"hidden_dependents,omitempty"`
	allDependents    []string
}

type sleepBulkPlan struct {
	Action   string          `json:"action"`
	Applied  bool            `json:"applied"`
	PlanHash string          `json:"plan_hash"`
	Items    []sleepBulkItem `json:"items"`
}

// sleepActor answers what one principal may do, for a request or a schedule.
type sleepActor struct {
	allowed   func(ctx context.Context, ability string, ref resourceRef) (bool, error)
	canSeeApp func(app string) bool
	// refusal is the AI control answer for one single-item route, empty to allow.
	refusal func(ctx context.Context, ability, pattern, path, kind, name string) (string, error)
}

func (rt *Router) requestSleepActor(r *http.Request) (sleepActor, error) {
	// ref: b309767299a5
	c, err := rt.newRefCaller(r)
	if err != nil {
		return sleepActor{}, err
	}
	canSee, _, err := rt.callerAppVisibility(r)
	if err != nil {
		return sleepActor{}, err
	}
	a := sleepActor{canSeeApp: canSee, allowed: func(ctx context.Context, ability string, ref resourceRef) (bool, error) {
		return rt.refAllowed(ctx, c, ability, ref)
	}}
	rec, err := rt.callerAgentToken(r)
	if err != nil {
		return sleepActor{}, err
	}
	if rec != nil {
		a.refusal = func(ctx context.Context, ability, pattern, path, kind, name string) (string, error) {
			// An attached allow policy never lifts an agent above its capped abilities.
			if rec.AgentID != "" && !hasAbility(rec.Abilities, ability) {
				return "token lacks the required ability (needs " + ability + ")", nil
			}
			return rt.agentSleepRefusal(ctx, rec, agentRequest{Ability: ability, Method: http.MethodPost, Pattern: pattern, Path: path, ResourceKind: kind, ResourceName: name})
		}
	}
	return a, nil
}

// callerAgentToken is the agent token behind a bearer call or a session link, nil for anyone else.
func (rt *Router) callerAgentToken(r *http.Request) (*store.APIToken, error) {
	if rt.aiControl == nil {
		return nil, nil
	}
	if pinned, ok := rt.currentPinnedSession(r); ok {
		rec, err := rt.tokens.GetAPITokenByID(r.Context(), pinned.userID)
		if err == nil {
			err = rt.bindAgent(r.Context(), rec)
		}
		if err != nil || rec.AgentName == "" {
			return nil, err
		}
		return rec, nil
	}
	token, ok := bearerToken(r)
	if !ok || !rt.callerIsAgent(r) {
		return nil, nil
	}
	return rt.lookupBearerToken(r.Context(), token)
}

// agentSleepRefusal previews the gate the single route will apply to an agent.
func (rt *Router) agentSleepRefusal(ctx context.Context, rec *store.APIToken, req agentRequest) (string, error) {
	s, err := rt.aiControlSettings(ctx)
	if err != nil {
		return "", err
	}
	allowed, reason, err := evaluateAgentAccess(s, experimental.Enabled(experimental.AIControl), req, func(k, n string) (string, error) {
		return rt.agentEnvironmentKind(ctx, k, n)
	})
	if err != nil || !allowed {
		return reason, err
	}
	return rt.agentProductionRefusal(ctx, rec, req)
}

// bulkRoute is the single-item route an action uses and the ability it needs.
func bulkRoute(action, kind string) (ability, pattern string) {
	suffix, ability := "/sleep/wake", AbilityDeploy
	if action == sleepActionSleep {
		suffix = "/sleep/now"
		if kind == bulkKindDatabase {
			ability = AbilityWriteSensitive
		}
	}
	return ability, "POST /api/v1/" + kind + "s/{name}" + suffix
}

func bulkPath(pattern, name string) string {
	_, path, _ := strings.Cut(pattern, " ")
	return strings.Replace(path, "{name}", url.PathEscape(name), 1)
}

func (it *sleepBulkItem) set(status, code, detail string) {
	it.Status = status
	if code != "" {
		it.Reasons = append(it.Reasons, sleepBulkReason{Code: code, Detail: detail})
	}
}

// authorizeBulkItem fills the item's refusal and reports whether planning goes on.
func (rt *Router) authorizeBulkItem(ctx context.Context, a sleepActor, action string, it *sleepBulkItem) (bool, error) {
	ability, pattern := bulkRoute(action, it.Kind)
	return rt.authorizeItemRoute(ctx, a, ability, pattern, it)
}

// authorizeItemRoute applies one single-item route's ability, resource rules and agent gate to it.
func (rt *Router) authorizeItemRoute(ctx context.Context, a sleepActor, ability, pattern string, it *sleepBulkItem) (bool, error) {
	ref := resourceRef{refKind(it.Kind), it.Name}
	visible, err := a.allowed(ctx, AbilityRead, ref)
	if err != nil {
		return false, err
	}
	may, err := a.allowed(ctx, ability, ref)
	if err != nil {
		return false, err
	}
	// Wake needs only deploy, which does not grant read, so either one makes the item visible.
	if !visible && !may {
		it.set(bulkNotFound, bulkNotFound, it.Kind+" not found")
		return false, nil
	}
	if !may {
		it.set(bulkDenied, "missing_ability", "needs "+ability+" on this "+it.Kind)
		return false, nil
	}
	if a.refusal != nil {
		reason, err := a.refusal(ctx, ability, pattern, bulkPath(pattern, it.Name), it.Kind, it.Name)
		if err != nil {
			return false, err
		}
		if reason != "" {
			it.set(bulkDenied, "agent_refused", reason)
			return false, nil
		}
	}
	return true, nil
}

func (rt *Router) planBulkApp(ctx context.Context, fleet *appsleep.Fleet, action string, it *sleepBulkItem) error {
	svc, err := rt.apps.GetDesiredService(ctx, it.Name)
	if errors.Is(err, store.ErrServiceNotFound) {
		it.set(bulkNotFound, bulkNotFound, "app not found")
		return nil
	} else if err != nil {
		return err
	}
	setting, err := rt.appSleep.GetAppSleep(ctx, it.Name)
	if err != nil {
		return err
	}
	asleep := setting.Sleeping && svc.Suspended
	if action == sleepActionWake {
		code, detail, err := rt.wakeHold(ctx, it.Name)
		if err != nil {
			return err
		}
		if code != "" {
			it.set(bulkBlocked, code, detail)
			return nil
		}
	}
	switch {
	case action == sleepActionWake && asleep:
		if rt.retainedWakeBlocked(ctx, it.Name) {
			it.set(bulkNotFound, bulkNotFound, "app not found")
		} else if rt.spendCapped(ctx, it.Name) {
			it.set(bulkBlocked, "spend_capped", "the app is stopped by its spend cap")
		} else {
			it.set(bulkReady, "", "")
		}
	case action == sleepActionWake && svc.Suspended:
		it.set(bulkSkipped, "stopped_by_hand", "stopped by hand, wake leaves it alone")
	case action == sleepActionWake:
		it.set(bulkSkipped, "not_asleep", "the app is not asleep")
	case asleep:
		it.set(bulkSkipped, "already_asleep", "the app is already asleep")
	case svc.Suspended:
		it.set(bulkSkipped, "stopped", "the app is already stopped")
	case setting.IdleMinutes == 0:
		it.set(bulkBlocked, "sleep_not_enabled", "turn on sleep when idle for this app first")
	default:
		blockers := appsleep.Evaluate(fleet.Facts(svc, setting, rt.sleepPortWake)).Blockers
		if len(blockers) == 0 {
			it.set(bulkReady, "", "")
		}
		for _, b := range toSleepItems(blockers) {
			it.set(bulkBlocked, string(b.Code), b.Title)
		}
	}
	return nil
}

func (rt *Router) planBulkDatabase(ctx context.Context, svc *dbsleep.Service, a sleepActor, action string, it *sleepBulkItem) error {
	deps, err := svc.Dependents(ctx, it.Name)
	if err != nil {
		return err
	}
	it.allDependents = deps
	for _, d := range deps {
		if a.canSeeApp == nil || a.canSeeApp(d) {
			it.Dependents = append(it.Dependents, d)
		} else {
			it.HiddenDependents++
		}
	}
	st, err := svc.Status(ctx, it.Name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		it.set(bulkNotFound, bulkNotFound, "database not found")
		return nil
	} else if err != nil {
		return err
	}
	switch {
	case action == sleepActionWake && st.Sleeping:
		it.set(bulkReady, "", "")
	case action == sleepActionWake && st.Stopped:
		it.set(bulkSkipped, "stopped_by_hand", "stopped by hand, wake leaves it alone")
	case action == sleepActionWake:
		it.set(bulkSkipped, "not_asleep", "the database is not asleep")
	case st.Sleeping:
		it.set(bulkSkipped, "already_asleep", "the database is already asleep")
	case len(st.Blockers) == 0:
		it.set(bulkReady, "", "")
	default:
		for _, b := range st.Blockers {
			it.set(bulkBlocked, b.Code, b.Detail)
		}
	}
	return nil
}

func (rt *Router) sleepBulkService(a sleepActor) (*dbsleep.Service, bool) {
	s, ok := rt.databases.(dbsleep.Store)
	if !ok {
		return nil, false
	}
	svc := &dbsleep.Service{Store: s, Runtime: databaseSleepRuntime(), Nudger: rt.reconcileNudger, Logger: rt.logger, MeshZone: rt.meshZone, CanSeeApp: a.canSeeApp}
	if rt.secrets != nil {
		svc.Secrets = rt.secrets
	}
	return svc, true
}

// planSleepBulk orders the targets (apps sleep first, databases wake first) and says
// what each would do, without changing anything.
func (rt *Router) planSleepBulk(ctx context.Context, a sleepActor, req sleepBulkRequest) (sleepBulkPlan, error) {
	plan := sleepBulkPlan{Action: req.Action, Items: []sleepBulkItem{}}
	fleet, err := rt.sleepFleet(ctx)
	if err != nil {
		return plan, fmt.Errorf("load sleep fleet: %w", err)
	}
	appWave, dbWave := 1, 2
	if req.Action == sleepActionWake {
		appWave, dbWave = 2, 1
	}
	stopping := map[string]bool{}
	for _, name := range req.Apps {
		it := sleepBulkItem{Kind: bulkKindApp, Name: name, Wave: appWave, Reasons: []sleepBulkReason{}}
		ok, err := rt.authorizeBulkItem(ctx, a, req.Action, &it)
		if err == nil && ok {
			err = rt.planBulkApp(ctx, fleet, req.Action, &it)
		}
		if err != nil {
			return plan, fmt.Errorf("plan app %q: %w", name, err)
		}
		stopping[name] = req.Action == sleepActionSleep && it.Status == bulkReady
		plan.Items = append(plan.Items, it)
	}
	for _, name := range req.Databases {
		it := sleepBulkItem{Kind: bulkKindDatabase, Name: name, Wave: dbWave, Reasons: []sleepBulkReason{}}
		ok, err := rt.authorizeBulkItem(ctx, a, req.Action, &it)
		if err == nil && ok {
			svc, available := rt.sleepBulkService(a)
			if !available {
				it.set(bulkBlocked, "unavailable", "database sleep is not available")
			} else {
				svc.Assume = stopping
				err = rt.planBulkDatabase(ctx, svc, a, req.Action, &it)
			}
		}
		if err != nil {
			return plan, fmt.Errorf("plan database %q: %w", name, err)
		}
		plan.Items = append(plan.Items, it)
	}
	slices.SortStableFunc(plan.Items, func(x, y sleepBulkItem) int { return x.Wave - y.Wave })
	plan.PlanHash = sleepPlanHash(plan)
	return plan, nil
}

func sleepPlanHash(p sleepBulkPlan) string {
	h := sha256.New()
	_, _ = fmt.Fprintln(h, p.Action)
	for _, it := range p.Items {
		_, _ = fmt.Fprintln(h, it.Kind, it.Name, it.Wave, it.Status)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// runSleepPlan executes the ready items wave by wave. run performs one item with
// the single action's own checks, so state that changed since planning is refused there.
func (rt *Router) runSleepPlan(ctx context.Context, plan *sleepBulkPlan, run func(ctx context.Context, it sleepBulkItem) error) {
	start := time.Now()
	notReady := map[string]string{}
	var woken []string
	waited := false
	for i := range plan.Items {
		it := &plan.Items[i]
		if plan.Action == sleepActionWake && it.Kind == bulkKindApp && !waited {
			rt.awaitDatabases(ctx, woken, start, notReady)
			waited = true
		}
		if it.Status != bulkReady {
			if plan.Action == sleepActionWake && it.Kind == bulkKindDatabase && it.Status != bulkSkipped {
				for _, d := range it.allDependents {
					notReady[d] = "a database it uses was not woken"
				}
			}
			continue
		}
		if why, held := notReady[it.Name]; held && it.Kind == bulkKindApp {
			it.set(bulkSkipped, "database_not_ready", why)
			continue
		}
		if err := run(ctx, *it); err != nil {
			it.set(bulkFailed, "failed", err.Error())
			if plan.Action == sleepActionWake && it.Kind == bulkKindDatabase {
				for _, d := range it.allDependents {
					notReady[d] = "a database it uses failed to wake"
				}
			}
			continue
		}
		it.set(bulkDone, "", "")
		if plan.Action == sleepActionWake && it.Kind == bulkKindDatabase {
			woken = append(woken, it.Name)
		}
	}
	plan.Applied = true
}

// awaitDatabases waits for each woken database to report ready and marks the apps of any that do not.
func (rt *Router) awaitDatabases(ctx context.Context, woken []string, since time.Time, notReady map[string]string) {
	if len(woken) == 0 || rt.deploys == nil {
		return
	}
	wait := time.Duration(rt.tunableInt(ctx, runtimesettings.KeySleepBulkReadyWait, "APP_SLEEP_BULK_READY_WAIT_SECONDS", 120)) * time.Second
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	poll := time.NewTicker(appsleep.ConfigFromEnv(nil).WakeProbeInterval)
	defer poll.Stop()
	pending := slices.Clone(woken)
	for {
		pending = slices.DeleteFunc(pending, func(n string) bool {
			// Conditions are stored to the second, so allow the one the wake started in.
			return !rt.readyConditionAfter(ctx, databaseControllerName(n), since.Add(-time.Second)).IsZero()
		})
		if len(pending) == 0 {
			return
		}
		select {
		case <-poll.C:
		case <-ctx.Done():
			rt.holdDependents(context.WithoutCancel(ctx), pending, notReady)
			return
		}
	}
}

func (rt *Router) holdDependents(ctx context.Context, pending []string, notReady map[string]string) {
	svc, ok := rt.sleepBulkService(sleepActor{})
	if !ok {
		return
	}
	for _, db := range pending {
		deps, err := svc.Dependents(ctx, db)
		if err != nil {
			rt.logger.Warn("api: bulk wake: list dependents failed", "database", db, "error", err.Error())
			continue
		}
		for _, d := range deps {
			notReady[d] = "a database it uses is not ready yet"
		}
	}
}

// normalizeSleepTargets validates a target list and returns the refusal text, empty when fine.
func (rt *Router) normalizeSleepTargets(ctx context.Context, req *sleepBulkRequest) string {
	if req.Action != sleepActionSleep && req.Action != sleepActionWake {
		return `action must be "sleep" or "wake"`
	}
	clean := func(names []string) []string {
		out := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return strings.TrimSpace(n) == "" })
		slices.Sort(out)
		return slices.Compact(out)
	}
	req.Apps, req.Databases = clean(req.Apps), clean(req.Databases)
	total := len(req.Apps) + len(req.Databases)
	if total == 0 {
		return "name at least one app or database"
	}
	if limit := rt.tunableInt(ctx, runtimesettings.KeySleepBulkMaxTargets, "APP_SLEEP_BULK_MAX_TARGETS", 50); total > limit {
		return fmt.Sprintf("too many targets: %d, the limit is %d (setting %s)", total, limit, runtimesettings.KeySleepBulkMaxTargets)
	}
	return ""
}

func (rt *Router) decodeSleepBulk(w http.ResponseWriter, r *http.Request) (sleepBulkRequest, sleepBulkPlan, bool) {
	var req sleepBulkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return req, sleepBulkPlan{}, false
	}
	if bad := rt.normalizeSleepTargets(r.Context(), &req); bad != "" {
		writeError(w, http.StatusBadRequest, bad)
		return req, sleepBulkPlan{}, false
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		rt.internalError(w, "api: bulk sleep: resolve caller", err)
		return req, sleepBulkPlan{}, false
	}
	plan, err := rt.planSleepBulk(r.Context(), actor, req)
	if err != nil {
		rt.internalError(w, "api: bulk sleep: plan", err)
		return req, sleepBulkPlan{}, false
	}
	return req, plan, true
}

// handlePlanSleepBulk handles POST /api/v1/sleep/bulk/plan, the dry run.
func (rt *Router) handlePlanSleepBulk(w http.ResponseWriter, r *http.Request) {
	if _, plan, ok := rt.decodeSleepBulk(w, r); ok {
		writeJSON(w, http.StatusOK, plan)
	}
}

// handleApplySleepBulk handles POST /api/v1/sleep/bulk. Each item goes through its single
// route as the caller, so authorization, agent limits and audit are exactly those.
func (rt *Router) handleApplySleepBulk(w http.ResponseWriter, r *http.Request) {
	req, plan, ok := rt.decodeSleepBulk(w, r)
	if !ok {
		return
	}
	if req.ExpectedPlanHash != "" && req.ExpectedPlanHash != plan.PlanHash {
		writeError(w, http.StatusConflict, "the plan changed since the dry run, run it again")
		return
	}
	doer := rt.iacDoer(r)
	rt.runSleepPlan(r.Context(), &plan, func(ctx context.Context, it sleepBulkItem) error {
		_, pattern := bulkRoute(plan.Action, it.Kind)
		return doer.Do(ctx, http.MethodPost, bulkPath(pattern, it.Name), nil, nil)
	})
	writeJSON(w, http.StatusOK, plan)
}
