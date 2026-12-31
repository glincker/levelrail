package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbsleep"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

type sleepScheduleStore interface {
	CreateSleepSchedule(ctx context.Context, s store.SleepSchedule) error
	ListSleepSchedules(ctx context.Context) ([]store.SleepSchedule, error)
	DeleteSleepSchedule(ctx context.Context, id string) error
	UpdateSleepSchedule(ctx context.Context, s store.SleepSchedule) error
	SetSleepScheduleEnabled(ctx context.Context, id string, enabled bool, checkedAt string) error
	ClaimSleepSchedule(ctx context.Context, id, prev, next string) (bool, error)
	SetSleepScheduleResult(ctx context.Context, id, at, result string) error
}

type sleepScheduleResource struct {
	ID         string   `json:"id,omitempty"`
	Name       string   `json:"name"`
	Timezone   string   `json:"timezone"`
	SleepCron  string   `json:"sleep_cron,omitempty"`
	WakeCron   string   `json:"wake_cron,omitempty"`
	Apps       []string `json:"apps,omitempty"`
	Databases  []string `json:"databases,omitempty"`
	Enabled    bool     `json:"enabled"`
	NextSleep  string   `json:"next_sleep,omitempty"`
	NextWake   string   `json:"next_wake,omitempty"`
	LastRunAt  string   `json:"last_run_at,omitempty"`
	LastResult string   `json:"last_result,omitempty"`
}

type scheduleActorKey struct{}

func nextCron(expr string, loc *time.Location, after time.Time) time.Time {
	// ref: b432953b59e3
	s, err := cronexpr.Parse(expr)
	if expr == "" || err != nil {
		return time.Time{}
	}
	return cronexpr.NextInLocation(s, after, loc)
}

func toSleepScheduleResource(s store.SleepSchedule, now time.Time) sleepScheduleResource {
	out := sleepScheduleResource{ID: s.ID, Name: s.Name, Timezone: s.Timezone, SleepCron: s.SleepCron, WakeCron: s.WakeCron,
		Apps: s.Apps, Databases: s.Databases, Enabled: s.Enabled, LastRunAt: s.LastRunAt, LastResult: s.LastResult}
	if loc, err := time.LoadLocation(s.Timezone); err == nil && s.Enabled {
		if t := nextCron(s.SleepCron, loc, now); !t.IsZero() {
			out.NextSleep = t.UTC().Format(time.RFC3339)
		}
		if t := nextCron(s.WakeCron, loc, now); !t.IsZero() {
			out.NextWake = t.UTC().Format(time.RFC3339)
		}
	}
	return out
}

func scheduleRefs(s store.SleepSchedule) []resourceRef {
	return append(appRefs(s.Apps), databaseRefs(s.Databases)...)
}

// mayManageSchedule reports whether every target allows the ability, so a schedule never names what a caller cannot reach.
func mayManageSchedule(ctx context.Context, a sleepActor, ability string, s store.SleepSchedule) (bool, error) {
	for _, ref := range scheduleRefs(s) {
		ok, err := a.allowed(ctx, ability, ref)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func (rt *Router) sleepSchedules(w http.ResponseWriter) (sleepScheduleStore, bool) {
	s, ok := rt.databases.(sleepScheduleStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "sleep schedules are not available")
	}
	return s, ok
}

// visibleSchedules returns the schedules whose every target the caller holds ability on.
func (rt *Router) visibleSchedules(w http.ResponseWriter, r *http.Request, st sleepScheduleStore, ability string) ([]store.SleepSchedule, bool) {
	actor, err := rt.requestSleepActor(r)
	if err == nil {
		var all, out []store.SleepSchedule
		if all, err = st.ListSleepSchedules(r.Context()); err == nil {
			for _, s := range all {
				var ok bool
				if ok, err = mayManageSchedule(r.Context(), actor, ability, s); err != nil {
					break
				}
				if ok {
					out = append(out, s)
				}
			}
			if err == nil {
				return out, true
			}
		}
	}
	rt.internalError(w, "api: sleep schedules", err)
	return nil, false
}

func (rt *Router) handleListSleepSchedules(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.sleepSchedules(w)
	if !ok {
		return
	}
	list, ok := rt.visibleSchedules(w, r, st, AbilityRead)
	if !ok {
		return
	}
	out := []sleepScheduleResource{}
	for _, s := range list {
		out = append(out, toSleepScheduleResource(s, time.Now()))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) validateSleepSchedule(ctx context.Context, in *sleepScheduleResource) string {
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" || len(in.Name) > 64 {
		return "name is required, up to 64 characters"
	}
	if in.Timezone == "" {
		in.Timezone = "UTC"
	}
	loc, err := time.LoadLocation(in.Timezone)
	if err != nil || in.Timezone == "Local" {
		return "timezone must be an IANA name such as Europe/Berlin"
	}
	if in.SleepCron == "" && in.WakeCron == "" {
		return "set sleep_cron, wake_cron or both"
	}
	for _, expr := range []string{in.SleepCron, in.WakeCron} {
		if expr != "" {
			if err := cronexpr.Validate(expr, loc, time.Now()); err != nil {
				return "invalid cron: " + err.Error()
			}
		}
	}
	targets := sleepBulkRequest{Action: sleepActionSleep, Apps: in.Apps, Databases: in.Databases}
	if bad := rt.normalizeSleepTargets(ctx, &targets); bad != "" {
		return bad
	}
	in.Apps, in.Databases = targets.Apps, targets.Databases
	return ""
}

func (rt *Router) handleCreateSleepSchedule(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.sleepSchedules(w)
	if !ok {
		return
	}
	// A schedule outlives the request, so agents and session links cannot leave one behind.
	if _, pinned := rt.currentPinnedSession(r); pinned || rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "sleep schedules must be created by a person or a regular API token")
		return
	}
	// Preset, so only an explicit false creates a disabled schedule.
	in := sleepScheduleResource{Enabled: true}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if bad := rt.validateSleepSchedule(r.Context(), &in); bad != "" {
		writeError(w, http.StatusBadRequest, bad)
		return
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: create sleep schedule: caller", err)
		return
	}
	actor, err := rt.requestSleepActor(r)
	if err != nil {
		rt.internalError(w, "api: create sleep schedule: caller", err)
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	s := store.SleepSchedule{Name: in.Name, Timezone: in.Timezone, SleepCron: in.SleepCron, WakeCron: in.WakeCron,
		Apps: in.Apps, Databases: in.Databases, Enabled: in.Enabled, PrincipalType: principalType, PrincipalID: principalID, CheckedAt: now, Created: now}
	if msg, err := rt.authorizeScheduleTargets(r.Context(), actor, s); err != nil {
		rt.internalError(w, "api: create sleep schedule: authorize", err)
		return
	} else if msg != "" {
		writeError(w, http.StatusForbidden, msg)
		return
	}
	if s.ID, err = randomOpaqueID("slp_"); err != nil {
		rt.internalError(w, "api: create sleep schedule: id", err)
		return
	}
	if err := st.CreateSleepSchedule(r.Context(), s); errors.Is(err, store.ErrSleepScheduleExists) {
		writeError(w, http.StatusConflict, "you already have a sleep schedule with this name")
		return
	} else if err != nil {
		rt.internalError(w, "api: create sleep schedule", err)
		return
	}
	writeJSON(w, http.StatusCreated, toSleepScheduleResource(s, time.Now()))
}

// authorizeScheduleTargets checks the actor may perform every configured action on every target; empty means yes.
func (rt *Router) authorizeScheduleTargets(ctx context.Context, actor sleepActor, s store.SleepSchedule) (string, error) {
	for _, action := range []string{sleepActionSleep, sleepActionWake} {
		if (action == sleepActionSleep && s.SleepCron == "") || (action == sleepActionWake && s.WakeCron == "") {
			continue
		}
		for _, ref := range scheduleRefs(s) {
			ability, _ := bulkRoute(action, string(ref.kind))
			may, err := actor.allowed(ctx, ability, ref)
			if err != nil {
				return "", err
			}
			if !may {
				return "you cannot " + action + " " + string(ref.kind) + " " + ref.id + " (needs " + ability + ")", nil
			}
		}
	}
	return "", nil
}

func (rt *Router) handleDeleteSleepSchedule(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.sleepSchedules(w)
	if !ok {
		return
	}
	if rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "agents cannot remove sleep schedules")
		return
	}
	list, ok := rt.visibleSchedules(w, r, st, AbilityDeploy)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !slices.ContainsFunc(list, func(s store.SleepSchedule) bool { return s.ID == id }) {
		writeError(w, http.StatusNotFound, "sleep schedule not found")
		return
	}
	if err := st.DeleteSleepSchedule(r.Context(), id); err != nil && !errors.Is(err, store.ErrSleepScheduleNotFound) {
		rt.internalError(w, "api: delete sleep schedule", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// creatorRefusal is a lasting reason a schedule's creator may no longer act. Any other error is a failed lookup.
type creatorRefusal string

func (c creatorRefusal) Error() string { return string(c) }

// scheduleActor rebuilds the creator's permissions as they are now, or refuses.
func (rt *Router) scheduleActor(ctx context.Context, principalType, principalID string) (sleepActor, error) {
	abilities, err := rt.scheduleCreatorAbilities(ctx, principalType, principalID)
	if err != nil {
		return sleepActor{}, err
	}
	c := &refCaller{principalType: principalType, principalID: principalID, abilities: abilities}
	policies, err := rt.principalPolicies(ctx, principalType, principalID)
	if err != nil {
		return sleepActor{}, fmt.Errorf("load creator policies: %w", err)
	}
	c.policies = policies
	a := sleepActor{allowed: func(ctx context.Context, ability string, ref resourceRef) (bool, error) {
		return rt.refAllowed(ctx, c, ability, ref)
	}}
	a.canSeeApp = func(app string) bool {
		ok, err := a.allowed(ctx, AbilityRead, appRef(app))
		return err == nil && ok
	}
	return a, nil
}

// scheduleCreatorAbilities loads what a schedule's creator may do now, with the refusals that apply to work without a request.
func (rt *Router) scheduleCreatorAbilities(ctx context.Context, principalType, principalID string) ([]string, error) {
	switch principalType {
	case store.PrincipalTypeUser:
		if rt.roles != nil {
			if _, err := rt.roles.RevertExpiredRoleGrants(ctx, principalID, time.Now()); err != nil {
				return nil, fmt.Errorf("end expired grants: %w", err)
			}
		}
		user, err := rt.auth.GetUserByID(ctx, principalID)
		if err != nil {
			return nil, fmt.Errorf("load creator: %w", err)
		}
		if disabled, err := rt.readAccountDisabled(ctx, principalID); err != nil {
			return nil, fmt.Errorf("check the creator's account: %w", err)
		} else if disabled {
			return nil, creatorRefusal("the creator's account is disabled")
		}
		if err := rt.scheduleAccessRefusal(ctx, principalID, ""); err != nil {
			return nil, err
		}
		return user.Abilities, nil
	case store.PrincipalTypeToken:
		rec, err := rt.tokens.GetAPITokenByID(ctx, principalID)
		if err != nil {
			return nil, fmt.Errorf("load creator token: %w", err)
		}
		if rec.RevokedAt != nil || (rec.ExpiresAt != nil && !rec.ExpiresAt.After(time.Now())) {
			return nil, creatorRefusal("the creator token is revoked or expired")
		}
		if err := rt.tokenOwnerRefusal(ctx, rec.OwnerUserID); err != nil {
			return nil, err
		}
		if err := rt.scheduleAccessRefusal(ctx, rec.OwnerUserID, rec.ID); err != nil {
			return nil, err
		}
		if rec.Abilities, err = rt.readOwnerClamp(ctx, rec.OwnerUserID, rec.Abilities); err != nil {
			return nil, fmt.Errorf("check the creator token's owner: %w", err)
		}
		if err := rt.bindAgent(ctx, rec); err != nil {
			return nil, fmt.Errorf("check the creator token for an agent: %w", err)
		} else if rec.AgentID != "" || rec.AgentName != "" {
			return nil, creatorRefusal("an agent token cannot run a schedule")
		}
		return rec.Abilities, nil
	}
	return nil, creatorRefusal("unknown creator type")
}

// tokenOwnerRefusal is tokenOwnerGone with a failed lookup kept apart, since a refusal pauses the schedule.
func (rt *Router) tokenOwnerRefusal(ctx context.Context, ownerID string) error {
	const gone = creatorRefusal("the creator token's owner is gone or disabled")
	if ownerID == "" {
		return nil
	}
	if _, err := rt.auth.GetUserByID(ctx, ownerID); errors.Is(err, store.ErrUserNotFound) {
		return gone
	} else if err != nil {
		return fmt.Errorf("load the creator token's owner: %w", err)
	}
	disabled, err := rt.readAccountDisabled(ctx, ownerID)
	if err != nil {
		return fmt.Errorf("check the creator token's owner: %w", err)
	}
	if disabled {
		return gone
	}
	return nil
}

// scheduleAccessRefusal applies the network and second factor rules a call with no client address
// or sign-in would face. tokenID is empty when the creator is the user.
func (rt *Router) scheduleAccessRefusal(ctx context.Context, userID, tokenID string) error {
	if s := rt.tokenNetworkDB(); s != nil && tokenID != "" {
		list, err := s.GetAPITokenNetworks(ctx, tokenID)
		if err != nil {
			return fmt.Errorf("read creator token networks: %w", err)
		}
		if len(list) > 0 {
			return creatorRefusal("the creator token is limited to allowed networks, and a scheduled action has no client address")
		}
	}
	if rt.accessPolicy == nil || userID == "" {
		return nil
	}
	rules, err := rt.effectiveRules(ctx, userID)
	if err != nil {
		return fmt.Errorf("read session policy: %w", err)
	}
	if !rules.IPAllowed(netip.Addr{}) {
		return creatorRefusal("the session policy limits network addresses, and a scheduled action has no client address")
	}
	// A bearer token is not asked for a second factor; a person is.
	if tokenID == "" && rules.RequireMFA {
		ok, err := rt.hasSecondFactor(ctx, userID)
		if err != nil {
			return fmt.Errorf("read second factor: %w", err)
		}
		if !ok {
			return creatorRefusal("the session policy requires two-factor sign-in and the creator has none")
		}
	}
	return nil
}

// runScheduledItem performs one item without a request: apps use the single route's handler,
// databases the same service, both behind the stack lock.
func (rt *Router) runScheduledItem(ctx context.Context, a sleepActor, s store.SleepSchedule, action string, it sleepBulkItem) error {
	ability, pattern := bulkRoute(action, it.Kind)
	path := bulkPath(pattern, it.Name)
	if ts, ok := lockTargetsOf(http.MethodPost, path); ok && rt.stackLockDB() != nil {
		stack, _, locked, err := lockedBy(ctx, rt.stackLockDB(), ts)
		if err != nil {
			return fmt.Errorf("check stack lock: %w", err)
		}
		if locked {
			return errors.New("managed by stack " + stack.Name + " (drift policy lock)")
		}
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(nil))
	req.SetPathValue("name", it.Name)
	status, msg := http.StatusOK, ""
	var err error
	if it.Kind == bulkKindApp {
		h := rt.handleWakeApp
		if action == sleepActionSleep {
			h = rt.handleSleepAppNow
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		if status = rec.Code; status >= 300 {
			msg = importErrorText(rec.Body.Bytes())
			err = errors.New(msg)
		}
	} else {
		svc, ok := rt.sleepBulkService(a)
		if !ok {
			return errors.New("database sleep is not available")
		}
		r := dbsleep.Request{Name: it.Name, Reason: store.SleepReasonManual, Actor: "schedule:" + s.Name}
		if action == sleepActionSleep {
			_, err = svc.Sleep(ctx, r)
		} else {
			var woke bool
			if woke, err = svc.Wake(ctx, r); woke {
				rt.applyStagedDatabaseParams(req, it.Name)
			}
		}
		if err != nil {
			status = http.StatusConflict
		}
	}
	rt.recordAudit(ctx, req, ability, s.PrincipalType, s.PrincipalID, "schedule:"+s.Name, status)
	return err
}

// runSleepSchedule runs one due action, refusing as a whole when the creator may no longer do any part of it.
func (rt *Router) runSleepSchedule(ctx context.Context, s store.SleepSchedule, action string) string {
	ctx = context.WithValue(ctx, scheduleActorKey{}, "schedule:"+s.Name)
	actor, err := rt.scheduleActor(ctx, s.PrincipalType, s.PrincipalID)
	if err != nil {
		return action + " refused: " + err.Error()
	}
	plan, err := rt.planSleepBulk(ctx, actor, sleepBulkRequest{Action: action, Apps: s.Apps, Databases: s.Databases})
	if err != nil {
		return action + " failed: " + err.Error()
	}
	for _, it := range plan.Items {
		if it.Status == bulkDenied || it.Status == bulkNotFound {
			return fmt.Sprintf("%s refused: the creator can no longer %s %s %s", action, action, it.Kind, it.Name)
		}
	}
	rt.runSleepPlan(ctx, &plan, func(ctx context.Context, it sleepBulkItem) error {
		return rt.runScheduledItem(ctx, actor, s, action, it)
	})
	return sleepPlanSummary(action, plan)
}

// sleepRunNowPrefix marks the recorded result of a run started by hand.
const sleepRunNowPrefix = "run now: "

// sleepPlanSummary is the one line recorded as a schedule's last result. It starts with
// "<action> failed:" when an item failed, which sleepRunFailed reads back.
func sleepPlanSummary(action string, plan sleepBulkPlan) string {
	parts := make([]string, 0, len(plan.Items))
	head := action + ": "
	for _, it := range plan.Items {
		if it.Status == bulkFailed || (it.Status == bulkSkipped && len(it.Reasons) > 0 && it.Reasons[len(it.Reasons)-1].Code == bulkReasonDatabaseNotReady) {
			head = action + " failed: "
		}
		part := it.Name + " " + it.Status
		if it.Status != bulkDone && len(it.Reasons) > 0 {
			part += " (" + it.Reasons[len(it.Reasons)-1].Code + ")"
		}
		parts = append(parts, part)
	}
	return head + strings.Join(parts, ", ")
}

// dueSleepAction returns the latest action that fell due in (after, now]; older ones are superseded.
func dueSleepAction(s store.SleepSchedule, loc *time.Location, after, now time.Time) string {
	action, latest := "", time.Time{}
	for _, c := range []struct{ action, expr string }{{sleepActionSleep, s.SleepCron}, {sleepActionWake, s.WakeCron}} {
		for t := nextCron(c.expr, loc, after); cronexpr.Due(t, now); t = nextCron(c.expr, loc, t) {
			if t.After(latest) {
				action, latest = c.action, t
			}
		}
	}
	return action
}

func (rt *Router) sleepScheduleTick(ctx context.Context, now time.Time) {
	st, ok := rt.databases.(sleepScheduleStore)
	if !ok || (rt.runtimeSettings != nil && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeySleepSchedulesEnabled)) {
		return
	}
	list, err := st.ListSleepSchedules(ctx)
	if err != nil {
		rt.logger.Warn("api: sleep schedules: list failed", slog.String("error", err.Error()))
		return
	}
	// A server that was down only catches up within the grace window.
	grace := time.Duration(rt.tunableInt(ctx, runtimesettings.KeySleepSchedulesGrace, "APP_SLEEP_SCHEDULE_GRACE_MINUTES", 60)) * time.Minute
	for _, s := range list {
		loc, err := time.LoadLocation(s.Timezone)
		if err != nil || !s.Enabled {
			continue
		}
		after, err := time.Parse(time.RFC3339, s.CheckedAt)
		if err != nil || now.Sub(after) > grace {
			after = now.Add(-grace)
		}
		action := dueSleepAction(s, loc, after, now)
		if action == "" {
			continue
		}
		at := now.UTC().Format(time.RFC3339)
		claimed, err := st.ClaimSleepSchedule(ctx, s.ID, s.CheckedAt, at)
		if err != nil || !claimed {
			continue
		}
		if err := st.SetSleepScheduleResult(ctx, s.ID, at, rt.runSleepSchedule(ctx, s, action)); err != nil {
			rt.logger.Warn("api: sleep schedules: record result failed", slog.String("schedule", s.Name), slog.String("error", err.Error()))
		}
	}
}

// StartSleepSchedules checks the schedules until ctx ends.
func (rt *Router) StartSleepSchedules(ctx context.Context) {
	tick := envDuration("APP_SLEEP_SCHEDULE_TICK", 30*time.Second)
	footprint.After(ctx, tick, tick, func(ctx context.Context) { rt.sleepScheduleTick(ctx, time.Now()) })
}
