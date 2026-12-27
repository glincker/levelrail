package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/desktopmode"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Runtime settings for the temporary "open on my network" exposure.
const (
	KeyLANOpenDefaultDuration = "networking.lan_open_default_duration"
	KeyLANOpenMaxDuration     = "networking.lan_open_max_duration"
)

const (
	lanOpenDefault = time.Hour
	lanOpenMax     = 8 * time.Hour
	lanOpenFloor   = time.Minute
	lanOpenCeiling = 24 * time.Hour

	envLANOpenSweepInterval = "APP_LAN_OPEN_SWEEP_INTERVAL"
	lanOpenSweepDefault     = 15 * time.Second
	lanOpenDialTimeout      = 500 * time.Millisecond

	lanOpenWarningAnyone       = "lan_anyone"
	lanOpenWarningNAT          = "behind_nat"
	lanOpenWarningUnrestricted = "lan_unrestricted"

	lanOpenBlockedRemoteNode      = "remote_node"
	lanOpenBlockedManagedVM       = "managed_vm"
	lanOpenBlockedNotHTTP         = "not_http"
	lanOpenBlockedNoLAN           = "no_private_address"
	lanOpenBlockedReachable       = "already_reachable"
	lanOpenBlockedFrozen          = "deploy_freeze"
	lanOpenBlockedProtected       = "protected"
	lanOpenBlockedPlan            = "unavailable"
	lanOpenBlockedUnrestrictedOff = "unrestricted_off"
	lanOpenBlockedFirewall        = "firewall_unenforceable"

	auditActionLANOpenExpired      = "app.lan_open.expired"
	auditActionLANOpenUnrestricted = "app.lan_open.opened_unrestricted"
)

func init() {
	// ref: fa85c15310b9
	for _, d := range []struct {
		key, title, desc string
		def              time.Duration
	}{
		{KeyLANOpenDefaultDuration, "Open on my network: default duration", "How long a temporary network opening lasts when no duration is given. Never longer than the maximum.", lanOpenDefault},
		{KeyLANOpenMaxDuration, "Open on my network: maximum duration", "Longest a temporary network opening may be requested for.", lanOpenMax},
	} {
		runtimesettings.Register(runtimesettings.Definition{
			Key: d.key, Category: runtimesettings.CategoryNetworking, Kind: runtimesettings.KindDuration,
			Default: d.def.String(), Apply: runtimesettings.ApplyLive, Title: d.title, Description: d.desc,
			CheckValue: func(canonical string) error {
				if v, err := time.ParseDuration(canonical); err != nil || v < lanOpenFloor || v > lanOpenCeiling {
					return fmt.Errorf("value must be between %s and %s", lanOpenFloor, lanOpenCeiling)
				}
				return nil
			},
		})
	}
}

// lanOpenMu serializes open, close and the sweep so a restore never races an open.
var lanOpenMu sync.Mutex

// lanOpenAnswers reports whether the opened address accepts connections; replaced in tests.
var lanOpenAnswers = func(ctx context.Context, addr string) bool {
	d := net.Dialer{Timeout: lanOpenDialTimeout}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

type lanOpenStore interface {
	GetAppLANOpen(ctx context.Context, app string) (*store.AppLANOpen, error)
	InsertAppLANOpen(ctx context.Context, o store.AppLANOpen) error
	DeleteAppLANOpen(ctx context.Context, app string) error
	ListAppLANOpens(ctx context.Context) ([]store.AppLANOpen, error)
}

type lanOpenResource struct {
	App    string `json:"app"`
	Active bool   `json:"active"`
	// Available means a new opening would be accepted; otherwise Blocked and Reason say why.
	Available bool   `json:"available"`
	Blocked   string `json:"blocked,omitempty"`
	Reason    string `json:"reason,omitempty"`
	URL       string `json:"url,omitempty"`
	Address   string `json:"address,omitempty"`
	HostPort  int    `json:"host_port,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
	// Ready is true once the opened address answers, so a restarting container is not shown as up.
	Ready     bool             `json:"ready"`
	Recreates bool             `json:"recreates"`
	Changes   []exposureChange `json:"changes"`
	Warnings  []string         `json:"warnings,omitempty"`
	// Unrestricted means no subnet limit applies; opening needs allow_unrestricted.
	Unrestricted   bool   `json:"unrestricted"`
	NATReason      string `json:"nat_reason,omitempty"`
	DefaultSeconds int    `json:"default_seconds"`
	MaxSeconds     int    `json:"max_seconds"`
	// Restore is what closing puts back, set while active, so exports never capture the temporary values.
	Restore *lanOpenRestore `json:"restore,omitempty"`
}

type lanOpenRestore struct {
	BindAddress    string                `json:"bind_address"`
	HostPort       *int                  `json:"host_port,omitempty"`
	PublishedPorts []store.PublishedPort `json:"published_ports,omitempty"`
}

type lanOpenRequest struct {
	For string `json:"for,omitempty"`
	// AllowUnrestricted confirms an opening that no subnet limit protects.
	AllowUnrestricted bool `json:"allow_unrestricted,omitempty"`
}

type lanOpenPlan struct {
	exposurePlan
	Subnet       string
	Unrestricted bool
	NATReason    string
}

type lanOpenBlock struct {
	status int
	code   string
	msg    string
}

func isLoopbackBind(v string) bool {
	ip, err := bindaddr.Resolve(v)
	return err == nil && net.ParseIP(ip).IsLoopback()
}

// planLANOpen returns the exposure plan bound to the private address, or why it is refused.
func (rt *Router) planLANOpen(ctx context.Context, svc *store.DesiredService) (lanOpenPlan, *lanOpenBlock) {
	return rt.planLANOpenProbed(ctx, svc, false)
}

// planLANOpenProbed may reuse recent DNS and firewall probes, for previews only.
func (rt *Router) planLANOpenProbed(ctx context.Context, svc *store.DesiredService, cached bool) (lanOpenPlan, *lanOpenBlock) {
	var none lanOpenPlan
	if svc.NodeID != "" {
		return none, &lanOpenBlock{http.StatusConflict, lanOpenBlockedRemoteNode, "only apps on the control plane's own server can be opened on the network"}
	}
	if on, err := desktopmode.Mode(osGetenv); on || err != nil {
		return none, &lanOpenBlock{http.StatusConflict, lanOpenBlockedManagedVM, "the managed VM does not forward app ports to your network"}
	}
	if svc.Port == 0 || !ingress.ServesHTTP(*svc) {
		return none, &lanOpenBlock{http.StatusConflict, lanOpenBlockedNotHTTP, "only apps with an HTTP port can be opened this way"}
	}
	if !isLoopbackBind(svc.BindAddress) {
		return none, &lanOpenBlock{http.StatusConflict, lanOpenBlockedReachable, "this app is already published beyond this server"}
	}
	addr, subnet := privateLANNetwork()
	if addr == "" {
		return none, &lanOpenBlock{http.StatusConflict, lanOpenBlockedNoLAN, "this server has no private network address with a usable subnet"}
	}
	frozen, why, err := rt.freezeCheck(ctx, svc.Name)
	if err != nil {
		rt.logger.Warn("api: lan open: freeze check failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return none, &lanOpenBlock{http.StatusServiceUnavailable, lanOpenBlockedFrozen, "the deploy freeze could not be checked"}
	}
	if frozen {
		return none, &lanOpenBlock{http.StatusLocked, lanOpenBlockedFrozen, "deploy freeze: " + why}
	}
	plan, eerr := rt.planExposure(ctx, svc, exposureRequest{Mode: exposureModeDirect})
	if eerr != nil {
		return none, &lanOpenBlock{eerr.status, lanOpenBlockedPlan, eerr.msg}
	}
	plan.BindAddress = addr
	plan.Recreates = true
	plan.Warnings = append(plan.Warnings, lanOpenWarningAnyone)
	out := lanOpenPlan{Subnet: subnet, NATReason: rt.lanNATReason(ctx, cached)}
	if out.NATReason != "" {
		plan.Warnings = append(plan.Warnings, lanOpenWarningNAT)
	}
	fwKey := fmt.Sprintf("fw:%d:%s", plan.HostPort, subnet)
	if why := rt.lanProbe(ctx, cached, fwKey, func() string { return rt.lanOpenUnenforceable(ctx, plan.HostPort, subnet) }); why != "" {
		// Only a platform without the chain qualifies; a failure on Linux stays closed.
		if rt.exposure == nil || !rt.exposure.Unsupported() {
			return none, &lanOpenBlock{http.StatusConflict, lanOpenBlockedFirewall, why}
		}
		if !rt.lanOpenUnrestrictedAllowed(ctx) {
			return none, &lanOpenBlock{http.StatusConflict, lanOpenBlockedUnrestrictedOff, "this server cannot limit access to your network; the setting " + runtimesettings.KeyLANOpenAllowUnrestricted + " allows opening without that limit"}
		}
		out.Unrestricted = true
		plan.Warnings = append(plan.Warnings, lanOpenWarningUnrestricted)
	}
	changes := plan.Changes[:0:0]
	for _, c := range plan.Changes {
		switch c.Kind {
		case "bind_address":
			c.To = addr
		case "firewall":
			if out.Unrestricted {
				continue
			}
			c.To += " from " + subnet
		}
		changes = append(changes, c)
	}
	plan.Changes = changes
	out.exposurePlan = plan
	return out, nil
}

func (rt *Router) lanNATReason(ctx context.Context, cached bool) string {
	return rt.lanProbe(ctx, cached, "nat:"+rt.publicHost, func() string { return rt.lanOpenBehindNAT(ctx) })
}

func (rt *Router) lanOpenUnrestrictedAllowed(ctx context.Context) bool {
	return rt.runtimeSettings != nil && rt.runtimeSettings.Bool(ctx, runtimesettings.KeyLANOpenAllowUnrestricted)
}

// lanOpenBounds applies the shorter maximum of openings without a subnet limit.
func (rt *Router) lanOpenBounds(ctx context.Context, unrestricted bool) (def, hi time.Duration) {
	def, hi = rt.lanOpenDurations(ctx)
	if !unrestricted {
		return def, hi
	}
	limit := runtimesettings.LANOpenUnrestrictedMax
	if rt.runtimeSettings != nil {
		if v := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyLANOpenUnrestrictedMaxDuration); v > 0 {
			limit = v
		}
	}
	hi = min(hi, limit)
	return min(def, hi), hi
}

func (rt *Router) lanOpenDurations(ctx context.Context) (def, hi time.Duration) {
	def, hi = lanOpenDefault, lanOpenMax
	if rt.runtimeSettings != nil {
		if v := rt.runtimeSettings.Duration(ctx, KeyLANOpenDefaultDuration); v > 0 {
			def = v
		}
		if v := rt.runtimeSettings.Duration(ctx, KeyLANOpenMaxDuration); v > 0 {
			hi = v
		}
	}
	return min(def, hi), hi
}

func (rt *Router) lanOpenState(ctx context.Context, svc *store.DesiredService, st lanOpenStore) (lanOpenResource, error) {
	def, hi := rt.lanOpenDurations(ctx)
	res := lanOpenResource{App: svc.Name, Changes: []exposureChange{}, DefaultSeconds: int(def.Seconds()), MaxSeconds: int(hi.Seconds())}
	o, err := st.GetAppLANOpen(ctx, svc.Name)
	if err != nil {
		return res, err
	}
	if o != nil {
		addr := net.JoinHostPort(o.BindAddress, strconv.Itoa(o.HostPort))
		res.Active, res.Address, res.HostPort, res.ExpiresAt = true, o.BindAddress, o.HostPort, o.ExpiresAt
		res.URL = httpURL(o.BindAddress, o.HostPort)
		res.Ready = svc.BindAddress == o.BindAddress && lanOpenAnswers(ctx, addr)
		def, hi = rt.lanOpenBounds(ctx, o.Unrestricted)
		res.DefaultSeconds, res.MaxSeconds, res.Unrestricted = int(def.Seconds()), int(hi.Seconds()), o.Unrestricted
		res.Warnings = []string{lanOpenWarningAnyone}
		if res.NATReason = rt.lanNATReason(ctx, true); res.NATReason != "" {
			res.Warnings = append(res.Warnings, lanOpenWarningNAT)
		}
		if o.Unrestricted {
			res.Warnings = append(res.Warnings, lanOpenWarningUnrestricted)
		}
		prev, _ := restoreLANOpen(*svc, *o)
		res.Restore = &lanOpenRestore{BindAddress: prev.BindAddress, HostPort: prev.HostPort, PublishedPorts: prev.PublishedPorts}
		return res, nil
	}
	plan, block := rt.planLANOpenProbed(ctx, svc, true)
	if block != nil {
		res.Blocked, res.Reason = block.code, block.msg
		return res, nil
	}
	res.Available, res.Address, res.HostPort, res.Recreates = true, plan.BindAddress, plan.HostPort, plan.Recreates
	res.Changes, res.Warnings = plan.Changes, plan.Warnings
	res.Unrestricted, res.NATReason = plan.Unrestricted, plan.NATReason
	def, hi = rt.lanOpenBounds(ctx, plan.Unrestricted)
	res.DefaultSeconds, res.MaxSeconds = int(def.Seconds()), int(hi.Seconds())
	res.URL = httpURL(plan.BindAddress, plan.HostPort)
	return res, nil
}

func (rt *Router) loadLANOpenApp(w http.ResponseWriter, r *http.Request) (*store.DesiredService, lanOpenStore, bool) {
	st, ok := rt.apps.(lanOpenStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "opening on the network is not available")
		return nil, nil, false
	}
	svc, ok := rt.loadExposureApp(w, r)
	return svc, st, ok
}

func (rt *Router) writeLANOpenState(ctx context.Context, w http.ResponseWriter, name string, st lanOpenStore) {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		rt.internalError(w, "api: lan open: load app failed", err, slog.String("name", name))
		return
	}
	res, err := rt.lanOpenState(ctx, svc, st)
	if err != nil {
		rt.internalError(w, "api: lan open: read state failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleGetAppLANOpen handles GET /api/v1/apps/{name}/open-network: the current opening, or the preview of one.
func (rt *Router) handleGetAppLANOpen(w http.ResponseWriter, r *http.Request) {
	svc, st, ok := rt.loadLANOpenApp(w, r)
	if !ok {
		return
	}
	rt.writeLANOpenState(r.Context(), w, svc.Name, st)
}

// handleOpenAppLAN handles POST /api/v1/apps/{name}/open-network.
func (rt *Router) handleOpenAppLAN(w http.ResponseWriter, r *http.Request) {
	var req lanOpenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	lanOpenMu.Lock()
	defer lanOpenMu.Unlock()
	// Held through the save, so no app deploy or database claims the picked port in between.
	rt.publishedPortsMu.Lock()
	defer rt.publishedPortsMu.Unlock()
	svc, st, ok := rt.loadLANOpenApp(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if rt.refuseIfProtected(w, r, svc.Name) {
		return
	}
	cur, err := st.GetAppLANOpen(ctx, svc.Name)
	if err != nil {
		rt.internalError(w, "api: lan open: read state failed", err, slog.String("name", svc.Name))
		return
	}
	if cur != nil {
		writeError(w, http.StatusConflict, "already open on the network; close it first")
		return
	}
	plan, block := rt.planLANOpen(ctx, svc)
	if block != nil {
		writeError(w, block.status, block.msg)
		return
	}
	if plan.Unrestricted && !req.AllowUnrestricted {
		writeError(w, http.StatusConflict, "anyone on this network could reach the app, because this server cannot limit access; send allow_unrestricted to confirm")
		return
	}
	d, hi := rt.lanOpenBounds(ctx, plan.Unrestricted)
	if req.For != "" {
		v, err := time.ParseDuration(req.For)
		if err != nil || v < lanOpenFloor || v > hi {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("for must be a duration between %s and %s", lanOpenFloor, hi))
			return
		}
		d = v
	}
	ruleID, err := randomFirewallRuleID()
	if err != nil {
		rt.internalError(w, "api: lan open: firewall rule id failed", err, slog.String("name", svc.Name))
		return
	}
	now := time.Now().UTC()
	o := store.AppLANOpen{AppName: svc.Name, Incarnation: svc.Incarnation, OpenedAt: now.Format(time.RFC3339),
		ExpiresAt: now.Add(d).Format(time.RFC3339), OpenedBy: rt.accessActor(r).name, BindAddress: plan.BindAddress, HostPort: plan.HostPort, RuleID: ruleID,
		PrevBind: svc.BindAddress, PrevPublished: svc.PublishedPorts, Unrestricted: plan.Unrestricted, Subnet: plan.Subnet}
	if svc.HostPort != nil {
		o.PrevHostPort = *svc.HostPort
	}
	// The restore record is written first, so a crash midway still gets swept closed.
	if err := st.InsertAppLANOpen(ctx, o); err != nil {
		rt.internalError(w, "api: lan open: save record failed", err, slog.String("name", svc.Name))
		return
	}
	apply := func(s store.DesiredService) store.DesiredService {
		hp := o.HostPort
		s.BindAddress, s.HostPort = o.BindAddress, &hp
		s.PublishedPorts = withoutShadowedPublishedPorts(s.PublishedPorts, hp)
		return s
	}
	rule := store.FirewallRule{ID: ruleID, Port: o.HostPort, Protocol: "tcp", Action: store.FirewallRuleActionAllow,
		Label: exposureRuleLabelPrefix + svc.Name, SourceCIDR: plan.Subnet, CreatedAt: o.OpenedAt}
	// The restriction goes in before the app is published, so the port is never open unfiltered.
	if !o.Unrestricted {
		err = rt.restrictLANOpen(ctx, o, plan.Subnet)
	}
	// An unlimited opening is not published unless its audit row is written first.
	if o.Unrestricted {
		err = rt.auditLANOpenUnrestricted(r, o)
	}
	if err == nil {
		_, err = rt.saveOwned(ctx, apply(*svc), apply)
	}
	// No allow rule is recorded when no limit exists, so nothing claims one.
	if err == nil && !o.Unrestricted {
		err = rt.firewallRules.SaveFirewallRule(ctx, rule)
	}
	if err != nil {
		if cerr := rt.closeLANOpen(context.WithoutCancel(ctx), st, o); cerr != nil {
			rt.logger.Error("api: lan open: rollback failed, the sweep retries", slog.String("name", svc.Name), slog.String("error", cerr.Error()))
		}
		rt.internalError(w, "api: lan open: apply failed", err, slog.String("name", svc.Name))
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: svc.Name, Kind: store.AppEventConfigChange, Title: "Opened on the network",
		Detail: httpURL(o.BindAddress, o.HostPort) + " until " + o.ExpiresAt + lanOpenModeNote(o)})
	rt.nudgeReconciler()
	rt.writeLANOpenState(ctx, w, svc.Name, st)
}

// handleCloseAppLAN handles DELETE /api/v1/apps/{name}/open-network.
func (rt *Router) handleCloseAppLAN(w http.ResponseWriter, r *http.Request) {
	lanOpenMu.Lock()
	defer lanOpenMu.Unlock()
	svc, st, ok := rt.loadLANOpenApp(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	o, err := st.GetAppLANOpen(ctx, svc.Name)
	if err != nil {
		rt.internalError(w, "api: lan open: read state failed", err, slog.String("name", svc.Name))
		return
	}
	if o != nil {
		if err := rt.closeLANOpen(ctx, st, *o); err != nil {
			rt.internalError(w, "api: lan open: close failed", err, slog.String("name", svc.Name))
			return
		}
		rt.recordAppEvent(r, store.AppEvent{AppName: svc.Name, Kind: store.AppEventConfigChange, Title: "Closed on the network", Detail: "closed by request"})
		rt.nudgeReconciler()
	}
	rt.writeLANOpenState(ctx, w, svc.Name, st)
}

// restoreLANOpen undoes only the fields still holding what the opening wrote, so a later manual change survives.
func restoreLANOpen(s store.DesiredService, o store.AppLANOpen) (store.DesiredService, bool) {
	changed := false
	if len(s.PublishedPorts) != len(o.PrevPublished) && slices.Equal(s.PublishedPorts, withoutShadowedPublishedPorts(o.PrevPublished, o.HostPort)) {
		s.PublishedPorts, changed = o.PrevPublished, true
	}
	// A changed bind address means someone took the exposure over, port included.
	if s.BindAddress != o.BindAddress {
		return s, changed
	}
	s.BindAddress, changed = o.PrevBind, true
	if s.HostPort != nil && *s.HostPort == o.HostPort && o.PrevHostPort != o.HostPort {
		s.HostPort = nil
		if o.PrevHostPort > 0 {
			p := o.PrevHostPort
			s.HostPort = &p
		}
	}
	return s, changed
}

// sameIncarnation treats an unrecorded incarnation as a match; restoreLANOpen only undoes what the opening wrote.
func sameIncarnation(app, recorded string) bool {
	return app == "" || recorded == "" || app == recorded
}

// closeLANOpen restores the app, removes the opening's firewall rule and then the record; any failure keeps the record for a retry.
// The subnet restriction stays until the container has stopped publishing the address.
func (rt *Router) closeLANOpen(ctx context.Context, st lanOpenStore, o store.AppLANOpen) error {
	svc, err := rt.apps.GetDesiredService(ctx, o.AppName)
	switch {
	case errors.Is(err, store.ErrServiceNotFound):
	case err != nil:
		return fmt.Errorf("api: close lan open: %w", err)
	case sameIncarnation(svc.Incarnation, o.Incarnation):
		if next, changed := restoreLANOpen(*svc, o); changed {
			rebase := func(fresh store.DesiredService) store.DesiredService {
				out, _ := restoreLANOpen(fresh, o)
				return out
			}
			if _, err = rt.saveOwned(ctx, next, rebase); err != nil {
				return fmt.Errorf("api: close lan open: %w", err)
			}
		}
	}
	if err := rt.firewallRules.DeleteFirewallRule(ctx, o.RuleID); err != nil && !errors.Is(err, store.ErrFirewallRuleNotFound) {
		return fmt.Errorf("api: close lan open: %w", err)
	}
	if err := st.DeleteAppLANOpen(ctx, o.AppName); err != nil {
		return fmt.Errorf("api: close lan open: %w", err)
	}
	if err := rt.releaseLANRestrictions(ctx, st); err != nil {
		rt.logger.Warn("api: lan open: restriction release failed, the sweep retries", slog.String("error", err.Error()))
	}
	return nil
}

// SweepLANOpens closes every opening past its expiry or no longer limited to its subnet; an unreadable expiry counts as past.
func (rt *Router) SweepLANOpens(ctx context.Context, now time.Time) (int, error) {
	st, ok := rt.apps.(lanOpenStore)
	if !ok {
		return 0, nil
	}
	lanOpenMu.Lock()
	defer lanOpenMu.Unlock()
	all, err := st.ListAppLANOpens(ctx)
	if err != nil {
		return 0, fmt.Errorf("api: sweep lan opens: %w", err)
	}
	closed := 0
	var errs []error
	for _, o := range all {
		if at, perr := time.Parse(time.RFC3339, o.ExpiresAt); perr == nil && now.Before(at) {
			aerr := rt.assertLANOpen(ctx, o)
			if aerr == nil {
				continue
			}
			rt.logger.Warn("api: lan open: closing early", slog.String("name", o.AppName), slog.String("error", aerr.Error()))
		}
		if err := rt.closeLANOpen(ctx, st, o); err != nil {
			errs = append(errs, fmt.Errorf("app %q: %w", o.AppName, err))
			continue
		}
		closed++
		rt.auditLANOpenExpired(ctx, o)
		rt.nudgeReconciler()
	}
	errs = append(errs, rt.releaseLANRestrictions(ctx, st))
	return closed, errors.Join(errs...)
}

func lanOpenModeNote(o store.AppLANOpen) string {
	if o.Unrestricted {
		return ", without a subnet limit"
	}
	return ""
}

func (rt *Router) auditLANOpenUnrestricted(r *http.Request, o store.AppLANOpen) error {
	if rt.auditLog == nil {
		return errors.New("api: lan open: the audit log is not available")
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return fmt.Errorf("api: lan open: audit id: %w", err)
	}
	a := rt.accessActor(r)
	body, _ := json.Marshal(map[string]any{"app": o.AppName, "unrestricted": true, "address": o.BindAddress, "host_port": o.HostPort, "expires_at": o.ExpiresAt})
	if err := rt.auditLog.SaveAuditEntry(r.Context(), store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWriteSensitive, Method: auditMethodEvent, Path: "/api/v1/apps/" + o.AppName + "/open-network",
		StatusCode: http.StatusOK, CreatedAt: store.FormatAuditTime(time.Now()), Action: auditActionLANOpenUnrestricted, Detail: string(body),
	}); err != nil {
		return fmt.Errorf("api: lan open: audit: %w", err)
	}
	return nil
}

func (rt *Router) auditLANOpenExpired(ctx context.Context, o store.AppLANOpen) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: lan open audit id failed", slog.String("error", err.Error()))
		return
	}
	body, _ := json.Marshal(map[string]any{"app": o.AppName, "host_port": o.HostPort, "expired_at": o.ExpiresAt, "unrestricted": o.Unrestricted})
	if err := rt.auditLog.SaveAuditEntry(ctx, store.AuditEntry{
		ID: id, ActorType: auditActorSystem, ActorID: "lan-open-sweep", ActorName: "network opening expiry",
		Ability: AbilityWriteSensitive, Method: auditMethodEvent, Path: "/api/v1/apps/" + o.AppName + "/open-network",
		StatusCode: http.StatusOK, CreatedAt: store.FormatAuditTime(time.Now()), Action: auditActionLANOpenExpired, Detail: string(body),
	}); err != nil {
		rt.logger.Warn("api: lan open audit save failed", slog.String("error", err.Error()))
	}
}

// RunLANOpenSweeper sweeps once at boot, so openings that expired while down close at once, then on an interval. It schedules ticks on a timer and returns at once.
func (rt *Router) RunLANOpenSweeper(ctx context.Context) error {
	interval := lanOpenSweepDefault
	if v, err := time.ParseDuration(os.Getenv(envLANOpenSweepInterval)); err == nil && v > 0 {
		interval = v
	}
	sweep := func(ctx context.Context) error {
		_, err := rt.SweepLANOpens(ctx, time.Now())
		return err
	}
	if err := sweep(ctx); err != nil {
		rt.logger.Warn("api: lan open sweep failed", slog.String("error", err.Error()))
	}
	footprint.Schedule(ctx, "lan open sweep", interval, rt.logger, sweep)
	return nil
}
