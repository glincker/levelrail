package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/lanname"
	"github.com/glincker/levelrail/internal/proxyguard"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	lanNamesPath = "/api/v1/settings/lan-names"

	auditLANNamesUpdate  = "lan_names.update"
	auditLANNamesApprove = "lan_names.approve"
)

// lanNamesState holds the manager, built on first use.
type lanNamesState struct {
	once sync.Once
	m    *lanname.Manager
}

// lanNamesListen opens the multicast socket, nil means a real one; replaced in tests.
var lanNamesListen func(lanname.Link) (net.PacketConn, error)

func (rt *Router) lanNamesManager() *lanname.Manager {
	// ref: 066e2555969a
	rt.lanNames.once.Do(func() {
		rt.lanNames.m = lanname.NewManager(lanname.Deps{
			GetState: rt.fixit.store.GetFixitSetting,
			SetState: rt.fixit.store.SetFixitSetting,
			Hosts:    rt.lanNameHosts,
			Links:    lanNameLinks,
			Retry: func(ctx context.Context) time.Duration {
				return rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLANNamesConflictRetry)
			},
			Listen: lanNamesListen,
		})
	})
	return rt.lanNames.m
}

// lanNameHosts lists every app domain and the dashboard.
func (rt *Router) lanNameHosts(ctx context.Context) ([]lanname.Host, error) {
	rows, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return nil, err
	}
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return nil, err
	}
	hosts := make([]lanname.Host, 0, len(rows)+1)
	for _, d := range rows {
		hosts = append(hosts, lanname.Host{Name: d.Domain, App: d.ServiceName})
	}
	if s.PrimaryDomain != "" {
		hosts = append(hosts, lanname.Host{Name: s.PrimaryDomain})
	}
	return hosts, nil
}

// lanNameLinks lists the first private network of each real interface. Container bridges and tunnels are left out.
func lanNameLinks() []lanname.Link {
	out := []lanname.Link{}
	for name, nets := range hostInterfaceNets() {
		if lanSkipInterface(name) {
			continue
		}
		for _, ipn := range nets {
			ip, subnet, ok := privateSubnet(ipn)
			if !ok {
				continue
			}
			addr, aerr := netip.ParseAddr(ip)
			prefix, perr := netip.ParsePrefix(subnet)
			if aerr == nil && perr == nil {
				out = append(out, lanname.Link{Interface: name, Address: addr, Subnet: prefix})
				break
			}
		}
	}
	slices.SortFunc(out, func(a, b lanname.Link) int { return strings.Compare(a.Interface, b.Interface) })
	return out
}

func (rt *Router) lanNamesOn(ctx context.Context) (lanname.Settings, bool) {
	if rt.fixit.store == nil || rt.runtimeSettings == nil {
		return lanname.Settings{}, false
	}
	s, err := rt.lanNamesManager().Settings(ctx)
	return s, err == nil && s.Enabled
}

// lanNamesForNewApps reports whether an app created without a domain gets <app>.local.
func (rt *Router) lanNamesForNewApps(ctx context.Context) bool {
	s, on := rt.lanNamesOn(ctx)
	return on && s.NewApps
}

// LANNamesNeeded reports whether names are answered or approvals have to be kept in step with the apps.
func (rt *Router) LANNamesNeeded(ctx context.Context) bool {
	s, on := rt.lanNamesOn(ctx)
	return on || len(s.Approved) > 0
}

// approveCreatedLANName allows the .local name attached to a new app. On an error the name waits for a person.
func (rt *Router) approveCreatedLANName(r *http.Request, app, host string) {
	if !lanname.Supported(host) {
		return
	}
	err := rt.lanNamesManager().ApproveCreated(r.Context(), lanname.Held{Name: host, App: app}, rt.accessActor(r).name)
	if err != nil {
		rt.logger.Warn("the local network name of a new app was not approved", slog.String("app", app), slog.String("error", err.Error()))
	}
}

const lanNameGuardedMessage = "app %s has a sign-in, a password or an access policy on another domain, and %s would open it without them"

// lanNameGuarded reports whether any domain of the app other than name has an access rule. Such a rule
// belongs to one domain, so a new .local name would go around it.
func lanNameGuarded(f proxyguard.Facts, app, name string) bool {
	f.Domains = slices.DeleteFunc(slices.Clone(f.Domains), func(d store.ServiceDomain) bool { return strings.EqualFold(d.Domain, name) })
	return f.Restricted(app)
}

// refuseGuardedLANNames answers 409 when a .local name the app does not have yet would go around its
// access rules. When the rules cannot be read nothing is added.
func (rt *Router) refuseGuardedLANNames(w http.ResponseWriter, r *http.Request, app string, domains []string) bool {
	names := slices.DeleteFunc(slices.Clone(domains), func(d string) bool { return !lanname.InZone(strings.TrimSpace(d)) })
	if len(names) == 0 {
		return true
	}
	f, err := rt.proxyFacts(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: check access rules for a local network name failed", err, slog.String("name", app))
		return false
	}
	for _, name := range names {
		has := slices.ContainsFunc(f.Domains, func(d store.ServiceDomain) bool { return strings.EqualFold(d.Domain, strings.TrimSpace(name)) })
		if !has && lanNameGuarded(f, app, name) {
			writeError(w, http.StatusConflict, fmt.Sprintf(lanNameGuardedMessage, app, name))
			return false
		}
	}
	return true
}

// guardedNewLANName returns the .local name among a new app's domains that would open it without the
// rules already stored for its other domains, which outlive the app that set them.
func (rt *Router) guardedNewLANName(ctx context.Context, app string, domains []string) (string, error) {
	if !slices.ContainsFunc(domains, lanname.InZone) {
		return "", nil
	}
	var f proxyguard.Facts
	for _, d := range domains {
		f.Domains = append(f.Domains, store.ServiceDomain{Domain: d, ServiceName: app})
	}
	var err error
	if rt.domainAuthGate != nil {
		if f.Gates, err = rt.domainAuthGate.ListDomainAuthGates(ctx); err != nil {
			return "", err
		}
	}
	if rt.appKeys != nil {
		if f.KeyGates, err = rt.appKeys.ListDomainKeyGates(ctx); err != nil {
			return "", err
		}
	}
	if rt.domainBasicAuth != nil {
		if f.Basic, err = rt.domainBasicAuth.ListDomainBasicAuth(ctx); err != nil {
			return "", err
		}
	}
	if rt.domainPolicy.store != nil {
		if f.Policies, err = rt.trafficPoliciesFor(ctx, domains); err != nil {
			return "", err
		}
	}
	for _, d := range domains {
		if lanname.InZone(d) && lanNameGuarded(f, app, d) {
			return d, nil
		}
	}
	return "", nil
}

// RunLANNames refreshes on the live interval and withdraws every name when ctx ends.
func (rt *Router) RunLANNames(ctx context.Context) {
	m := rt.lanNamesManager()
	defer m.Close()
	last := ""
	for {
		msg := ""
		if err := m.Refresh(ctx); err != nil && ctx.Err() == nil {
			msg = err.Error()
		}
		if msg != "" && msg != last {
			rt.logger.Warn("local network names refresh failed", slog.String("error", msg))
		}
		last = msg
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLANNamesRefreshInterval), time.Second)):
		}
	}
}

type lanNameEntry struct {
	Name  string        `json:"name"`
	App   string        `json:"app"`
	State lanname.State `json:"state"`
	// Holder is the address of the device that already uses the name.
	Holder string `json:"holder,omitempty"`
	URL    string `json:"url"`
}

// lanNameCandidate is an app that could get the name <app>.local.
type lanNameCandidate struct {
	App  string `json:"app"`
	Name string `json:"name"`
}

type lanNamesResponse struct {
	Enabled    bool               `json:"enabled"`
	NewApps    bool               `json:"new_apps"`
	ChangedBy  string             `json:"changed_by,omitempty"`
	ChangedAt  time.Time          `json:"changed_at,omitzero"`
	Networks   []lanname.Network  `json:"networks"`
	Names      []lanNameEntry     `json:"names"`
	Candidates []lanNameCandidate `json:"candidates"`
	// Guarded are apps left out of Candidates because another domain of theirs has an access rule.
	Guarded []lanNameCandidate `json:"guarded"`
}

func (rt *Router) lanNamesAvailable(w http.ResponseWriter) bool {
	if rt.runtimeSettings == nil || rt.fixit.store == nil {
		writeError(w, http.StatusServiceUnavailable, "local network names are not available on this instance")
		return false
	}
	return true
}

func (rt *Router) writeLANNames(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, err := rt.lanNamesManager().Status(ctx)
	if err != nil {
		rt.internalError(w, "api: local network names status failed", err)
		return
	}
	svcs, err := rt.routeHeads(ctx)
	if err != nil {
		rt.internalError(w, "api: local network names: list apps failed", err)
		return
	}
	facts, err := rt.proxyFacts(ctx, "")
	if err != nil {
		rt.internalError(w, "api: local network names: read access rules failed", err)
		return
	}
	out := lanNamesResponse{
		Enabled: st.Enabled, NewApps: st.NewApps, ChangedBy: st.ChangedBy, ChangedAt: st.ChangedAt,
		Networks: st.Networks, Names: make([]lanNameEntry, 0, len(st.Names)),
		Candidates: []lanNameCandidate{}, Guarded: []lanNameCandidate{},
	}
	named, used := map[string]bool{}, map[string]bool{}
	for _, n := range st.Names {
		out.Names = append(out.Names, lanNameEntry{Name: n.Name, App: n.App, State: n.State, Holder: n.Holder, URL: rt.publicHTTPSURL(ctx, n.Name)})
		used[n.Name] = true
		if lanname.Supported(n.Name) {
			named[n.App] = true
		}
	}
	for _, svc := range svcs {
		name := appBaseHost(svc.Name, lanname.Zone)
		// The proxy cannot route to an app without an HTTP port.
		if svc.Port <= 0 || named[svc.Name] || used[name] || !lanname.Supported(name) {
			continue
		}
		c := lanNameCandidate{App: svc.Name, Name: name}
		if lanNameGuarded(facts, svc.Name, name) {
			out.Guarded = append(out.Guarded, c)
		} else {
			out.Candidates = append(out.Candidates, c)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetLANNames handles GET /api/v1/settings/lan-names.
func (rt *Router) handleGetLANNames(w http.ResponseWriter, r *http.Request) {
	if rt.lanNamesAvailable(w) {
		rt.writeLANNames(w, r)
	}
}

// handleUpdateLANNames changes how app names are answered on the local network.
func (rt *Router) handleUpdateLANNames(w http.ResponseWriter, r *http.Request) {
	var req lanname.Change
	if !rt.lanNamesAvailable(w) || !decodeReq(w, r, &req) {
		return
	}
	if req.Enabled == nil && req.NewApps == nil {
		writeError(w, http.StatusBadRequest, "enabled or new_apps is required")
		return
	}
	detail := map[string]string{}
	if req.Enabled != nil {
		detail["enabled"] = strconv.FormatBool(*req.Enabled)
	}
	if req.NewApps != nil {
		detail["new_apps"] = strconv.FormatBool(*req.NewApps)
	}
	err := rt.lanNamesManager().Update(r.Context(), req, rt.accessActor(r).name)
	rt.finishLANNames(w, r, auditLANNamesUpdate, detail, err)
}

type lanNamesApproveRequest struct {
	Names []lanname.Held `json:"names"`
}

// handleApproveLANNames handles POST /api/v1/settings/lan-names/approve.
func (rt *Router) handleApproveLANNames(w http.ResponseWriter, r *http.Request) {
	var req lanNamesApproveRequest
	if !rt.lanNamesAvailable(w) || !decodeReq(w, r, &req) {
		return
	}
	if len(req.Names) == 0 {
		writeError(w, http.StatusBadRequest, "names is required")
		return
	}
	approved := make([]string, 0, len(req.Names))
	for _, n := range req.Names {
		approved = append(approved, n.Name+"="+n.App)
		if n.App == "" {
			continue
		}
		f, err := rt.proxyFacts(r.Context(), n.App)
		if err != nil {
			rt.internalError(w, "api: local network names: read access rules failed", err)
			return
		}
		if lanNameGuarded(f, n.App, n.Name) {
			writeError(w, http.StatusConflict, fmt.Sprintf(lanNameGuardedMessage, n.App, n.Name))
			return
		}
	}
	err := rt.lanNamesManager().Approve(r.Context(), req.Names, rt.accessActor(r).name)
	rt.finishLANNames(w, r, auditLANNamesApprove, map[string]string{"approved": strings.Join(approved, ",")}, err)
}

func (rt *Router) finishLANNames(w http.ResponseWriter, r *http.Request, action string, detail map[string]string, err error) {
	switch {
	case errors.Is(err, lanname.ErrUnsupported):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, lanname.ErrNotCurrent):
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	status := http.StatusOK
	if err != nil {
		status = http.StatusInternalServerError
	}
	rt.auditNamedDetail(r, action, lanNamesPath, status, auditDetailJSON(detail))
	if err != nil {
		rt.internalError(w, "api: local network names change failed", err)
		return
	}
	rt.writeLANNames(w, r)
}
