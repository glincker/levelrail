package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/proxycoexist"
	"github.com/glincker/levelrail/internal/proxyroutes"
)

type proxyOptionsResource struct {
	Detected string                `json:"detected_proxy"`
	Holders  []reverseProxyHolder  `json:"holders"`
	Current  string                `json:"current"`
	Options  []proxycoexist.Option `json:"options"`
	Switch   *proxycoexist.Switch  `json:"switch,omitempty"`
}

// handleProxyOptions handles GET /api/v1/system/proxy-options: the proxy
// choices for this server and, with ?use=, the steps to move to one. It only
// reads: no setting changes and the operator's proxy is never touched.
func (rt *Router) handleProxyOptions(w http.ResponseWriter, r *http.Request) {
	// ref: 44c17afb2c54
	state, holders, holder, err := rt.proxyState(r.Context())
	if err != nil {
		rt.internalError(w, "api: proxy options", err)
		return
	}
	out := proxyOptionsResource{Detected: string(state.Detected), Holders: holders, Current: string(state.Current), Options: proxycoexist.Options(state)}
	q := r.URL.Query()
	if q.Get("use") == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	use, err := proxycoexist.ParseChoice(q.Get("use"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var plan *proxycoexist.Plan
	if use != proxycoexist.Builtin {
		target, ok := rt.proxyOptionTarget(w, r, state, use, holder)
		if !ok {
			return
		}
		if target.Domain != "" {
			p, err := proxycoexist.BuildTarget(target)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			plan = &p
		}
	}
	sw := proxycoexist.SwitchTo(state, use, plan)
	out.Switch = &sw
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) proxyState(ctx context.Context) (proxycoexist.State, []reverseProxyHolder, *reverseProxyHolder, error) {
	state := proxycoexist.State{
		CLI: rt.cliName(), Service: rt.brand.BinaryName, Current: proxycoexist.Builtin,
		HTTPPort: portOf(rt.ingressHTTPListenAddr()), HTTPSPort: rt.ingressHTTPSPort(),
	}
	holders := rt.portHolders(ctx)
	if holders == nil {
		holders = []reverseProxyHolder{}
	}
	var holder *reverseProxyHolder
	for i := range holders {
		if holders[i].Kind != "" {
			holder, state.Detected = &holders[i], holders[i].Kind
			break
		}
	}
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return state, nil, nil, err
	}
	state.TLSUpstream = settings.TLSTerminatedUpstream
	managed := ""
	if rt.proxyIntegration != nil {
		s, err := rt.proxyIntegration.store.GetProxyIntegrationSettings(ctx)
		if err != nil {
			return state, nil, nil, err
		}
		if p, ok := proxyroutes.ProviderForMode(s.Mode); ok {
			managed = p.Kind()
		}
	}
	switch {
	case managed != "":
		state.Current = proxycoexist.Kind(managed)
	case state.Detected != "" && !state.OnWebPorts():
		state.Current = state.Detected
	}
	return state, holders, holder, nil
}

// proxyOptionTarget is the domain to render configuration for: the named app's,
// the named domain for the dashboard, else the dashboard's own domain.
func (rt *Router) proxyOptionTarget(w http.ResponseWriter, r *http.Request, state proxycoexist.State, use proxycoexist.Kind, holder *reverseProxyHolder) (proxycoexist.Target, bool) {
	q := r.URL.Query()
	domain := strings.TrimSpace(q.Get("domain"))
	target := proxycoexist.Target{Domain: domain, ListenAddr: rt.dashboardListenAddr, Name: rt.brand.BinaryName + "-dashboard", EnvVar: "APP_HTTP_ADDR"}
	if app := strings.TrimSpace(q.Get("app")); app != "" {
		if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "app "+app+" not found"), appRef(app)) {
			return target, false
		}
		t, status, msg := rt.appGuideTarget(r.Context(), app, domain)
		if status != 0 {
			writeError(w, status, msg)
			return target, false
		}
		target = t
		// The snippet must point where the ingress will listen after the move.
		if state.OnWebPorts() {
			target.ListenAddr = fmt.Sprintf(":%d", proxycoexist.CoexistHTTPPort)
		}
	} else if domain == "" {
		if settings, err := rt.ingressSettings.GetIngressSettings(r.Context()); err == nil {
			target.Domain = settings.PrimaryDomain
		}
	}
	target.Kind = use
	if holder != nil && holder.Kind == use {
		target.Gateway = holder.NetworkGateway
	}
	return target, true
}
