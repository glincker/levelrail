package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Body size of a PUT egress policy, and how many hosts an audit row spells out before "+N more".
const (
	egressBodyLimit       = 1 << 20
	egressAuditHostsShown = 20
)

// egressHostRe restricts allow hosts to a hostname or IPv4 literal: the
// value is later word-split by the egress sidecar's shell script.
var egressHostRe = lazyre.New(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

// egressAllowResource is one host+port pair in an
// egressPolicyResource's allow list, the wire shape of
// store.ServiceEgressAllow.
type egressAllowResource struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	PortEnd int    `json:"port_end,omitempty"`
}

// egressPolicyResource is the GET and PUT egress-policy body; mode and allow are omitted when no policy is set.
type egressPolicyResource struct {
	AppName string                `json:"app_name"`
	Mode    string                `json:"mode,omitempty"`
	Allow   []egressAllowResource `json:"allow,omitempty"`
}

// setEgressPolicyRequest is handleSetAppEgressPolicy's request body.
type setEgressPolicyRequest struct {
	Mode  string                `json:"mode"`
	Allow []egressAllowResource `json:"allow"`
}

func egressPolicyResourceFrom(name string, policy *store.ServiceEgressPolicy) egressPolicyResource {
	res := egressPolicyResource{AppName: name}
	if policy == nil {
		return res
	}
	res.Mode = policy.Mode
	res.Allow = make([]egressAllowResource, len(policy.Allow))
	for i, a := range policy.Allow {
		res.Allow[i] = egressAllowResource{Host: a.Host, Port: a.Port, PortEnd: a.PortEnd}
	}
	return res
}

// handleGetAppEgressPolicy returns the egress allowlist. Omitted mode and allow mean unrestricted egress.
func (rt *Router) handleGetAppEgressPolicy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get app egress policy: load app failed", err, slog.String("name", name))
		return
	}

	writeJSON(w, http.StatusOK, egressPolicyResourceFrom(name, svc.Egress))
}

// handleSetAppEgressPolicy sets an app's egress allowlist. A general PUT would silently drop it, so this is a dedicated endpoint.
// Validation matches app.yaml's egress block, so it never stores a policy app.yaml would reject.
func (rt *Router) handleSetAppEgressPolicy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	req, ok := decodeJSON[setEgressPolicyRequest](w, r, egressBodyLimit)
	if !ok {
		return
	}
	policy, msg := rt.checkEgressPolicy(r.Context(), req.Mode, req.Allow)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// The sidecar shares the app's network namespace, so NET_ADMIN or NET_RAW could remove the rules.
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set app egress policy: load app failed", err, slog.String("name", name))
		return
	}
	if elevated := elevatedCapsOf(svc.GrantedCaps); len(elevated) > 0 {
		writeError(w, http.StatusConflict, "this app holds "+strings.Join(elevated, " and ")+", which could remove an egress policy; drop the capability first")
		return
	}

	if err := rt.apps.UpdateServiceEgressPolicy(r.Context(), name, policy); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set app egress policy failed", err, slog.String("name", name))
		return
	}

	rt.auditEgressPolicy(r, name, "egress_policy.set", policy)
	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, egressPolicyResourceFrom(name, policy))
}

// auditEgressPolicy names who changed where an app may connect, with host:port entries only.
func (rt *Router) auditEgressPolicy(r *http.Request, app, action string, policy *store.ServiceEgressPolicy) {
	ptype, pid, _, err := rt.callerPrincipal(r)
	if err != nil {
		// The row is still written: a change nobody can attribute is worse than one with an unknown actor.
		rt.logger.Warn("api: audit egress policy: resolve caller failed", slog.String("name", app), slog.String("error", err.Error()))
		ptype, pid = "unknown", "unknown"
	}
	hosts := "unrestricted"
	if policy != nil {
		parts := make([]string, len(policy.Allow))
		for i, a := range policy.Allow {
			parts[i] = a.Host + ":" + strconv.Itoa(a.Port)
			if a.PortEnd > a.Port {
				parts[i] += "-" + strconv.Itoa(a.PortEnd)
			}
		}
		if len(parts) > egressAuditHostsShown {
			more := len(parts) - egressAuditHostsShown
			parts = append(parts[:egressAuditHostsShown], "+"+strconv.Itoa(more)+" more")
		}
		hosts = strings.Join(parts, ",")
	}
	// Detached so a client disconnect cannot cancel the write of a change that already applied.
	rt.auditSignIn(context.WithoutCancel(r.Context()), r, signInActor{kind: ptype, id: pid, name: pid}, action,
		"/api/v1/apps/"+app+"/egress-policy allow="+hosts, http.StatusOK)
}

// checkEgressPolicy validates a requested policy and returns it, or the reason it is refused.
func (rt *Router) checkEgressPolicy(ctx context.Context, mode string, in []egressAllowResource) (*store.ServiceEgressPolicy, string) {
	if mode != store.EgressModeAllowlist {
		return nil, "mode must be \"" + store.EgressModeAllowlist + "\""
	}
	if len(in) == 0 {
		return nil, "allow must have at least one entry"
	}
	if limit := rt.egressMaxEntries(ctx); len(in) > limit {
		return nil, "allow has " + strconv.Itoa(len(in)) + " entries, the limit is " + strconv.Itoa(limit)
	}
	allow := make([]store.ServiceEgressAllow, len(in))
	for i, a := range in {
		if !egressHostRe.MatchString(a.Host) {
			return nil, "allow entries require a hostname or IPv4 address"
		}
		entry := store.ServiceEgressAllow{Host: a.Host, Port: a.Port, PortEnd: a.PortEnd}
		if err := entry.ValidatePorts(rt.egressMaxPortSpan(ctx)); err != nil {
			return nil, "allow entries: " + err.Error()
		}
		allow[i] = entry
	}
	return &store.ServiceEgressPolicy{Mode: mode, Allow: allow}, ""
}

// createEgressPolicy checks the policy a create request carries, so the app is never saved without it.
func (rt *Router) createEgressPolicy(w http.ResponseWriter, r *http.Request, in *store.ServiceEgressPolicy) (*store.ServiceEgressPolicy, bool) {
	if in == nil {
		return nil, true
	}
	allow := make([]egressAllowResource, len(in.Allow))
	for i, a := range in.Allow {
		allow[i] = egressAllowResource{Host: a.Host, Port: a.Port, PortEnd: a.PortEnd}
	}
	policy, msg := rt.checkEgressPolicy(r.Context(), in.Mode, allow)
	if msg != "" {
		writeError(w, http.StatusBadRequest, "egress: "+msg)
		return nil, false
	}
	return policy, true
}

// handleClearAppEgressPolicy opts the app back to unrestricted egress. The sidecar is torn down on the next reconcile; the app container is not touched.
func (rt *Router) handleClearAppEgressPolicy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	if err := rt.apps.UpdateServiceEgressPolicy(r.Context(), name, nil); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: clear app egress policy failed", err, slog.String("name", name))
		return
	}

	rt.auditEgressPolicy(r, name, "egress_policy.cleared", nil)
	rt.nudgeReconciler()
	w.WriteHeader(http.StatusNoContent)
}

// egressMaxPortSpan reads dns.egress_max_port_span live, so a saved change applies to the next policy.
func (rt *Router) egressMaxPortSpan(ctx context.Context) int {
	if rt.runtimeSettings == nil {
		return runtimesettings.DNSEgressMaxPortSpanDefault
	}
	return rt.runtimeSettings.Int(ctx, runtimesettings.KeyDNSEgressMaxPortSpan)
}

// egressMaxEntries reads dns.egress_max_entries live, like the port span.
func (rt *Router) egressMaxEntries(ctx context.Context) int {
	if rt.runtimeSettings == nil {
		return runtimesettings.DNSEgressMaxEntriesDefault
	}
	return rt.runtimeSettings.Int(ctx, runtimesettings.KeyDNSEgressMaxEntries)
}
