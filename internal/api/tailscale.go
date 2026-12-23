package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/privateaccess"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/tailscale"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tailnet"
)

const (
	maxTailscaleBody = 8 << 10

	tailscaleKeyWarnEnv     = "APP_TAILSCALE_KEY_EXPIRY_WARN"
	defaultTailscaleKeyWarn = 14 * 24 * time.Hour

	tailscaleModeOff       = "off"
	tailscaleModeContainer = "container"
	tailscaleModeHost      = "host"

	tailscaleTargetDashboard = "dashboard"
	tailscaleTargetApp       = "app"

	hubProviderTailscale       = "tailscale"
	tailscaleFunnelStepUp      = "This opens an address to the public internet."
	tailscaleNoMasterKey       = "tailscale is not configured on this control plane (no master key set)"
	tailscaleSynologyCLI       = "/var/packages/Tailscale/target/bin/tailscale"
	tailscaleAppRulesWarning   = "sign-in rules, basic auth and other settings of the app's domains do not apply at this address"
	tailscalePublicWarning     = "anyone on the internet can open this address"
	tailscaleDashboardLoopback = "the dashboard listens on loopback only, so the Tailscale container cannot reach it; use Tailscale on the host instead"
)

// tailscaleHostStatus reads a daemon already on this host; replaced in tests.
var tailscaleHostStatus = tailnet.ReadHost

// TailscaleStore is the store surface of the Tailscale settings and serves.
type TailscaleStore interface {
	GetTailscaleSettings(ctx context.Context) (store.TailscaleSettings, error)
	UpdateTailscaleSettings(ctx context.Context, s store.TailscaleSettings) error
	DisconnectTailscale(ctx context.Context) error
	ListTailscaleServes(ctx context.Context) ([]store.TailscaleServe, error)
	SaveTailscaleServe(ctx context.Context, s store.TailscaleServe) error
	DeleteTailscaleServe(ctx context.Context, app string) error
	TailscaleStateKept(ctx context.Context) (bool, error)
}

// TailscaleSecrets keeps the auth key.
type TailscaleSecrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
	DeleteAll(ctx context.Context, serviceName string) error
}

// tailscaleNode is one device as its own daemon reports it.
type tailscaleNode struct {
	Tailnet       string     `json:"tailnet"`
	Name          string     `json:"name"`
	URL           string     `json:"url,omitempty"`
	Addresses     []string   `json:"addresses"`
	MagicDNS      bool       `json:"magic_dns"`
	HTTPS         bool       `json:"https"`
	FunnelAllowed bool       `json:"funnel_allowed"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	ExpiresSoon   bool       `json:"expires_soon"`
	Version       string     `json:"version,omitempty"`
}

type tailscaleServe struct {
	Target   string   `json:"target"`
	App      string   `json:"app,omitempty"`
	Port     int      `json:"port"`
	URL      string   `json:"url,omitempty"`
	Public   bool     `json:"public"`
	Warnings []string `json:"warnings,omitempty"`
}

// tailscaleGuide is a command for the operator to run; it is never run here.
type tailscaleGuide struct {
	Target  string `json:"target"`
	App     string `json:"app,omitempty"`
	URL     string `json:"url,omitempty"`
	Command string `json:"command"`
	Undo    string `json:"undo"`
}

// tailscaleHost is Tailscale installed on the host itself, which is only looked at.
type tailscaleHost struct {
	Detected bool `json:"detected"`
	// Source is "daemon" when its status could be read, "interface" when only the address is known.
	Source string           `json:"source,omitempty"`
	Node   *tailscaleNode   `json:"node,omitempty"`
	Guide  []tailscaleGuide `json:"guide"`
}

type tailscaleResource struct {
	// Mode is "container", "host" or "off".
	Mode     string   `json:"mode"`
	Enabled  bool     `json:"enabled"`
	KeySaved bool     `json:"key_saved"`
	Hostname string   `json:"hostname,omitempty"`
	Tags     []string `json:"tags"`
	// Status is connected, connecting, degraded, error or disconnected.
	Status  string `json:"status"`
	Problem string `json:"problem,omitempty"`
	Message string `json:"message,omitempty"`
	// Commands fix the problem and are never run here.
	Commands []string         `json:"commands,omitempty"`
	Node     *tailscaleNode   `json:"node,omitempty"`
	Serves   []tailscaleServe `json:"serves"`
	// DashboardBlocked says why the container cannot serve the dashboard.
	DashboardBlocked string        `json:"dashboard_blocked,omitempty"`
	FunnelPorts      []int         `json:"funnel_ports"`
	Host             tailscaleHost `json:"host"`
}

type updateTailscaleRequest struct {
	Enabled *bool `json:"enabled,omitempty"`
	// AuthKey is write only; empty keeps the stored one.
	AuthKey  string    `json:"auth_key,omitempty"`
	Hostname *string   `json:"hostname,omitempty"`
	Tags     *[]string `json:"tags,omitempty"`
}

type tailscaleServeRequest struct {
	Target string `json:"target"`
	App    string `json:"app,omitempty"`
	// Port 0 picks one.
	Port   int  `json:"port,omitempty"`
	Public bool `json:"public,omitempty"`
	// ConfirmPublic is required with Public, which opens the address to the internet.
	ConfirmPublic bool `json:"confirm_public,omitempty"`
}

// WithTailscaleSecrets enables changing the Tailscale connection; without it changes return 501.
func WithTailscaleSecrets(s TailscaleSecrets) Option {
	// ref: 6b7029a6e9db
	return func(rt *Router) { rt.tailscaleSecrets = s }
}

func toTailscaleNode(st tailnet.Status) *tailscaleNode {
	n := &tailscaleNode{
		Tailnet: st.Tailnet, Name: st.DNSName, Addresses: st.IPs, MagicDNS: st.MagicDNS, HTTPS: st.HTTPS,
		FunnelAllowed: st.FunnelAllowed, ExpiresAt: st.KeyExpiry, Version: st.Version,
	}
	if n.Addresses == nil {
		n.Addresses = []string{}
	}
	if st.HTTPS {
		n.URL = tailnet.URL(st.DNSName, tailnet.DefaultHTTPSPort)
	}
	if st.KeyExpiry != nil {
		warn := defaultTailscaleKeyWarn
		if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(tailscaleKeyWarnEnv))); err == nil && d > 0 {
			warn = d
		}
		n.ExpiresSoon = time.Until(*st.KeyExpiry) < warn
	}
	return n
}

var tailscaleProblems = map[string]string{
	tailscale.ReasonBadKey:           "bad_key",
	tailscale.ReasonBadTags:          "bad_tags",
	tailscale.ReasonNeedsLogin:       "needs_login",
	tailscale.ReasonNeedsApproval:    "needs_approval",
	tailscale.ReasonHTTPSDisabled:    "https_disabled",
	tailscale.ReasonFunnelNotAllowed: "funnel_not_allowed",
	tailscale.ReasonOriginBlocked:    "firewall",
	tailscale.ReasonAppUnreachable:   "app_unreachable",
}

// tailscaleDegraded are the problems of a node that is itself connected.
var tailscaleDegraded = []string{
	tailscale.ReasonHTTPSDisabled, tailscale.ReasonFunnelNotAllowed, tailscale.ReasonOriginBlocked, tailscale.ReasonAppUnreachable,
}

func tailscaleStatus(conditions []reconcile.Condition) (status, problem, message string, commands []string) {
	for _, c := range conditions {
		if c.Type != reconcile.ConditionTypeReady {
			continue
		}
		lines := strings.Split(c.Message, "\n")
		switch {
		case c.Status == reconcile.ConditionTrue:
			return "connected", "", "", nil
		case c.Status == reconcile.ConditionFalse && slices.Contains(tailscaleDegraded, c.Reason):
			return "degraded", tailscaleProblems[c.Reason], lines[0], lines[1:]
		case c.Status == reconcile.ConditionFalse:
			return "error", tailscaleProblems[c.Reason], lines[0], nil
		case c.Reason == tailscale.ReasonConnecting:
			return "connecting", "", lines[0], nil
		}
	}
	return "disconnected", "", "", nil
}

func (rt *Router) tailscaleResource(ctx context.Context, s store.TailscaleSettings) (tailscaleResource, error) {
	res := tailscaleResource{
		Mode: tailscaleModeOff, Enabled: s.Enabled, Hostname: s.Hostname, Tags: s.Tags, Status: "disconnected",
		Serves: []tailscaleServe{}, FunnelPorts: tailnet.FunnelPorts(),
	}
	if res.Tags == nil {
		res.Tags = []string{}
	}
	if tailnet.DashboardOrigin(rt.dashboardListenAddr) == "" {
		res.DashboardBlocked = tailscaleDashboardLoopback
	}
	if rt.tailscaleSecrets != nil {
		saved, err := rt.tailscaleSecrets.Exists(ctx, store.TailscaleSecretsKey(), store.TailscaleAuthKeyEnvKey)
		if err != nil {
			return res, err
		}
		res.KeySaved = saved
	}
	name := ""
	if s.Enabled {
		res.Mode = tailscaleModeContainer
		conditions, err := rt.deploys.GetConditions(ctx, tailscale.ControllerName)
		if err != nil {
			return res, err
		}
		res.Status, res.Problem, res.Message, res.Commands = tailscaleStatus(conditions)
		if st, ok := rt.tailscaleNodeStatus(ctx); ok {
			res.Node, name = toTailscaleNode(st), st.DNSName
		}
	}
	rows, err := rt.tailscale.ListTailscaleServes(ctx)
	if err != nil {
		return res, err
	}
	for _, row := range rows {
		res.Serves = append(res.Serves, toTailscaleServe(row, name))
	}
	if res.Host, err = rt.tailscaleHost(ctx); err != nil {
		return res, err
	}
	if res.Mode == tailscaleModeOff && res.Host.Detected {
		res.Mode = tailscaleModeHost
		res.Status = "connected"
	}
	return res, nil
}

func toTailscaleServe(row store.TailscaleServe, dnsName string) tailscaleServe {
	out := tailscaleServe{Target: tailscaleTargetDashboard, App: row.App, Port: row.Port, URL: tailnet.URL(dnsName, row.Port), Public: row.Funnel}
	if row.App != "" {
		out.Target = tailscaleTargetApp
		out.Warnings = append(out.Warnings, tailscaleAppRulesWarning)
	}
	if row.Funnel {
		out.Warnings = append(out.Warnings, tailscalePublicWarning)
	}
	return out
}

func (rt *Router) tailscaleNodeStatus(ctx context.Context) (tailnet.Status, bool) {
	if rt.execRuntime == nil {
		return tailnet.Status{}, false
	}
	runtime, err := rt.execRuntime("")
	if err != nil {
		return tailnet.Status{}, false
	}
	st, found, err := tailscale.ReadStatus(ctx, runtime, rt.brand.ShortName)
	if err != nil {
		// Normal while the container starts; the condition already says so.
		rt.logger.Debug("api: read tailscale status", slog.String("error", err.Error()))
	}
	return st, found && st.Running()
}

// tailscaleHost looks for Tailscale on the host and writes out the commands that publish through it.
func (rt *Router) tailscaleHost(ctx context.Context) (tailscaleHost, error) {
	out := tailscaleHost{Guide: []tailscaleGuide{}}
	dnsName := ""
	if st, found := tailscaleHostStatus(ctx); found && st.Running() {
		out.Detected, out.Source, out.Node, dnsName = true, "daemon", toTailscaleNode(st), st.DNSName
	} else {
		for _, l := range privateaccess.Detect(privateAccessInterfaces()) {
			if l.Kind == privateaccess.KindTailscale {
				out.Detected, out.Source, out.Node = true, "interface", &tailscaleNode{Addresses: l.Addresses}
				break
			}
		}
	}
	if !out.Detected {
		return out, nil
	}
	bin := "tailscale"
	if hostIsSynology() {
		bin = tailscaleSynologyCLI
	}
	used := map[int]bool{}
	add := func(target, app string, local int) {
		port := nextTailscalePort(used, target)
		used[port] = true
		p := strconv.Itoa(port)
		out.Guide = append(out.Guide, tailscaleGuide{
			Target: target, App: app, URL: tailnet.URL(dnsName, port),
			Command: "sudo " + bin + " serve --bg --https=" + p + " http://127.0.0.1:" + strconv.Itoa(local),
			Undo:    "sudo " + bin + " serve --https=" + p + " off",
		})
	}
	if port := listenPort(rt.dashboardListenAddr); port > 0 {
		add(tailscaleTargetDashboard, "", port)
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return out, err
	}
	for _, s := range svcs {
		// Serve on the host only forwards to loopback, so the port must be bound there too.
		if s.NodeID != "" || s.HostPort == nil || *s.HostPort <= 0 {
			continue
		}
		if sc := privateaccess.Classify(s.BindAddress); sc == privateaccess.ScopeLoopback || s.BindAddress == "public" || s.BindAddress == "0.0.0.0" {
			add(tailscaleTargetApp, s.Name, *s.HostPort)
		}
	}
	return out, nil
}

func listenPort(addr string) int {
	i := strings.LastIndex(addr, ":")
	if i < 0 {
		return 0
	}
	p, _ := strconv.Atoi(addr[i+1:])
	return p
}

// nextTailscalePort prefers 443 for the dashboard and leaves it free for it otherwise.
func nextTailscalePort(used map[int]bool, target string) int {
	candidates := tailnet.FunnelPorts()
	if target != tailscaleTargetDashboard {
		candidates = candidates[1:]
	}
	for _, p := range candidates {
		if !used[p] {
			return p
		}
	}
	p := candidates[0] + 1
	for used[p] {
		p++
	}
	return p
}

func (rt *Router) writeTailscale(w http.ResponseWriter, r *http.Request) {
	s, err := rt.tailscale.GetTailscaleSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: get tailscale settings failed", err)
		return
	}
	res, err := rt.tailscaleResource(r.Context(), s)
	if err != nil {
		rt.internalError(w, "api: read tailscale state failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleGetTailscale returns the Tailscale connection, what it serves and any Tailscale found on the host. The auth key is never returned.
func (rt *Router) handleGetTailscale(w http.ResponseWriter, r *http.Request) {
	rt.writeTailscale(w, r)
}

func applyTailscaleRequest(s *store.TailscaleSettings, req updateTailscaleRequest) string {
	if req.Enabled != nil {
		s.Enabled = *req.Enabled
	}
	if req.Hostname != nil {
		s.Hostname = strings.ToLower(strings.TrimSpace(*req.Hostname))
		if s.Hostname != "" && !tailnet.ValidHostname(s.Hostname) {
			return "hostname must be one name of letters, digits and dashes"
		}
	}
	if req.Tags != nil {
		s.Tags = nil
		for _, t := range *req.Tags {
			if t = strings.TrimSpace(t); !tailnet.ValidTag(t) {
				return "tags must look like tag:server"
			}
			s.Tags = append(s.Tags, t)
		}
	}
	if req.AuthKey != "" && !tailnet.ValidKey(req.AuthKey) {
		return "auth_key must be a Tailscale auth key (tskey-auth-...) or OAuth client secret (tskey-client-...), not the whole command"
	}
	if tailnet.KeyNeedsTags(req.AuthKey) && len(s.Tags) == 0 {
		return "an OAuth client secret needs at least one tag"
	}
	return ""
}

// handleUpdateTailscale runs the Tailscale container with a new or the stored auth key, or pauses it.
func (rt *Router) handleUpdateTailscale(w http.ResponseWriter, r *http.Request) {
	if rt.tailscaleSecrets == nil {
		writeError(w, http.StatusNotImplemented, tailscaleNoMasterKey)
		return
	}
	req, ok := decodeJSON[updateTailscaleRequest](w, r, maxTailscaleBody, decodeStrict())
	if !ok {
		return
	}
	ctx := r.Context()
	s, err := rt.tailscale.GetTailscaleSettings(ctx)
	if err != nil {
		rt.internalError(w, "api: get tailscale settings failed", err)
		return
	}
	req.AuthKey = strings.TrimSpace(req.AuthKey)
	if msg := applyTailscaleRequest(&s, req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	saved, err := rt.tailscaleSecrets.Exists(ctx, store.TailscaleSecretsKey(), store.TailscaleAuthKeyEnvKey)
	if err != nil {
		rt.internalError(w, "api: check tailscale key failed", err)
		return
	}
	if s.Enabled && !saved && req.AuthKey == "" {
		writeError(w, http.StatusBadRequest, "auth_key is required the first time tailscale is turned on")
		return
	}
	if req.AuthKey != "" {
		if err := rt.tailscaleSecrets.SetValue(ctx, store.TailscaleSecretsKey(), store.TailscaleAuthKeyEnvKey, req.AuthKey); err != nil {
			rt.internalError(w, "api: save tailscale key failed", err)
			return
		}
	}
	if err := rt.tailscale.UpdateTailscaleSettings(ctx, s); err != nil {
		rt.internalError(w, "api: update tailscale settings failed", err)
		return
	}
	rt.tailscaleChanged(ctx, s.Enabled)
	rt.writeTailscale(w, r)
}

// tailscaleChanged drops the last pass's verdict, so a changed key never keeps reading "connected".
func (rt *Router) tailscaleChanged(ctx context.Context, enabled bool) {
	if st, ok := rt.deploys.(reconcile.Store); ok {
		cond := reconcile.Condition{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionUnknown, Reason: "Disabled"}
		if enabled {
			cond.Reason, cond.Message = tailscale.ReasonConnecting, "applying the new settings"
		}
		if err := st.UpsertConditions(ctx, tailscale.ControllerName, []reconcile.Condition{cond}); err != nil {
			rt.logger.Warn("api: reset tailscale status failed", slog.String("error", err.Error()))
		}
	}
	rt.nudgeReconciler()
}

// handleDisconnectTailscale forgets the key and removes only what Levelrail created. Tailscale on the host is not touched.
func (rt *Router) handleDisconnectTailscale(w http.ResponseWriter, r *http.Request) {
	if rt.tailscaleSecrets == nil {
		writeError(w, http.StatusNotImplemented, tailscaleNoMasterKey)
		return
	}
	if err := rt.tailscaleSecrets.DeleteAll(r.Context(), store.TailscaleSecretsKey()); err != nil {
		rt.internalError(w, "api: clear tailscale key failed", err)
		return
	}
	if err := rt.tailscale.DisconnectTailscale(r.Context()); err != nil {
		rt.internalError(w, "api: disconnect tailscale failed", err)
		return
	}
	rt.tailscaleChanged(r.Context(), false)
	rt.writeTailscale(w, r)
}

// tailscaleServeApp resolves the request's target to a row name; a non-empty message refuses it.
func (rt *Router) tailscaleServeApp(ctx context.Context, req tailscaleServeRequest) (app string, status int, msg string, err error) {
	switch req.Target {
	case tailscaleTargetDashboard:
		if tailnet.DashboardOrigin(rt.dashboardListenAddr) == "" {
			return "", http.StatusConflict, tailscaleDashboardLoopback, nil
		}
		return "", 0, "", nil
	case tailscaleTargetApp:
	default:
		return "", http.StatusBadRequest, "target must be dashboard or app", nil
	}
	if req.App == "" {
		return "", http.StatusBadRequest, "app is required", nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, req.App)
	if errors.Is(err, store.ErrServiceNotFound) {
		return "", http.StatusNotFound, "app not found", nil
	}
	if err != nil {
		return "", 0, "", err
	}
	switch {
	case svc.NodeID != "":
		return "", http.StatusConflict, "this app runs on another server, which the Tailscale container cannot reach", nil
	case svc.Port <= 0 || svc.AppID == "":
		return "", http.StatusConflict, "this app has no web port to serve", nil
	}
	return svc.Name, 0, "", nil
}

// handleTailscaleServe publishes the dashboard or an app on the tailnet, or on the internet when that is confirmed.
func (rt *Router) handleTailscaleServe(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[tailscaleServeRequest](w, r, maxTailscaleBody, decodeStrict())
	if !ok {
		return
	}
	ctx := r.Context()
	s, err := rt.tailscale.GetTailscaleSettings(ctx)
	if err != nil {
		rt.internalError(w, "api: get tailscale settings failed", err)
		return
	}
	if !s.Enabled {
		writeError(w, http.StatusConflict, "connect tailscale with an auth key first")
		return
	}
	app, status, msg, err := rt.tailscaleServeApp(ctx, req)
	if err != nil {
		rt.internalError(w, "api: tailscale serve: load app failed", err)
		return
	}
	if msg != "" {
		writeError(w, status, msg)
		return
	}
	rows, err := rt.tailscale.ListTailscaleServes(ctx)
	if err != nil {
		rt.internalError(w, "api: list tailscale serves failed", err)
		return
	}
	row := store.TailscaleServe{App: app, Port: req.Port, Funnel: req.Public}
	used := map[int]bool{}
	for _, other := range rows {
		if other.App != app {
			used[other.Port] = true
		} else if row.Port == 0 && (!req.Public || slices.Contains(tailnet.FunnelPorts(), other.Port)) {
			row.Port = other.Port
		}
	}
	if row.Port == 0 {
		row.Port = nextTailscalePort(used, req.Target)
	}
	if row.Port < 1 || row.Port > 65535 {
		writeError(w, http.StatusBadRequest, "port must be between 1 and 65535")
		return
	}
	if used[row.Port] {
		writeError(w, http.StatusConflict, "another service already uses that port")
		return
	}
	if req.Public && !rt.tailscalePublicAllowed(w, r, req, row.Port) {
		return
	}
	if err := rt.tailscale.SaveTailscaleServe(ctx, row); err != nil {
		if errors.Is(err, store.ErrTailscalePortTaken) {
			writeError(w, http.StatusConflict, "another service already uses that port")
			return
		}
		rt.internalError(w, "api: save tailscale serve failed", err)
		return
	}
	rt.nudgeReconciler()
	rt.writeTailscale(w, r)
}

// tailscaleConfirmError is the refusal of an unconfirmed public address.
type tailscaleConfirmError struct {
	Error    string   `json:"error"`
	Message  string   `json:"message"`
	Warnings []string `json:"warnings"`
}

// tailscalePublicAllowed gates Funnel: the right port, an explicit confirm, and a
// second factor. False means a response was written.
func (rt *Router) tailscalePublicAllowed(w http.ResponseWriter, r *http.Request, req tailscaleServeRequest, port int) bool {
	if !slices.Contains(tailnet.FunnelPorts(), port) {
		writeError(w, http.StatusBadRequest, "public addresses can only use port 443, 8443 or 10000")
		return false
	}
	if !req.ConfirmPublic {
		warnings := []string{tailscalePublicWarning}
		if req.Target != tailscaleTargetDashboard {
			warnings = append(warnings, tailscaleAppRulesWarning)
		}
		writeJSON(w, http.StatusConflict, tailscaleConfirmError{
			Error: "confirm_required", Warnings: warnings,
			Message: strings.Join(warnings, "; ") + "; send confirm_public to proceed",
		})
		return false
	}
	return rt.requireHubStepUp(w, r, hubProviderTailscale, true, tailscaleFunnelStepUp)
}

// handleTailscaleUnserve stops serving one app (?app=), or the dashboard without it.
func (rt *Router) handleTailscaleUnserve(w http.ResponseWriter, r *http.Request) {
	app := r.URL.Query().Get("app")
	if !rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusNotFound, "app not found"), appRef(app)) {
		return
	}
	if err := rt.tailscale.DeleteTailscaleServe(r.Context(), app); err != nil {
		rt.internalError(w, "api: delete tailscale serve failed", err)
		return
	}
	rt.nudgeReconciler()
	rt.writeTailscale(w, r)
}
