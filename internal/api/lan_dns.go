package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/dnsrecords"
	"github.com/glincker/levelrail/internal/landns"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

const (
	lanDNSAllowPrivateEnv = "APP_LAN_DNS_ALLOW_PRIVATE_NETWORKS"
	lanDNSPath            = "/api/v1/settings/lan-dns"

	auditLANDNSConnect    = "lan_dns.connect"
	auditLANDNSSync       = "lan_dns.sync"
	auditLANDNSDisconnect = "lan_dns.disconnect"

	errCodePrivateNetwork = "private_network_blocked"
	errCodeDNSCredential  = "dns_credential_refused" //nolint:gosec // error code, not a credential
	errCodeDNSServer      = "dns_server_unreachable"
	errCodePlanChanged    = "plan_changed"
)

// lanDNSState holds the manager, built on first use, and the request budget.
type lanDNSState struct {
	once sync.Once
	m    *landns.Manager

	mu    sync.Mutex
	calls []time.Time
}

func (rt *Router) lanDNSManager() *landns.Manager {
	// ref: b56dd5a95202
	rt.lanDNS.once.Do(func() {
		guarded := netguard.NewClientAllowing(lanDNSAllowPrivateEnv)
		if tr, ok := guarded.Transport.(*http.Transport); ok {
			// The guard checks each dial, so a kept connection would outlive the setting being turned off.
			tr.DisableKeepAlives = true
		}
		client := netguard.DefaultTrust.Wrap(guarded)
		d := landns.Deps{
			GetState: rt.fixit.store.GetFixitSetting,
			SetState: rt.fixit.store.SetFixitSetting,
			HTTP:     func() *http.Client { return client },
			Hosts:    rt.lanDNSHosts,
			Address: func(ctx context.Context) string {
				if ip, _ := rt.lanAddress(ctx); runtimesettings.IsLANAddress(ip) {
					return ip
				}
				return ""
			},
			Done: rt.lanDNSRunDone,
		}
		if sec := rt.secrets; sec != nil {
			d.SetSecret = func(ctx context.Context, service, key, value string) error {
				if err := secrets.AppNamespace(service); err != nil {
					return err
				}
				return sec.SetValueGuarded(ctx, service, key, value, true)
			}
			d.ResolveSecret, d.DeleteSecrets = sec.Resolve, sec.DeleteAll
		}
		rt.lanDNS.m = landns.NewManager(d)
	})
	return rt.lanDNS.m
}

// lanDNSHosts lists the names the proxy answers for: every app domain and the dashboard.
// Only the dashboard and generated names are root's choice; whoever deploys an app picks the others.
func (rt *Router) lanDNSHosts(ctx context.Context) ([]landns.Host, error) {
	rows, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return nil, err
	}
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return nil, err
	}
	hosts := make([]landns.Host, 0, len(rows)+1)
	for _, d := range rows {
		generated := appBaseHost(d.ServiceName, s.AppsBaseDomain)
		hosts = append(hosts, landns.Host{Name: d.Domain, App: d.ServiceName, Auto: generated != "" && strings.EqualFold(d.Domain, generated)})
	}
	if s.PrimaryDomain != "" {
		hosts = append(hosts, landns.Host{Name: s.PrimaryDomain, Auto: true})
	}
	return hosts, nil
}

// lanDNSCovers reports whether the connected local DNS server gets the names under domain.
func (rt *Router) lanDNSCovers(ctx context.Context, domain string) bool {
	if rt.fixit.store == nil {
		return false
	}
	s, ok, err := rt.lanDNSManager().Connected(ctx)
	return err == nil && ok && (domain == s.Zone || strings.HasSuffix(domain, "."+s.Zone))
}

// lanDNSOnly reports whether host exists only on the local DNS server. A public zone that
// could not be looked up counts as one, so the DNS step reports that failure.
func (rt *Router) lanDNSOnly(ctx context.Context, host string) bool {
	if !rt.lanDNSCovers(ctx, host) {
		return false
	}
	target, err := rt.resolveDNSTarget(ctx, host)
	return (err == nil && target == nil) || errors.Is(err, dnsrecords.ErrZoneNotFound)
}

// LANDNSConnected reports whether a local DNS server is connected.
func (rt *Router) LANDNSConnected(ctx context.Context) bool {
	if rt.fixit.store == nil {
		return false
	}
	_, ok, err := rt.lanDNSManager().Connected(ctx)
	return err == nil && ok
}

// RunLANDNS syncs on the live interval and waits longer after each failure.
func (rt *Router) RunLANDNS(ctx context.Context) error {
	failures := 0
	for {
		if err := rt.lanDNSManager().Tick(ctx); err != nil {
			failures++
			rt.logger.Warn("local dns sync failed", slog.Int("failures", failures), slog.String("error", err.Error()))
		} else {
			failures = 0
		}
		wait := lanDNSWait(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLANDNSSyncInterval),
			rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLANDNSMaxBackoff), failures)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func lanDNSWait(every, longest time.Duration, failures int) time.Duration {
	wait := max(every, time.Second)
	for i := 0; i < failures && wait < longest; i++ {
		wait = min(wait*2, longest)
	}
	return wait
}

// lanDNSRunDone audits what the schedule changed, naming who connected the server. A request is
// audited by its handler.
func (rt *Router) lanDNSRunDone(ctx context.Context, s landns.Settings, run landns.Run) {
	if run.Trigger != landns.TriggerSchedule || rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "lan-dns", ActorName: "local dns sync", Ability: AbilityRoot, Method: http.MethodPost,
		Path: lanDNSPath + "/sync#" + s.Zone, StatusCode: lanDNSRunStatus(run, nil), CreatedAt: store.FormatAuditTime(run.At), ClientKind: "system", Action: auditLANDNSSync,
		Detail: auditDetailJSON(map[string]string{"added": lanDNSNames(run.Added), "removed": lanDNSNames(run.Removed), "connected_by": run.Actor}),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: local dns audit failed", slog.String("error", err.Error()))
	}
}

func lanDNSNames(recs []landns.Record) string {
	out := make([]string, 0, len(recs))
	for _, r := range recs {
		out = append(out, r.Name)
	}
	return strings.Join(out, ",")
}

// lanDNSRunStatus is the audited status: a run can fail inside a request that answers 200.
func lanDNSRunStatus(run landns.Run, err error) int {
	switch {
	case err != nil:
		return http.StatusInternalServerError
	case run.Error != "":
		return http.StatusBadGateway
	}
	return http.StatusOK
}

// auditLANDNSRun records a run a person started, also when a later step of the request failed.
func (rt *Router) auditLANDNSRun(r *http.Request, action string, res landns.Result, err error) {
	approved := make([]string, 0, len(res.Plan.Pending))
	for _, h := range res.Plan.Pending {
		approved = append(approved, h.Name)
	}
	rt.auditNamedDetail(r, action, lanDNSPath, lanDNSRunStatus(*res.Run, err), auditDetailJSON(map[string]string{
		"added": lanDNSNames(res.Run.Added), "removed": lanDNSNames(res.Run.Removed),
		"approved": strings.Join(approved, ","), "left_behind": lanDNSNames(res.Leftover), "zones_left_behind": strings.Join(res.LeftoverZones, ","),
	}))
}

// lanDNSReady refuses a request over the per minute budget: each one contacts the DNS server.
func (rt *Router) lanDNSReady(w http.ResponseWriter, r *http.Request) bool {
	if !rt.lanDNSAvailable(w) {
		return false
	}
	limit := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyLANDNSRequestsPerMinute)
	now := time.Now()
	rt.lanDNS.mu.Lock()
	defer rt.lanDNS.mu.Unlock()
	kept := rt.lanDNS.calls[:0]
	for _, t := range rt.lanDNS.calls {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	rt.lanDNS.calls = kept
	if len(kept) >= limit {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "too many requests to the local DNS server, wait a minute (limit: "+runtimesettings.KeyLANDNSRequestsPerMinute+")")
		return false
	}
	rt.lanDNS.calls = append(rt.lanDNS.calls, now)
	return true
}

func (rt *Router) lanDNSAvailable(w http.ResponseWriter) bool {
	if rt.runtimeSettings == nil || rt.fixit.store == nil {
		writeError(w, http.StatusServiceUnavailable, "the local DNS connection is not available on this instance")
		return false
	}
	return true
}

type lanDNSConfirm struct {
	Confirm bool `json:"confirm"`
	// PlanHash is the plan.hash of the preview that is being confirmed.
	PlanHash string `json:"plan_hash,omitempty"`
}

func (rt *Router) lanDNSConfirm(r *http.Request, c lanDNSConfirm) landns.Confirm {
	return landns.Confirm{Confirm: c.Confirm, Hash: c.PlanHash, Actor: rt.accessActor(r).name}
}

type lanDNSConnectRequest struct {
	Kind     string `json:"kind"`
	URL      string `json:"url"`
	Username string `json:"username,omitempty"`
	// Credential is write-only; empty keeps the stored one for the same server.
	Credential string `json:"credential,omitempty"`
	Zone       string `json:"zone"`
	Address    string `json:"address,omitempty"`
	lanDNSConfirm
}

type lanDNSDisconnectRequest struct {
	Force bool `json:"force"`
	lanDNSConfirm
}

// handleGetLANDNS handles GET /api/v1/settings/lan-dns. It does not contact the DNS server.
func (rt *Router) handleGetLANDNS(w http.ResponseWriter, r *http.Request) {
	if !rt.lanDNSAvailable(w) {
		return
	}
	st, err := rt.lanDNSManager().Status(r.Context())
	if err != nil {
		rt.internalError(w, "api: local dns status failed", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleConnectLANDNS handles POST /api/v1/settings/lan-dns/connect.
func (rt *Router) handleConnectLANDNS(w http.ResponseWriter, r *http.Request) {
	var req lanDNSConnectRequest
	if !decodeReq(w, r, &req) {
		return
	}
	address := strings.TrimSpace(req.Address)
	if address != "" && !runtimesettings.IsLANAddress(address) {
		writeError(w, http.StatusBadRequest, "address must be a private IPv4 address of this server")
		return
	}
	if !rt.lanDNSReady(w, r) {
		return
	}
	res, err := rt.lanDNSManager().Connect(r.Context(), landns.Connection{
		Settings: landns.Settings{Kind: landns.Kind(req.Kind), URL: req.URL, Username: req.Username, Zone: req.Zone, Address: address},
		Secret:   req.Credential,
	}, rt.lanDNSConfirm(r, req.lanDNSConfirm))
	rt.writeLANDNSResult(w, r, auditLANDNSConnect, res, err)
}

// handleSyncLANDNS handles POST /api/v1/settings/lan-dns/sync.
func (rt *Router) handleSyncLANDNS(w http.ResponseWriter, r *http.Request) {
	var req lanDNSConfirm
	if !decodeReq(w, r, &req) || !rt.lanDNSReady(w, r) {
		return
	}
	res, err := rt.lanDNSManager().Sync(r.Context(), rt.lanDNSConfirm(r, req))
	rt.writeLANDNSResult(w, r, auditLANDNSSync, res, err)
}

// handleDisconnectLANDNS handles POST /api/v1/settings/lan-dns/disconnect.
func (rt *Router) handleDisconnectLANDNS(w http.ResponseWriter, r *http.Request) {
	var req lanDNSDisconnectRequest
	if !decodeReq(w, r, &req) || !rt.lanDNSReady(w, r) {
		return
	}
	res, err := rt.lanDNSManager().Disconnect(r.Context(), rt.lanDNSConfirm(r, req.lanDNSConfirm), req.Force)
	rt.writeLANDNSResult(w, r, auditLANDNSDisconnect, res, err)
}

type lanDNSPlanChanged struct {
	codedError
	landns.Result
}

func (rt *Router) writeLANDNSResult(w http.ResponseWriter, r *http.Request, action string, res landns.Result, err error) {
	if res.Run != nil {
		rt.auditLANDNSRun(r, action, res, err)
	}
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, res)
	case errors.Is(err, landns.ErrPlanChanged):
		writeJSON(w, http.StatusConflict, lanDNSPlanChanged{codedError{Error: err.Error(), Code: errCodePlanChanged}, res})
	case errors.Is(err, landns.ErrNoSecrets):
		writeError(w, http.StatusNotImplemented, err.Error())
	case errors.Is(err, landns.ErrNotConnected):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, landns.ErrInvalidConfig):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, landns.ErrOtherServer):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, landns.ErrNoAddress):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, netguard.ErrBlockedAddress):
		writeCodedError(w, http.StatusUnprocessableEntity, errCodePrivateNetwork,
			"the DNS server is on a private address: turn on the setting "+runtimesettings.KeyLANDNSAllowPrivate+" to allow it")
	case errors.Is(err, landns.ErrOtherCredential):
		writeCodedError(w, http.StatusUnprocessableEntity, errCodeDNSCredential, err.Error())
	case errors.Is(err, landns.ErrUnauthorized):
		writeCodedError(w, http.StatusUnprocessableEntity, errCodeDNSCredential, "the DNS server refused the credential")
	case errors.Is(err, landns.ErrServer):
		writeCodedError(w, http.StatusBadGateway, errCodeDNSServer, err.Error())
	default:
		rt.internalError(w, "api: local dns request failed", err)
	}
}
