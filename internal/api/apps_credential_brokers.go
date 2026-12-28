package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/credbroker"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// AppBrokerStore is the persistence the credential broker routes need.
type AppBrokerStore interface {
	ListAppBrokers(ctx context.Context, app string) ([]store.AppBroker, error)
	UpsertAppBroker(ctx context.Context, b store.AppBroker, now time.Time) error
	DeleteAppBroker(ctx context.Context, app, name string) error
}

// WithAppBrokers enables the per-app credential broker routes.
func WithAppBrokers(s AppBrokerStore) Option {
	// ref: b3d4c5ed3945
	return func(rt *Router) { rt.appBrokers = s }
}

// brokerResource is the wire shape. It names the secret but never carries a value.
type brokerResource struct {
	Name        string `json:"name"`
	Upstream    string `json:"upstream"`
	Header      string `json:"header"`
	ValuePrefix string `json:"value_prefix,omitempty"`
	SecretName  string `json:"stored_key"`
	BaseURLEnv  string `json:"base_url_env,omitempty"`
	KeyEnv      string `json:"key_env,omitempty"`
}

type brokerListResource struct {
	AppName string           `json:"app_name"`
	Routes  []brokerResource `json:"routes"`
}

func brokerResourceFrom(b store.AppBroker) brokerResource {
	return brokerResource{Name: b.Name, Upstream: b.Upstream, Header: b.Header, ValuePrefix: b.ValuePrefix, SecretName: b.SecretName, BaseURLEnv: b.BaseURLEnv, KeyEnv: b.KeyEnv}
}

var brokerEnvNameRe = lazyre.New(`^[A-Z_][A-Z0-9_]{0,63}$`)

// handleListAppBrokers lists an app's credential broker routes. It names each secret and never returns a value.
func (rt *Router) handleListAppBrokers(w http.ResponseWriter, r *http.Request) {
	if rt.appBrokers == nil {
		writeError(w, http.StatusNotImplemented, "credential brokers are not configured")
		return
	}
	name := r.PathValue("name")
	rows, err := rt.appBrokers.ListAppBrokers(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list credential brokers failed", err, slog.String("name", name))
		return
	}
	out := brokerListResource{AppName: name, Routes: make([]brokerResource, len(rows))}
	for i, b := range rows {
		out.Routes[i] = brokerResourceFrom(b)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetAppBroker adds or replaces one credential broker route after the upstream and header pass the decider.
func (rt *Router) handleSetAppBroker(w http.ResponseWriter, r *http.Request) {
	if rt.appBrokers == nil || rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "credential brokers are not configured")
		return
	}
	app := r.PathValue("name")
	if refuseReservedApp(w, app) {
		return
	}
	req, ok := decodeJSON[brokerResource](w, r, 1<<16)
	if !ok {
		return
	}
	if !credbroker.NameRe.MatchString(req.Name) {
		writeError(w, http.StatusBadRequest, "name must be lowercase letters, digits and dashes")
		return
	}
	if _, err := core.DecideBrokerRoute(core.BrokerRoute{Upstream: req.Upstream, Header: req.Header}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.ContainsAny(req.ValuePrefix, "\r\n\x00") || len(req.ValuePrefix) > 64 {
		writeError(w, http.StatusBadRequest, "value_prefix is invalid")
		return
	}
	for _, e := range []string{req.BaseURLEnv, req.KeyEnv} {
		if e != "" && !brokerEnvNameRe.MatchString(e) {
			writeError(w, http.StatusBadRequest, "env variable names must be upper case letters, digits and underscores")
			return
		}
	}
	if req.SecretName == "" {
		writeError(w, http.StatusBadRequest, "stored_key is required")
		return
	}
	// Held until the route is saved, so a rename cannot move the key in between.
	defer lockAppName(app)()
	svc, err := rt.apps.GetDesiredService(r.Context(), app)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set credential broker: load app failed", err, slog.String("name", app))
		return
	}
	// The app must never hold the value it is meant not to see.
	for _, ref := range svc.SecretEnv {
		if ref.Name == req.SecretName && req.KeyEnv != ref.Name {
			writeError(w, http.StatusConflict, "this secret is also an env secret of the app: set key_env to \""+ref.Name+"\" (CLI: --key-env "+ref.Name+") to keep it as the placeholder variable, or remove it from the app env first")
			return
		}
	}
	if ok, err := rt.secrets.Exists(r.Context(), app, req.SecretName); err != nil {
		rt.internalError(w, "api: set credential broker: check secret failed", err, slog.String("name", app))
		return
	} else if !ok {
		writeError(w, http.StatusBadRequest, "secret does not exist for this app")
		return
	}
	// Creating a route or moving its upstream decides where the key is sent, so write:sensitive alone is not enough.
	rows, err := rt.appBrokers.ListAppBrokers(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: set credential broker: list routes failed", err, slog.String("name", app))
		return
	}
	oldUpstream, exists := "", false
	for _, row := range rows {
		if row.Name == req.Name {
			oldUpstream, exists = row.Upstream, true
		}
	}
	if (!exists || oldUpstream != req.Upstream) && !rt.callerHasAbility(r, AbilityReadSensitive) {
		writeError(w, http.StatusForbidden, "creating a route or changing its upstream needs read:sensitive")
		return
	}
	if !exists || oldUpstream != req.Upstream {
		rt.auditBrokerUpstream(r, app, req.Name, oldUpstream, req.Upstream)
	}
	b := store.AppBroker{App: app, Name: req.Name, Upstream: req.Upstream, Header: req.Header, ValuePrefix: req.ValuePrefix, SecretName: req.SecretName, BaseURLEnv: req.BaseURLEnv, KeyEnv: req.KeyEnv}
	if err := rt.appBrokers.UpsertAppBroker(r.Context(), b, time.Now().UTC()); err != nil {
		rt.internalError(w, "api: set credential broker failed", err, slog.String("name", app))
		return
	}
	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, brokerResourceFrom(b))
}

// auditBrokerUpstream records where a brokered key was pointed before and after, hosts only.
func (rt *Router) auditBrokerUpstream(r *http.Request, app, route, oldUp, newUp string) {
	ptype, pid, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.logger.Warn("api: audit credential broker upstream: resolve caller failed", slog.String("name", app), slog.String("error", err.Error()))
		return
	}
	rt.auditSignIn(r.Context(), r, signInActor{kind: ptype, id: pid, name: pid}, "credential_broker.upstream_set",
		"/api/v1/apps/"+app+"/credential-brokers route="+route+" from="+upstreamHost(oldUp)+" to="+upstreamHost(newUp), http.StatusOK)
}

func upstreamHost(raw string) string {
	if raw == "" {
		return "none"
	}
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return "invalid"
}

// handleDeleteAppBroker removes one credential broker route, restoring plain behavior for that upstream.
func (rt *Router) handleDeleteAppBroker(w http.ResponseWriter, r *http.Request) {
	if rt.appBrokers == nil {
		writeError(w, http.StatusNotImplemented, "credential brokers are not configured")
		return
	}
	app := r.PathValue("name")
	err := rt.appBrokers.DeleteAppBroker(r.Context(), app, r.PathValue("route"))
	if errors.Is(err, store.ErrBrokerNotFound) {
		writeError(w, http.StatusNotFound, "credential broker route not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete credential broker failed", err, slog.String("name", app))
		return
	}
	rt.nudgeReconciler()
	w.WriteHeader(http.StatusNoContent)
}
