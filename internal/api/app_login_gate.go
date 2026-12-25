package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/store"
)

// appLoginGateResource is the wire shape for GET/PUT .../login-gate.
type appLoginGateResource struct {
	App     string `json:"app"`
	Enabled bool   `json:"enabled"`
	// Allow is "app_viewers" or "admins".
	Allow string `json:"allow"`
	// SetupHold is true while an install keeps the app closed until its setup is done.
	SetupHold        bool       `json:"setup_hold,omitempty"`
	InheritedFrom    string     `json:"inherited_from,omitempty"`
	Domains          []string   `json:"domains"`
	Warnings         []string   `json:"warnings"`
	BuiltinAvailable bool       `json:"builtin_available"`
	UpdatedAt        *time.Time `json:"updated_at,omitempty"`
}

type setAppLoginGateRequest struct {
	Enabled bool   `json:"enabled"`
	Allow   string `json:"allow"`
}

func (rt *Router) loginGateAvailable(ctx context.Context) bool {
	// ref: b69f3d19e2d3
	if rt.gate == nil || rt.gateSecret == "" {
		return false
	}
	base, err := rt.controlPlaneBaseURL(ctx)
	return err == nil && base != ""
}

// loginGateBypasses names the ways an app is reachable without the ingress.
func loginGateBypasses(svc *store.DesiredService, streams []store.AppStream) []string {
	out := []string{}
	addr, err := bindaddr.Resolve(svc.BindAddress)
	if ip := net.ParseIP(addr); err != nil || ip == nil || !ip.IsLoopback() {
		out = append(out, "bind_address is not private: the app port is reachable without signing in")
	}
	if len(svc.PublishedPorts) > 0 {
		out = append(out, "published_ports are reachable without signing in")
	}
	for _, s := range streams {
		if svc.Port == 0 || s.ContainerPort == svc.Port {
			out = append(out, fmt.Sprintf("stream on host port %d targets the HTTP port: it is not routed while sign-in is on", s.HostPort))
			continue
		}
		out = append(out, fmt.Sprintf("stream on host port %d is reachable without signing in", s.HostPort))
	}
	return out
}

// forwardSkipsLoginGate reports whether a forwarder on domain to app would pass its sign-in by.
func (rt *Router) forwardSkipsLoginGate(ctx context.Context, domain, app string) (bool, error) {
	if rt.gate == nil {
		return false, nil
	}
	gated, err := rt.gate.ListLoginGatedApps(ctx)
	if err != nil {
		return false, err
	}
	if _, ok := gated[app]; !ok {
		return false, nil
	}
	own, err := rt.gate.AppRoutedDomains(ctx, app)
	if err != nil {
		return false, err
	}
	return !slices.Contains(own, domain), nil
}

// standaloneSkipsLoginGate is the save time twin of the ingress reconciler's check.
func (rt *Router) standaloneSkipsLoginGate(ctx context.Context, domain string, t standalone.Target, dial string) (bool, error) {
	if rt.gate == nil || t.Kind == standalone.KindApp {
		return false, nil
	}
	gated, err := rt.gate.ListLoginGatedApps(ctx)
	if err != nil || len(gated) == 0 {
		return false, err
	}
	reaches := false
	backends := standalone.NewBackends(rt.serverPublicIPs(ctx))
	for app := range gated {
		for _, name := range []string{app, store.CanaryServiceName(app)} {
			if t.Kind == standalone.KindContainer && application.OwnsContainer(name, t.Container) {
				reaches = true
			}
			if rt.containers == nil {
				continue
			}
			list, err := rt.containers.ListByPrefix(ctx, name+"-")
			if err != nil {
				return false, err
			}
			for _, c := range list {
				if !application.OwnsContainer(name, c.Name) {
					continue
				}
				backends.Add(c)
				// A container target is dialed by its published port or its address.
				if t.Kind == standalone.KindContainer && c.Name == t.Container {
					reaches = true
				}
			}
		}
	}
	if !reaches && !backends.Reaches(dial) {
		return false, nil
	}
	if gs, ok := rt.gate.(interface {
		ListDomainAuthGates(context.Context) ([]store.DomainAuthGate, error)
	}); ok {
		rows, err := gs.ListDomainAuthGates(ctx)
		if err != nil {
			return false, err
		}
		for _, row := range rows {
			if row.Domain == domain && row.Enabled {
				return false, nil
			}
		}
	}
	return true, nil
}

func (rt *Router) appLoginGateState(ctx context.Context, svc *store.DesiredService) (appLoginGateResource, error) {
	res := appLoginGateResource{
		App: svc.Name, Allow: store.LoginGateAllowAppViewers, Domains: []string{},
		Warnings: []string{}, BuiltinAvailable: rt.loginGateAvailable(ctx),
	}
	var streams []store.AppStream
	if rt.appStreams != nil {
		var err error
		if streams, err = rt.appStreams.ListAppStreamsForService(ctx, svc.Name); err != nil {
			return res, err
		}
	}
	res.Warnings = loginGateBypasses(svc, streams)
	own, found, err := rt.gate.GetAppLoginGate(ctx, svc.Name)
	if err != nil {
		return res, err
	}
	if found {
		at := own.UpdatedAt
		res.Enabled, res.Allow, res.UpdatedAt = own.Enabled, own.Allow, &at
		res.SetupHold = own.Enabled && own.SetupHold
	}
	if !res.Enabled {
		gated, err := rt.gate.ListLoginGatedApps(ctx)
		if err != nil {
			return res, err
		}
		if g, ok := gated[svc.Name]; ok {
			res.Enabled, res.Allow, res.InheritedFrom = true, g.Allow, "parent app"
		}
	}
	domains, err := rt.gate.AppRoutedDomains(ctx, svc.Name)
	if err != nil {
		return res, err
	}
	res.Domains = append(res.Domains, domains...)
	return res, nil
}

// loginGateApp loads the {name} app, writing the error response itself.
func (rt *Router) loginGateApp(w http.ResponseWriter, r *http.Request) (*store.DesiredService, bool) {
	if rt.gate == nil {
		writeError(w, http.StatusNotImplemented, "the built-in sign-in is not available on this server")
		return nil, false
	}
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: login gate: get app failed", err, slog.String("name", name))
		return nil, false
	}
	return svc, true
}

// handleGetAppLoginGate handles GET .../login-gate, including inherited state.
func (rt *Router) handleGetAppLoginGate(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loginGateApp(w, r)
	if !ok {
		return
	}
	res, err := rt.appLoginGateState(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: login gate: read failed", err, slog.String("name", svc.Name))
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleSetAppLoginGate handles PUT .../login-gate. Enabling is refused unless
// the sign-in can really be enforced; disabling always works.
func (rt *Router) handleSetAppLoginGate(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loginGateApp(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var req setAppLoginGateRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	state, err := rt.appLoginGateState(ctx, svc)
	if err != nil {
		rt.internalError(w, "api: login gate: read failed", err, slog.String("name", svc.Name))
		return
	}
	if !req.Enabled && state.SetupHold && rt.callerIsAgentOrLink(r) {
		writeError(w, http.StatusForbidden, "this app is closed until its setup is done; a person has to open it")
		return
	}
	switch req.Allow {
	case "":
		req.Allow = state.Allow
	case store.LoginGateAllowAppViewers, store.LoginGateAllowAdmins:
	default:
		writeError(w, http.StatusBadRequest, "allow must be app_viewers or admins")
		return
	}
	if req.Enabled && !state.BuiltinAvailable {
		writeError(w, http.StatusBadRequest, "set the platform primary domain first, the sign-in page is served from it")
		return
	}
	if req.Enabled && len(state.Domains) == 0 {
		writeError(w, http.StatusBadRequest, "add a domain to this app first, the sign-in protects domains")
		return
	}
	if err := rt.gate.SetAppLoginGate(ctx, store.AppLoginGate{App: svc.Name, Enabled: req.Enabled, Allow: req.Allow}); err != nil {
		rt.internalError(w, "api: login gate: save failed", err, slog.String("name", svc.Name))
		return
	}
	rt.applyAccessChange(ctx, state.Domains...)
	res, err := rt.appLoginGateState(ctx, svc)
	if err != nil {
		rt.internalError(w, "api: login gate: read failed", err, slog.String("name", svc.Name))
		return
	}
	writeJSON(w, http.StatusOK, res)
}
