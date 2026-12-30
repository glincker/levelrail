package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AppSleepStore is the store surface the sleep routes need.
type AppSleepStore interface {
	SetAppSleepIdle(ctx context.Context, serviceName string, minutes int, now time.Time) error
	SetAppSleeping(ctx context.Context, serviceName string, sleeping bool, now time.Time) error
	SetAppSleepHold(ctx context.Context, serviceName string, hold bool, now time.Time) error
	SetAppSleepHoldPages(ctx context.Context, serviceName string, hold bool, now time.Time) error
	SetAppSleepWakingScreen(ctx context.Context, serviceName, screen string, now time.Time) error
	SetAppSleepMode(ctx context.Context, serviceName, mode string, now time.Time) error
	SetAppSleepOptions(ctx context.Context, serviceName string, ignorePaths []string, portWake *bool, now time.Time) error
	GetAppSleep(ctx context.Context, serviceName string) (store.AppSleep, error)
	ListAppSleep(ctx context.Context) ([]store.AppSleep, error)
}

// WithWakeToken sets the secret the ingress wake route presents to the
// control plane. Without one, the wake hook answers 404 for everyone.
func WithWakeToken(token string) Option {
	return func(rt *Router) { rt.wakeToken = token }
}

type appSleepResource struct {
	Enabled     bool `json:"enabled"`
	IdleMinutes int  `json:"idle_minutes"`
	Sleeping    bool `json:"sleeping"`
	// Since is when the app went to sleep, present only while it is asleep.
	Since *time.Time `json:"since,omitempty"`
	// WakeHold says why nothing may wake the sleeping app now, absent when it can wake.
	WakeHold *wakeHoldResource `json:"wake_hold,omitempty"`
	// HoldRequests is function mode: a request that wakes the app waits for it.
	HoldRequests bool `json:"hold_requests"`
	// HoldPageLoads makes a browser page load wait for the app instead of showing the waking page.
	HoldPageLoads bool `json:"hold_page_loads"`
	// WakingScreen is auto, never or always; hold_page_loads is false only for always.
	WakingScreen string `json:"waking_screen"`
	// Mode is deep (containers removed) or nap (paused, keeping their memory).
	Mode     string            `json:"mode"`
	Blockers []sleepItem       `json:"blockers"`
	Warnings []sleepItem       `json:"warnings"`
	Eligible bool              `json:"eligible"`
	Settings sleepSettings     `json:"settings"`
	PortWake sleepPortWake     `json:"port_wake"`
	Activity sleepActivityView `json:"activity"`
	// ColdStartMsP50 is the median wake time from sleep history, null with no wakes.
	ColdStartMsP50 *int64 `json:"cold_start_ms_p50"`
	// WakeTiming summarises the app's recent wakes; samples is 0 with no history.
	WakeTiming wakeTimingResource `json:"wake_timing"`
	// WakeBudgetMs is how long the proxy holds a request while this app wakes.
	WakeBudgetMs int64 `json:"wake_budget_ms"`
	// IdleLimits are the allowed and default idle minutes on this server.
	IdleLimits sleepIdleLimits `json:"idle_limits"`
	// AwakeSince is the last wake, or when sleep was turned on; absent while asleep or off.
	AwakeSince *time.Time `json:"awake_since,omitempty"`
	// MeasuredMemoryBytes is the use averaged before the last sleep (for a nap, what was freed), null when unknown.
	MeasuredMemoryBytes *int64 `json:"measured_memory_bytes"`
	// MeasuredCPUPercent is the CPU averaged before the last sleep, 100 per core, null when unknown.
	MeasuredCPUPercent *float64             `json:"measured_cpu_percent"`
	Savings7d          sleepSavingsResource `json:"savings_7d"`
	Savings30d         sleepSavingsResource `json:"savings_30d"`
	// Suggestion is set only on ?include=suggestion for an idle app that can sleep.
	Suggestion *sleepSuggestionResource `json:"suggestion,omitempty"`
	// EstimatedMemoryFreedBytes is deprecated: it mirrors measured_memory_bytes for older clients.
	EstimatedMemoryFreedBytes *int64 `json:"estimated_memory_freed_bytes"`
}

type wakeHoldResource struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

type appSleepRequest struct {
	IdleMinutes   int       `json:"idle_minutes"`
	HoldRequests  *bool     `json:"hold_requests,omitempty"`
	HoldPageLoads *bool     `json:"hold_page_loads,omitempty"`
	WakingScreen  *string   `json:"waking_screen,omitempty"`
	Mode          *string   `json:"mode,omitempty"`
	IgnorePaths   *[]string `json:"ignore_paths,omitempty"`
	PortWake      *bool     `json:"port_wake,omitempty"`
}

func toAppSleepResource(a store.AppSleep) appSleepResource {
	ignore := a.IgnorePaths
	if ignore == nil {
		ignore = []string{}
	}
	res := appSleepResource{
		Enabled: a.IdleMinutes > 0, IdleMinutes: a.IdleMinutes, Sleeping: a.Sleeping, HoldRequests: a.HoldRequests, HoldPageLoads: a.HoldPageLoads, WakingScreen: a.WakingScreen, Mode: a.Mode,
		Blockers: []sleepItem{}, Warnings: []sleepItem{}, PortWake: sleepPortWake{Ports: []int{}}, IdleLimits: currentIdleLimits(),
		Settings: sleepSettings{IdleMinutes: a.IdleMinutes, HoldRequests: a.HoldRequests, HoldPageLoads: a.HoldPageLoads, WakingScreen: a.WakingScreen, Mode: a.Mode, IgnorePaths: ignore, PortWake: a.PortWake},
	}
	if a.Sleeping {
		since := a.Since
		res.Since = &since
	}
	return res
}

func (rt *Router) handleGetAppSleep(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	a, err := rt.appSleep.GetAppSleep(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: get app sleep", err, slog.String("name", name))
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeJSON(w, http.StatusOK, toAppSleepResource(a))
		return
	} else if err != nil {
		rt.internalError(w, "api: get app sleep: load app", err, slog.String("name", name))
		return
	}
	fleet, err := rt.sleepFleet(r.Context())
	if err != nil {
		rt.internalError(w, "api: get app sleep: load fleet", err, slog.String("name", name))
		return
	}
	now := time.Now()
	res := rt.sleepResource(r.Context(), fleet, svc, a, now)
	if r.URL.Query().Get("include") == "suggestion" {
		res.Suggestion = rt.sleepSuggestion(r.Context(), svc, res, now)
	}
	writeJSON(w, http.StatusOK, res)
}

// handleSetAppSleep enables sleeping after idle_minutes without requests, or
// disables it with 0 (waking the app first if it is asleep).
func (rt *Router) handleSetAppSleep(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req appSleepRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if lo, hi := sleepIdleBounds(); req.IdleMinutes != 0 && (req.IdleMinutes < lo || req.IdleMinutes > hi) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("idle_minutes must be 0 (off) or between %d and %d", lo, hi))
		return
	}
	if req.Mode != nil && *req.Mode != store.SleepModeDeep && *req.Mode != store.SleepModeNap {
		writeError(w, http.StatusBadRequest, "mode must be deep or nap")
		return
	}
	if bad := validateWakingScreen(req.WakingScreen, req.HoldPageLoads); bad != "" {
		writeError(w, http.StatusBadRequest, bad)
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set app sleep: load app", err, slog.String("name", name))
		return
	}
	var ignorePaths []string
	if req.IgnorePaths != nil {
		var bad string
		if ignorePaths, bad = validateIgnorePaths(*req.IgnorePaths); bad != "" {
			writeError(w, http.StatusBadRequest, bad)
			return
		}
	}
	if req.IdleMinutes > 0 && !rt.sleepEnableAllowed(w, r, svc, req) {
		return
	}
	prev, _ := rt.appSleep.GetAppSleep(r.Context(), name)
	actor := rt.eventActor(r)
	if req.IdleMinutes == 0 {
		// One timestamp: companion wake events are matched to this app's by exact time.
		start := time.Now()
		woke, err := appsleep.Wake(r.Context(), rt.appSleep, rt.apps, rt.reconcileNudger, name, start)
		if isImportBusy(err) {
			writeImportBusy(w)
			return
		}
		if errors.Is(err, appsleep.ErrStartHeld) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			rt.internalError(w, "api: set app sleep: wake before disable", err, slog.String("name", name))
			return
		}
		if woke {
			rt.recordSleepEvent(r.Context(), appsleep.WokeEvent(name, store.SleepReasonManual, actor, prev.Since, start))
		}
	}
	if err := rt.appSleep.SetAppSleepIdle(r.Context(), name, req.IdleMinutes, time.Now()); err != nil {
		rt.internalError(w, "api: set app sleep", err, slog.String("name", name))
		return
	}
	switch {
	case req.IdleMinutes > 0 && prev.IdleMinutes == 0:
		rt.recordSleepEvent(r.Context(), store.SleepEvent{ServiceName: name, Kind: store.SleepEventEnabled, At: time.Now(), Reason: store.SleepReasonAPI, IdleMinutes: req.IdleMinutes, Actor: actor})
	case req.IdleMinutes == 0 && prev.IdleMinutes > 0:
		rt.recordSleepEvent(r.Context(), store.SleepEvent{ServiceName: name, Kind: store.SleepEventDisabled, At: time.Now(), Reason: store.SleepReasonAPI, Actor: actor})
	}
	if req.HoldRequests != nil && req.IdleMinutes > 0 {
		if err := rt.appSleep.SetAppSleepHold(r.Context(), name, *req.HoldRequests, time.Now()); err != nil {
			rt.internalError(w, "api: set app sleep hold", err, slog.String("name", name))
			return
		}
	}
	if req.HoldPageLoads != nil && req.IdleMinutes > 0 {
		if err := rt.appSleep.SetAppSleepHoldPages(r.Context(), name, *req.HoldPageLoads, time.Now()); err != nil {
			rt.internalError(w, "api: set app sleep hold pages", err, slog.String("name", name))
			return
		}
	}
	if req.WakingScreen != nil && req.IdleMinutes > 0 {
		if err := rt.appSleep.SetAppSleepWakingScreen(r.Context(), name, *req.WakingScreen, time.Now()); err != nil {
			rt.internalError(w, "api: set app sleep waking screen", err, slog.String("name", name))
			return
		}
	}
	if req.Mode != nil && req.IdleMinutes > 0 {
		if err := rt.appSleep.SetAppSleepMode(r.Context(), name, *req.Mode, time.Now()); err != nil {
			rt.internalError(w, "api: set app sleep mode", err, slog.String("name", name))
			return
		}
		if rt.reconcileNudger != nil {
			rt.reconcileNudger.Nudge()
		}
	}
	if req.IdleMinutes > 0 && (ignorePaths != nil || req.PortWake != nil) {
		if err := rt.appSleep.SetAppSleepOptions(r.Context(), name, ignorePaths, req.PortWake, time.Now()); err != nil {
			rt.internalError(w, "api: set app sleep options", err, slog.String("name", name))
			return
		}
	}
	if req.IdleMinutes > 0 && prev.IdleMinutes > 0 {
		rt.recordSleepChange(r.Context(), name, prev, actor)
	}
	rt.syncPortWake(r.Context())
	rt.writeSleepResource(w, r, svc)
}

// validateWakingScreen returns why the pair of waking page fields is refused, or "".
func validateWakingScreen(screen *string, holdPages *bool) string {
	if screen == nil {
		return ""
	}
	switch *screen {
	case store.WakingScreenAuto, store.WakingScreenNever, store.WakingScreenAlways:
	default:
		return "waking_screen must be auto, never or always"
	}
	if holdPages != nil && *holdPages == (*screen == store.WakingScreenAlways) {
		return "hold_page_loads contradicts waking_screen; send only waking_screen"
	}
	return ""
}

// sleepEnableAllowed refuses with 409 and the blockers when sleep cannot be
// turned on, judging the settings the request would leave in place.
func (rt *Router) sleepEnableAllowed(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, req appSleepRequest) bool {
	setting, _ := rt.appSleep.GetAppSleep(r.Context(), svc.Name)
	setting.IdleMinutes = req.IdleMinutes
	if req.PortWake != nil {
		setting.PortWake = *req.PortWake
	}
	if req.HoldRequests != nil {
		setting.HoldRequests = *req.HoldRequests
	}
	fleet, err := rt.sleepFleet(r.Context())
	if err != nil {
		rt.internalError(w, "api: set app sleep: load fleet", err, slog.String("name", svc.Name))
		return false
	}
	blockers := appsleep.Evaluate(fleet.Facts(svc, setting, rt.sleepPortWake)).Blockers
	if len(blockers) == 0 {
		return true
	}
	writeJSON(w, http.StatusConflict, sleepRefusal{Error: "sleep when idle cannot be turned on: " + blockers[0].Title, Blockers: toSleepItems(blockers)})
	return false
}

// writeSleepResource answers with the app's full, freshly computed sleep state.
func (rt *Router) writeSleepResource(w http.ResponseWriter, r *http.Request, svc *store.DesiredService) {
	a, _ := rt.appSleep.GetAppSleep(r.Context(), svc.Name)
	fleet, err := rt.sleepFleet(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, toAppSleepResource(a))
		return
	}
	writeJSON(w, http.StatusOK, rt.sleepResource(r.Context(), fleet, svc, a, time.Now()))
}

func (rt *Router) syncPortWake(ctx context.Context) {
	if s, ok := rt.sleepPortWake.(appsleep.PortSyncer); ok {
		s.Sync(ctx)
	}
}

// handleWakeApp starts a sleeping app now.
func (rt *Router) handleWakeApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if rt.retainedWakeBlocked(r.Context(), name) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if rt.spendCapped(r.Context(), name) {
		writeError(w, http.StatusConflict, "app is stopped by its spend cap; raise the limit or resume it from the budget")
		return
	}
	if code, detail, err := rt.wakeHold(r.Context(), name); err != nil {
		rt.internalError(w, "api: wake app: check hold", err, slog.String("name", name))
		return
	} else if code != "" {
		writeError(w, http.StatusConflict, detail)
		return
	}
	prev, _ := rt.appSleep.GetAppSleep(r.Context(), name)
	start := time.Now()
	woke, err := appsleep.Wake(r.Context(), rt.appSleep, rt.apps, rt.reconcileNudger, name, start)
	if isImportBusy(err) {
		writeImportBusy(w)
		return
	}
	if errors.Is(err, appsleep.ErrStartHeld) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		rt.recordSleepEvent(r.Context(), store.SleepEvent{ServiceName: name, Kind: store.SleepEventWakeFailed, At: start, Reason: store.SleepReasonManual, Detail: err.Error(), Actor: rt.eventActor(r)})
		if errors.Is(err, appsleep.ErrCapped) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		rt.internalError(w, "api: wake app", err, slog.String("name", name))
		return
	}
	if woke {
		id := rt.recordSleepEvent(r.Context(), appsleep.WokeEvent(name, store.SleepReasonManual, rt.eventActor(r), prev.Since, start))
		rt.watchWake(name, id, start, store.SleepReasonManual)
	}
	rt.syncPortWake(r.Context())
	if svc, err := rt.apps.GetDesiredService(r.Context(), name); err == nil {
		rt.writeSleepResource(w, r, svc)
		return
	}
	a, _ := rt.appSleep.GetAppSleep(r.Context(), name)
	writeJSON(w, http.StatusOK, toAppSleepResource(a))
}

// handleWakeHook is what the ingress wake route proxies to when a request hits
// a sleeping app. It answers 404 unless the shared token matches, so it cannot
// be used to start apps from outside.
func (rt *Router) handleWakeHook(w http.ResponseWriter, r *http.Request) {
	got := r.Header.Get(ingress.WakeTokenHeader)
	guessKey := clientIP(r)
	if allowed, _ := rt.wakeTokenGuess.allow(guessKey); !allowed {
		http.NotFound(w, r)
		return
	}
	if rt.wakeToken == "" || subtle.ConstantTimeCompare([]byte(got), []byte(rt.wakeToken)) != 1 {
		rt.wakeTokenGuess.recordFailure(guessKey)
		http.NotFound(w, r)
		return
	}
	routed := r.Header.Get(ingress.WakeAppHeader)
	appsleep.AwaitFallen(routed)
	name := appsleep.WakeTarget(r.Context(), rt.appSleep, rt.apps, routed)
	if rt.retainedWakeBlocked(r.Context(), name) {
		http.NotFound(w, r)
		return
	}
	if rt.spendCapped(r.Context(), name) {
		writeHeldDown(w)
		return
	}
	if code, detail, err := rt.wakeHold(r.Context(), name); err != nil || code != "" {
		if code == holdChangesPending {
			rt.recordHeldWake(r, name, appsleep.StartHeldError(detail))
		}
		writeHeldDown(w)
		return
	}
	if !looksLikeBrowserVisit(r) && rt.isDeployURLCopy(r.Context(), name) {
		writeSleepingNoWake(w)
		return
	}
	w.Header().Set(ingress.WakeHeldHeader, "1")
	// A stack member with no row of its own holds by the row whose sleep stopped it.
	setting := appsleep.HoldSettings(r.Context(), rt.appSleep, rt.apps, name)
	timing := rt.wakeTiming(r.Context(), name)
	cfg := appsleep.ConfigFromEnv(nil)
	hold := rt.holdWithStableWindow(r.Context(), name, cfg, cfg.HoldTimeout(timing.ReadyP95Ms))
	if secs := rt.tunableInt(r.Context(), runtimesettings.KeyAppSleepWakeWaitSeconds, "APP_SLEEP_WAKE_WAIT_SECONDS", 0); secs > 0 {
		hold = time.Duration(secs) * time.Second
	}
	// "always" shows a browser page load the waking page, whatever else would hold it.
	immediate := setting.WakingScreen == store.WakingScreenAlways && isBrowserPageLoad(r)
	fnHold := setting.HoldRequests && !immediate
	if fnHold {
		fnSettings := rt.loadFunctionSettings(r.Context(), name)
		lim := functions.LimitsFromEnv(nil)
		if t := lim.Timeout(fnSettings); t > 0 {
			hold = t
		}
		release, ok := rt.functionLimiter.Acquire(name, lim.Concurrency(fnSettings))
		if !ok {
			rt.logger.Warn("api: wake hook: function at max concurrency", slog.String("function", name))
			w.Header().Set("Retry-After", strconv.Itoa(wakeRetryAfterSeconds(timing)))
			writeError(w, http.StatusTooManyRequests, "function is at its concurrency limit")
			return
		}
		defer release()
	}
	// The route and the wake record keep the full window even when a page load waits less.
	fullHold := hold
	budget := rt.tunableDuration(r.Context(), runtimesettings.KeyAppSleepPageHoldBudget, "APP_SLEEP_PAGE_HOLD_BUDGET", appsleep.DefaultPageHoldBudget)
	never := !fnHold && setting.WakingScreen == store.WakingScreenNever
	// "never" shows a browser the real app; other callers can retry, so they wait less.
	neverOther := never && !isBrowserPageLoad(r)
	holdAll := fnHold || never
	pageHold := !holdAll && !immediate && holdsPageLoad(r, setting, timing, budget)
	if pageHold || neverOther {
		hold = min(hold, budget)
	}
	wait := holdAll || pageHold
	if wait {
		gate := &rt.wakeWaiters
		maxWaiters := rt.tunableInt(r.Context(), runtimesettings.KeyAppSleepMaxWaiters, "APP_SLEEP_MAX_WAITERS", 200)
		switch {
		case pageHold:
			gate = &rt.wakePageWaiters
			maxWaiters = rt.tunableInt(r.Context(), runtimesettings.KeyAppSleepPageMaxWaiters, "APP_SLEEP_PAGE_MAX_WAITERS", appsleep.DefaultPageMaxWaiters)
		case neverOther:
			gate = &rt.wakeOtherWaiters
			maxWaiters = rt.tunableInt(r.Context(), runtimesettings.KeyAppSleepNeverMaxWaiters, "APP_SLEEP_NEVER_MAX_WAITERS", appsleep.DefaultPageMaxWaiters)
		}
		// A held call's replay is paired for as long as the hold can last.
		ingress.SetWakePairLimits(fullHold+wakeIngressSettle, maxWaiters)
		release, ok := gate.Acquire(name, maxWaiters)
		switch {
		case ok:
			defer release()
		case fnHold:
			w.Header().Set("Retry-After", strconv.Itoa(wakeRetryAfterSeconds(timing)))
			writeError(w, http.StatusServiceUnavailable, "too many requests are waiting for this app to wake")
			return
		default:
			// Over the cap the app still wakes, and this caller gets the waking response.
			wait = false
		}
	}
	start := time.Now()
	woke, err := appsleep.Wake(r.Context(), rt.appSleep, rt.apps, rt.reconcileNudger, name, start)
	if isImportBusy(err) {
		writeImportBusy(w)
		return
	}
	if errors.Is(err, appsleep.ErrStartHeld) {
		rt.recordHeldWake(r, name, err)
		writeHeldDown(w)
		return
	}
	var eventID int64
	switch {
	case err != nil:
		rt.logger.Error("api: wake hook", slog.String("app", name), slog.String("error", err.Error()))
		e := wakeRequestEvent(r, name, setting.Since, start)
		e.Kind, e.Detail = store.SleepEventWakeFailed, err.Error()
		rt.recordSleepEvent(r.Context(), e)
	case woke:
		eventID = rt.recordSleepEvent(r.Context(), wakeRequestEvent(r, name, setting.Since, start))
	}
	// A request that arrives while the wake is already running is held too, up
	// to what is left of the hold window, not answered with the waking page.
	wakeStart, remaining := start, hold
	if !setting.Sleeping && !setting.Since.IsZero() {
		wakeStart = setting.Since
		remaining = hold - start.Sub(setting.Since)
	}
	holding := wait && err == nil && remaining > 0 && (setting.Sleeping || start.Sub(setting.Since) < hold)
	if holding {
		// The wake route must outlive this hold, or its later requests fall to the 503 page.
		appsleep.Routes.HoldUntil(routed, wakeStart.Add(fullHold))
		phases, ready := rt.awaitSharedReady(r.Context(), wakeWatchKey{app: name, routed: routed}, r.Host, wakeStart, remaining, cfg.WakeProbeInterval)
		// A client that gave up must not lose the wake's record: the app is still starting.
		ctx := context.WithoutCancel(r.Context())
		rt.recordWakePhases(ctx, eventID, phases)
		rt.finishWake(ctx, name, eventID, wakeStart, fullHold, ready, store.SleepReasonRequest)
		if ready {
			rt.markWakeReleased(ctx, eventID, wakeStart)
			if loc := wakeRedirectURL(r); loc != "" {
				w.Header().Set("Cache-Control", "no-store")
				http.Redirect(w, r, loc, http.StatusTemporaryRedirect)
				return
			}
		}
	} else {
		rt.watchWake(name, eventID, start, store.SleepReasonRequest)
	}
	rt.writeWakingResponse(w, r, name, timing)
}

// wakeIngressSettle lets the ingress route settle after the app is ready. A
// variable so tests can shorten it.
var wakeIngressSettle = 200 * time.Millisecond

// readyPassReader is the reconcile engine's view of a controller's latest pass.
type readyPassReader interface {
	ReadyPassAfter(name string, since time.Time) (time.Time, bool)
}

// holdUntilReady waits up to timeout for the app to be Ready in a pass that
// began after since, then for an ingress pass after that, then for host's
// backend to answer, then a brief settle. false means it timed out.
func (rt *Router) holdUntilReady(ctx context.Context, name, host string, since time.Time, timeout, poll time.Duration) (wakePhases, bool) {
	return rt.pollUntilReady(ctx, name, host, since, timeout, poll, func(wakePhases) {})
}

// pollUntilReady is holdUntilReady reporting the app-ready phase as soon as it is known.
func (rt *Router) pollUntilReady(ctx context.Context, name, host string, since time.Time, timeout, poll time.Duration, note func(wakePhases)) (wakePhases, bool) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	var readyAt time.Time
	var mark uint64
	var phases wakePhases
	for {
		if readyAt.IsZero() {
			if readyAt = rt.appReadyAfter(ctx, name, since); !readyAt.IsZero() {
				ms := max(readyAt.Sub(since).Milliseconds(), 0)
				phases.appReadyMs = &ms
				note(phases)
				mark = ingress.PassMark()
				rt.nudgeReconciler()
			}
		} else if routed := rt.routedAfter(ctx, readyAt, mark); !routed.IsZero() && rt.backendServing(ctx, host) {
			ms := max(routed.Sub(readyAt).Milliseconds(), 0)
			phases.routeMs = &ms
			select {
			case <-time.After(wakeIngressSettle):
				return phases, true
			case <-ctx.Done():
				return phases, false
			}
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return phases, false
		}
	}
}

// appReadyAfter asks the engine first: a Ready verdict equal to the one before
// the sleep is never rewritten, so the stored condition alone can miss it.
func (rt *Router) appReadyAfter(ctx context.Context, name string, since time.Time) time.Time {
	if v, ok := rt.reconcileNudger.(readyPassReader); ok {
		if at, ok := v.ReadyPassAfter(applicationControllerName(name), since); ok {
			return at
		}
	}
	return rt.readyConditionAfter(ctx, applicationControllerName(name), since)
}

// routedAfter is when an ingress pass begun after readiness was applied, or the zero time.
func (rt *Router) routedAfter(ctx context.Context, readyAt time.Time, mark uint64) time.Time {
	if mark > 0 && ingress.AppliedAfter(mark) {
		return time.Now()
	}
	return rt.readyConditionAfter(ctx, wakeIngressController, readyAt)
}

// backendServing reports whether host's live route reaches a backend that
// answers HTTP. A host the ingress does not route plainly is not gated.
func (rt *Router) backendServing(ctx context.Context, host string) bool {
	if host == "" {
		return true
	}
	dial, known := ingress.BackendFor(host)
	if !known {
		return true
	}
	if dial == "" {
		return false
	}
	return wakeBackendProbe(ctx, dial, host)
}

// wakeBackendProbe sends one HEAD to dial, bounded by the hold: any HTTP answer
// means the app listens. A port proxy accepts and then closes when nothing listens behind it.
var wakeBackendProbe = func(ctx context.Context, dial, host string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "http://"+dial+"/", nil)
	if err != nil {
		return false
	}
	req.Host = host
	c := &http.Client{Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return true
}

// wakeIngressController is the ingress reconciler's condition name.
const wakeIngressController = "ingress"

// readyConditionAfter returns when controller last recorded a Ready=True
// condition if that is after since, else the zero time.
func (rt *Router) readyConditionAfter(ctx context.Context, controller string, since time.Time) time.Time {
	conds, err := rt.deploys.GetConditions(ctx, controller)
	if err != nil {
		return time.Time{}
	}
	for _, c := range conds {
		if c.Type == reconcile.ConditionTypeReady && c.Status == reconcile.ConditionTrue && c.LastTransitionTime.After(since) {
			return c.LastTransitionTime
		}
	}
	return time.Time{}
}

// wakeRedirectURL rebuilds the URL the client originally asked for. 307 keeps
// the method and body, so a POST to a sleeping function is replayed as is.
func wakeRedirectURL(r *http.Request) string {
	uri := r.Header.Get(ingress.WakeURIHeader)
	if uri == "" || !strings.HasPrefix(uri, "/") || strings.HasPrefix(uri, "//") {
		return ""
	}
	scheme := "https"
	if r.Header.Get("X-Forwarded-Proto") == "http" {
		scheme = "http"
	}
	return scheme + "://" + r.Host + uri
}

// handleSleepAppNow puts an app with sleep-when-idle on to sleep without
// waiting for the idle time.
func (rt *Router) handleSleepAppNow(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: sleep app now: load app", err, slog.String("name", name))
		return
	}
	a, err := rt.appSleep.GetAppSleep(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: sleep app now: load setting", err, slog.String("name", name))
		return
	}
	if a.IdleMinutes == 0 {
		writeError(w, http.StatusConflict, "turn on sleep when idle for this app first")
		return
	}
	fleet, err := rt.sleepFleet(r.Context())
	if err != nil {
		rt.internalError(w, "api: sleep app now: load fleet", err, slog.String("name", name))
		return
	}
	if blockers := appsleep.Evaluate(fleet.Facts(svc, a, rt.sleepPortWake)).Blockers; len(blockers) > 0 {
		writeJSON(w, http.StatusConflict, sleepRefusal{Error: "this app cannot sleep: " + blockers[0].Title, Blockers: toSleepItems(blockers)})
		return
	}
	if svc.Suspended {
		writeError(w, http.StatusConflict, "the app is already stopped")
		return
	}
	now := time.Now()
	base := store.SleepEvent{At: now, Reason: store.SleepReasonManual, Actor: rt.eventActor(r)}
	measure := func(ctx context.Context, m *store.DesiredService) appsleep.Usage {
		return rt.measureSleepUsage(ctx, m.Name, m.Replicas, now)
	}
	if err := appsleep.SleepRecorded(r.Context(), rt.appSleep, rt.apps, rt.reconcileNudger, rt.sleepEvents(), rt.logger, name, base, measure); err != nil {
		rt.internalError(w, "api: sleep app now", err, slog.String("name", name))
		return
	}
	rt.writeSleepResource(w, r, svc)
}

// recordSleepChange adds a history row naming each setting that differs from
// prev while sleep stays on; turning sleep on or off has its own rows.
func (rt *Router) recordSleepChange(ctx context.Context, name string, prev store.AppSleep, actor string) {
	cur, err := rt.appSleep.GetAppSleep(ctx, name)
	if err != nil {
		rt.logger.Warn("api: read app sleep after change", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	parts := sleepSettingChanges(prev, cur)
	if len(parts) == 0 {
		return
	}
	rt.recordSleepEvent(ctx, store.SleepEvent{ServiceName: name, Kind: store.SleepEventChanged, At: time.Now(), Reason: store.SleepReasonAPI, IdleMinutes: cur.IdleMinutes, Actor: actor, Detail: strings.Join(parts, ", ")})
}

// sleepSettingChanges lists "setting: new value" for each sleep setting that differs.
func sleepSettingChanges(prev, cur store.AppSleep) []string {
	var parts []string
	if cur.IdleMinutes != prev.IdleMinutes {
		parts = append(parts, fmt.Sprintf("idle minutes: %d", cur.IdleMinutes))
	}
	if cur.Mode != prev.Mode {
		parts = append(parts, "mode: "+cur.Mode)
	}
	if cur.WakingScreen != prev.WakingScreen {
		parts = append(parts, "waking screen: "+cur.WakingScreen)
	} else if cur.HoldPageLoads != prev.HoldPageLoads {
		// The waking screen implies the page hold, so only a standalone flip is named.
		parts = append(parts, "hold page loads: "+onOff(cur.HoldPageLoads))
	}
	if cur.HoldRequests != prev.HoldRequests {
		parts = append(parts, "hold requests: "+onOff(cur.HoldRequests))
	}
	if !slices.Equal(cur.IgnorePaths, prev.IgnorePaths) {
		parts = append(parts, "ignored paths: "+ignorePathsLabel(cur.IgnorePaths))
	}
	if cur.PortWake != prev.PortWake {
		parts = append(parts, "port wake: "+onOff(cur.PortWake))
	}
	return parts
}

func ignorePathsLabel(paths []string) string {
	if paths == nil {
		return "default"
	}
	if len(paths) == 0 {
		return "none"
	}
	return strings.Join(paths, " ")
}

// undoAppSleep is the sleep setting a delete keeps for undo, nil when the app never sleeps.
func (rt *Router) undoAppSleep(ctx context.Context, name string) *store.AppSleep {
	s, err := rt.appSleep.GetAppSleep(ctx, name)
	if err != nil {
		rt.logger.Warn("api: delete app: read sleep setting for undo failed", slog.String("name", name), slog.String("error", err.Error()))
		return nil
	}
	if s.IdleMinutes <= 0 {
		return nil
	}
	return &s
}

// restoreAppSleep puts a deleted app's sleep and function mode settings back, awake.
func (rt *Router) restoreAppSleep(ctx context.Context, name string, s *store.AppSleep) {
	if s == nil {
		return
	}
	now := time.Now()
	err := rt.appSleep.SetAppSleepIdle(ctx, name, s.IdleMinutes, now)
	if err == nil {
		err = errors.Join(
			rt.appSleep.SetAppSleepHold(ctx, name, s.HoldRequests, now),
			rt.appSleep.SetAppSleepWakingScreen(ctx, name, s.WakingScreen, now),
			rt.appSleep.SetAppSleepMode(ctx, name, s.Mode, now),
			rt.appSleep.SetAppSleepOptions(ctx, name, s.IgnorePaths, &s.PortWake, now),
		)
	}
	if err != nil {
		rt.logger.Warn("api: restore app: sleep settings were not restored", slog.String("name", name), slog.String("error", err.Error()))
	}
}
