package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const errCodeDefaultAppNotApplied = "default_app_not_applied"

type ingressDefaultAppResource struct {
	// App is the configured name, empty when off.
	App    string `json:"app"`
	Source string `json:"source"`
	// Routed is true when the running ingress sends unmatched requests to App.
	Routed bool `json:"routed"`
	// Verified is true when an ingress pass confirmed this answer.
	Verified bool   `json:"verified"`
	Reason   string `json:"reason"`
	// PlainHTTP is false when only HTTPS reaches the app.
	PlainHTTP bool     `json:"plain_http"`
	URLs      []string `json:"urls"`
	Notes     []string `json:"notes"`
}

type ingressDefaultAppRequest struct {
	App              string `json:"app"`
	ConfirmWeakening bool   `json:"confirm_weakening"`
}

// guardDefaultApp refuses a default app that cannot exist beside the dashboard
// on the server address, in either order of saving.
func (rt *Router) guardDefaultApp(ctx context.Context, key, canonical string) error {
	// ref: f629f247da6f
	invalid := func(msg string) error { return &runtimesettings.ValidationError{Key: key, Message: msg} }
	switch key {
	case runtimesettings.KeyIngressDefaultApp:
		if canonical == "" {
			return nil
		}
		if mode := rt.runtimeSettings.IPHosting(ctx); mode != runtimesettings.IPHostingOff {
			return invalid("ingress.ip_hosting is " + mode + ", so the server's address serves the dashboard; set it to off before choosing a default app, and keep another way to reach the dashboard")
		}
		svc, err := rt.apps.GetDesiredService(ctx, canonical)
		if errors.Is(err, store.ErrServiceNotFound) || (err == nil && (svc == nil || store.IsCanaryService(canonical))) {
			return invalid("there is no app named " + canonical)
		}
		if err != nil {
			return fmt.Errorf("api: load default app: %w", err)
		}
		if !ingress.ServesHTTP(*svc) {
			return invalid("app " + canonical + " serves no HTTP port")
		}
	case runtimesettings.KeyIngressIPHosting:
		if app := rt.runtimeSettings.String(ctx, runtimesettings.KeyIngressDefaultApp); canonical != runtimesettings.IPHostingOff && app != "" {
			return invalid("app " + app + " is the default app on the server's address; clear ingress.default_app before serving the dashboard there")
		}
	}
	return nil
}

func (rt *Router) defaultAppResource(ctx context.Context) ingressDefaultAppResource {
	app := rt.runtimeSettings.String(ctx, runtimesettings.KeyIngressDefaultApp)
	res := ingressDefaultAppResource{App: app, Source: rt.runtimeSettings.Source(ctx, runtimesettings.KeyIngressDefaultApp), URLs: []string{}, Notes: []string{}}
	if app == "" {
		res.Verified = true
		return res
	}
	httpPort, httpsPort := portOf(rt.ingressHTTPListenAddr()), rt.ingressHTTPSPort()
	st, ok := ingress.CurrentDefaultAppState()
	switch {
	case !ok || st.App != app:
		res.Reason = "waiting for the next ingress pass"
	default:
		res.Verified, res.Routed, res.Reason, res.PlainHTTP = true, st.Routed, st.Reason, st.HTTP
	}
	if res.Routed {
		for _, ip := range st.Addresses {
			if res.PlainHTTP {
				res.URLs = append(res.URLs, urlOnPort("http", ip, httpPort, 80))
			}
			if st.HTTPS {
				res.URLs = append(res.URLs, urlOnPort("https", ip, httpsPort, 443))
			}
		}
	}
	res.Notes = append(res.Notes,
		"anyone who can reach this server's address can open "+app+"; the access controls on its domains apply",
		"hostnames with no certificate cannot be served over HTTPS, and the certificate for an address warns in browsers until it is publicly issued or you trust this server's CA (settings ingress ca)",
		"the ingress removes the dashboard's sign-in cookies from requests to "+app+" here and drops responses that set them, so cookies with those names do not work for it",
		"not covered: scripts in "+app+"'s pages can still set cookies for this address and send requests to a dashboard on another port of it, and a port published past the ingress still receives the dashboard's cookies, so give the dashboard its own domain")
	if httpPort != 80 || httpsPort != 443 {
		res.Notes = append(res.Notes, fmt.Sprintf("the built-in ingress listens on %d and %d, not 80 and 443, so another proxy decides what reaches it", httpPort, httpsPort))
	}
	return res
}

func urlOnPort(scheme, host string, port, standard int) string {
	if port != 0 && port != standard {
		host = net.JoinHostPort(host, strconv.Itoa(port))
	}
	return scheme + "://" + host
}

func (rt *Router) handleGetDefaultApp(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	writeJSON(w, http.StatusOK, rt.defaultAppResource(r.Context()))
}

// handlePutDefaultApp saves the default app, waits for the ingress to apply it
// and puts the previous value back when it does not route.
func (rt *Router) handlePutDefaultApp(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	var req ingressDefaultAppRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	name := strings.TrimSpace(req.App)
	if name == "" {
		writeError(w, http.StatusBadRequest, "app is required; use DELETE to turn the default app off")
		return
	}
	rt.switchDefaultApp(w, r, name, req.ConfirmWeakening)
}

func (rt *Router) handleClearDefaultApp(w http.ResponseWriter, r *http.Request) {
	if !rt.runtimeSettingsOr501(w) {
		return
	}
	rt.switchDefaultApp(w, r, "", false)
}

func (rt *Router) switchDefaultApp(w http.ResponseWriter, r *http.Request, name string, confirmed bool) {
	const key = runtimesettings.KeyIngressDefaultApp
	// Turning it off never waits behind a pending switch, whose revert then leaves it off.
	if name != "" {
		rt.defaultAppMu.Lock()
		defer rt.defaultAppMu.Unlock()
	}
	ctx := r.Context()
	value, err := json.Marshal(name)
	if err != nil {
		rt.internalError(w, "api: default app", err)
		return
	}
	if _, err := rt.runtimeSettings.ValidateForWrite(ctx, key, value, runtimesettings.WriteOptions{ConfirmWeakening: confirmed}); err != nil {
		if errors.Is(err, runtimesettings.ErrWeakeningNotConfirmed) {
			writeJSON(w, http.StatusBadRequest, runtimeSettingError{
				Error: "this exposes app " + name + " to anyone who requests the server's IP address or an unclaimed hostname; send confirm_weakening: true to proceed",
				Code:  errCodeConfirmRequired, Field: "confirm_weakening",
			})
			return
		}
		rt.writeSettingError(w, "api: default app", err)
		return
	}
	always := func(runtimesettings.Setting) bool { return true }
	before, after, _, err := rt.runtimeSettings.ReplaceIf(ctx, key, always, value, rt.eventActor(r))
	if err != nil {
		rt.writeSettingError(w, "api: default app", err)
		return
	}
	// Marked after the save, so only a pass that can see the new value counts.
	mark := ingress.PassMark()
	rt.recordSettingChange(r, before, after)
	rt.nudgeReconciler()
	if rt.reconcileNudger == nil {
		writeJSON(w, http.StatusOK, rt.defaultAppResource(ctx))
		return
	}
	wait := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyIngressDefaultAppApplyWait)
	wctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	applied := ingress.WaitApplied(wctx, mark)
	if name == "" {
		// Turning it off is never undone: a slow ingress catches up on its own.
		res := rt.defaultAppResource(ctx)
		res.Verified = applied
		if !applied {
			res.Reason = "saved, but the ingress has not applied it yet"
		}
		writeJSON(w, http.StatusOK, res)
		return
	}
	why := "the ingress did not apply it within " + wait.String()
	if applied {
		st, ok := ingress.CurrentDefaultAppState()
		if ok && st.App == name && st.Routed {
			writeJSON(w, http.StatusOK, rt.defaultAppResource(ctx))
			return
		}
		if why = st.Reason; why == "" {
			why = "the ingress pass did not pick up the change"
		}
	}
	// The caller may be gone, but an unverified exposure must still be undone.
	outcome := "default app not changed, the previous value was restored: "
	if !rt.revertDefaultApp(r.WithContext(context.WithoutCancel(ctx)), before, after) {
		outcome = "default app not applied, and the previous value was not restored (the setting changed meanwhile, or the restore failed): "
	}
	writeCodedError(w, http.StatusConflict, errCodeDefaultAppNotApplied, outcome+why)
}

// revertDefaultApp puts before back only while after is still in force, so a
// later change, such as turning it off, is never undone.
func (rt *Router) revertDefaultApp(r *http.Request, before, after runtimesettings.Setting) bool {
	ctx, key := r.Context(), runtimesettings.KeyIngressDefaultApp
	unchanged := func(cur runtimesettings.Setting) bool { return sameWrite(cur, after) }
	var previous json.RawMessage
	if before.Source == runtimesettings.SourceSaved {
		previous = before.Value
	}
	_, restored, ok, err := rt.runtimeSettings.ReplaceIf(ctx, key, unchanged, previous, rt.eventActor(r))
	if err != nil {
		// The previous value no longer validates, so off is the safe fallback.
		_, restored, ok, err = rt.runtimeSettings.ReplaceIf(ctx, key, unchanged, json.RawMessage(`""`), rt.eventActor(r))
	}
	if err != nil {
		rt.logger.Error("api: revert default app failed", slog.String("error", err.Error()))
		return false
	}
	if !ok {
		return false
	}
	rt.recordSettingChange(r, after, restored)
	rt.nudgeReconciler()
	return true
}

func sameWrite(a, b runtimesettings.Setting) bool {
	sameTime := (a.UpdatedAt == nil) == (b.UpdatedAt == nil) && (a.UpdatedAt == nil || a.UpdatedAt.Equal(*b.UpdatedAt))
	return sameTime && a.Source == b.Source && a.UpdatedBy == b.UpdatedBy && bytes.Equal(a.Value, b.Value)
}

// ForgetDefaultApp turns the default app off when it names an app that is gone,
// so a later app of that name never inherits the exposure. With seeded, a name
// coming from the environment is covered by a saved empty value.
func (rt *Router) ForgetDefaultApp(ctx context.Context, name, why string, seeded bool) error {
	const key = runtimesettings.KeyIngressDefaultApp
	if rt.runtimeSettings == nil || name == "" {
		return nil
	}
	// Cheap check first: most deletes are not the default app.
	if rt.runtimeSettings.String(ctx, key) != name {
		return nil
	}
	names := func(cur runtimesettings.Setting) bool {
		var v string
		return json.Unmarshal(cur.Value, &v) == nil && v == name && (seeded || cur.Source == runtimesettings.SourceSaved)
	}
	before, after, ok, err := rt.runtimeSettings.ReplaceIf(ctx, key, names, json.RawMessage(`""`), "system")
	if err != nil {
		return fmt.Errorf("api: clear default app %q: %w", name, err)
	}
	if !ok {
		return nil
	}
	rt.logger.Warn("api: cleared the default app", slog.String("app", name), slog.String("reason", why))
	rt.auditDefaultAppCleared(ctx, why, before, after)
	return nil
}

func (rt *Router) auditDefaultAppCleared(ctx context.Context, why string, before, after runtimesettings.Setting) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: default app audit id failed", slog.String("error", err.Error()))
		return
	}
	detail, _ := json.Marshal(runtimeSettingChange{Key: after.Key, Old: before.Value, New: after.Value})
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "default-app", ActorName: why, Ability: AbilityRoot,
		Method: http.MethodPut, Path: runtimeSettingsPathPrefix + after.Key, StatusCode: http.StatusOK,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: AuditActionSettingsChange, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: save default app audit failed", slog.String("error", err.Error()))
	}
}

// forgetDeletedDefaultApp runs on every app removal; the delete itself stands if it fails.
func (rt *Router) forgetDeletedDefaultApp(ctx context.Context, name string) {
	if err := rt.ForgetDefaultApp(context.WithoutCancel(ctx), name, "app deleted", true); err != nil {
		rt.logger.Error("api: delete app: default app setting not cleared", slog.String("app", name), slog.String("error", err.Error()))
	}
}
