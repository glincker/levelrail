package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/appaddr"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/privnet"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Outcomes of a connection check.
const (
	addressCheckOK         = "ok"
	addressCheckFailed     = "failed"
	addressCheckNotChecked = "not_checked"
)

const (
	addressNoFixWorks      = "connection_works"
	addressNoFixCheckFirst = "check_first"
	addressProbeOutputCap  = 4 << 10

	envAddressCheckBudget     = "APP_NETWORK_ADDRESS_CHECK_BUDGET"
	defaultAddressCheckBudget = 30 * time.Second
	envAddressCheckTTL        = "APP_NETWORK_ADDRESS_CHECK_TTL"
	defaultAddressCheckTTL    = 5 * time.Minute
	// A constant script: host and port arrive as $1 and $2, never inside the script text.
	addressBashProbe = `exec 3<>"/dev/tcp/$1/$2"`
)

// appAddressChecks remembers check results until the next restart. The zero value is ready.
type appAddressChecks struct {
	mu      sync.Mutex
	results map[string]addressCheckResult
}

type addressCheckResult struct {
	outcome string
	at      time.Time
}

func (c *appAddressChecks) set(id, result string) {
	// ref: 8ef4e4d59d44
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.results == nil {
		c.results = map[string]addressCheckResult{}
	}
	c.results[id] = addressCheckResult{outcome: result, at: time.Now()}
}

func (c *appAddressChecks) get(id string) addressCheckResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.results[id]
}

func (c *appAddressChecks) anyFailed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range c.results {
		if r.outcome == addressCheckFailed {
			return true
		}
	}
	return false
}

// addressWorld is one read of the desired state the analysis needs.
type addressWorld struct {
	world      appaddr.World
	services   map[string]*store.DesiredService
	hidden     map[string][]string
	notChecked []apiclient.AppAddressNotChecked
}

// loadAddressWorld reads every app, since any of them can be a target. Secret values are left out,
// so no reader of the world can show a part of one.
func (rt *Router) loadAddressWorld(ctx context.Context) (addressWorld, error) {
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return addressWorld{}, fmt.Errorf("list services: %w", err)
	}
	settings, known := rt.appOverridesForList(ctx)
	out := addressWorld{services: map[string]*store.DesiredService{}, hidden: map[string][]string{}}
	w := appaddr.World{LocalNodeID: rt.localNodeID, MeshZone: rt.meshZone}
	for _, s := range all {
		if store.IsCanaryService(s.Name) {
			continue
		}
		overrides := settings[s.Name].SensitiveOverrides
		s.Env = maps.Clone(s.Env)
		maps.DeleteFunc(s.Env, func(k, _ string) bool {
			hide := hiddenAddressEnv(k, overrides, known)
			if hide {
				out.hidden[s.Name] = append(out.hidden[s.Name], k)
			}
			return hide
		})
		w.Services = append(w.Services, s)
	}
	if cfg := rt.privateNetworks; cfg != nil && cfg.Store != nil {
		if w.Networks, w.Rules, w.Apps, err = privnet.Load(ctx, cfg.Store); err != nil {
			return addressWorld{}, err
		}
	} else {
		w.NetworksOff = true
		seen := map[string]bool{}
		for _, s := range w.Services {
			if s.AppID != "" && !seen[s.AppID] {
				seen[s.AppID] = true
				w.Apps = append(w.Apps, store.App{ID: s.AppID, Name: s.AppID, ProjectID: s.ProjectID})
			}
		}
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return addressWorld{}, fmt.Errorf("list databases: %w", err)
	}
	for _, d := range dbs {
		w.Databases = append(w.Databases, d.Name)
	}
	for i := range w.Services {
		out.services[w.Services[i].Name] = &w.Services[i]
	}
	out.world = w
	return out, nil
}

func addressInFilter(s *store.DesiredService, app, project string) bool {
	return (app == "" || s.Name == app) && (project == "" || s.ProjectID == project)
}

// hiddenAddressEnv reports a variable whose value is treated as a secret, by the owner's choice or its name.
// Unreadable settings hide everything.
func hiddenAddressEnv(key string, overrides map[string]bool, known bool) bool {
	if !known {
		return true
	}
	if v, ok := overrides[key]; ok {
		return v
	}
	hidden, _ := envredact.Classify(key, "", nil)
	return hidden
}

// noteNotChecked lists the secret variables that look like addresses. Their values are never read here.
func (rt *Router) noteNotChecked(ctx context.Context, w *addressWorld, app, project string, canSee func(string) bool) error {
	for _, svc := range w.world.Services {
		if !addressInFilter(&svc, app, project) || !canSee(svc.Name) {
			continue
		}
		keys := slices.DeleteFunc(append(store.SecretEnvNames(svc.SecretEnv), w.hidden[svc.Name]...), func(k string) bool { return !appaddr.AddressKey(k) })
		if len(keys) == 0 {
			continue
		}
		owned, err := rt.modelOwnedEnv(ctx, svc.Name)
		if err != nil {
			return err
		}
		slices.Sort(keys)
		for _, k := range slices.Compact(keys) {
			if !owned[k] {
				w.notChecked = append(w.notChecked, apiclient.AppAddressNotChecked{App: svc.Name, Key: k})
			}
		}
	}
	return nil
}

// appAddressFindings are the findings of the filtered apps that name nothing the caller cannot see.
func (rt *Router) appAddressFindings(r *http.Request, app, project string) (addressWorld, []appaddr.Finding, error) {
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		return addressWorld{}, nil, err
	}
	w, err := rt.loadAddressWorld(r.Context())
	if err != nil {
		return addressWorld{}, nil, err
	}
	if err := rt.noteNotChecked(r.Context(), &w, app, project, canSee); err != nil {
		return addressWorld{}, nil, err
	}
	var out []appaddr.Finding
	for _, f := range appaddr.Analyze(w.world) {
		if addressInFilter(w.services[f.App], app, project) && canSee(f.App) && (f.Target == "" || canSee(f.Target)) {
			out = append(out, f)
		}
	}
	return w, out, nil
}

func (rt *Router) appAddressResource(ctx context.Context, f appaddr.Finding) apiclient.AppAddressFinding {
	check := rt.addressChecks.get(f.ID)
	// An old failure proves nothing about now, so it no longer allows this fix.
	if f.NeedsCheck && check.outcome == addressCheckFailed && time.Since(check.at) > rt.tunableDuration(ctx, runtimesettings.KeyNetworkAddressCheckTTL, envAddressCheckTTL, defaultAddressCheckTTL) {
		check = addressCheckResult{}
	}
	out := apiclient.AppAddressFinding{
		ID: f.ID, App: f.App, Key: f.Key,
		Current: apiclient.AppAddressEndpoint{Scheme: f.Scheme, Host: f.Host, Port: f.Port},
		Kind:    f.Kind, Problems: f.Problems, Severity: f.Severity, Target: f.Target,
		Message: f.Explain(), Check: check.outcome, Fixable: f.Fixable(), NoFix: f.NoFix,
	}
	// A connection that works disproves the finding's fix.
	switch {
	case out.Check == addressCheckOK:
		out.Fixable, out.NoFix = false, addressNoFixWorks
	case out.Fixable && f.NeedsCheck && out.Check != addressCheckFailed:
		out.Fixable, out.NoFix = false, addressNoFixCheckFirst
	}
	if !out.Fixable {
		return out
	}
	if f.ChangesValue() {
		out.NewAddr = &apiclient.AppAddressEndpoint{Scheme: f.NewScheme, Host: f.NewHost, Port: f.NewPort}
	}
	if f.NeedsRule {
		out.Rule = &apiclient.AppAddressRule{From: f.AppID, To: f.TargetAppID}
	}
	return out
}

func (rt *Router) writeAppAddresses(ctx context.Context, w http.ResponseWriter, world addressWorld, findings []appaddr.Finding) {
	out := apiclient.AppAddressList{Findings: []apiclient.AppAddressFinding{}, NotChecked: []apiclient.AppAddressNotChecked{}}
	for _, f := range findings {
		out.Findings = append(out.Findings, rt.appAddressResource(ctx, f))
	}
	out.NotChecked = append(out.NotChecked, world.notChecked...)
	writeJSON(w, http.StatusOK, out)
}

// handleListAppAddresses lists the private addresses apps use to reach each other.
func (rt *Router) handleListAppAddresses(w http.ResponseWriter, r *http.Request) {
	app := r.URL.Query().Get("app")
	if app != "" && !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "app not found"), appRef(app)) {
		return
	}
	if app != "" {
		if _, ok := rt.loadRevealApp(w, r, app); !ok {
			return
		}
	}
	world, findings, err := rt.appAddressFindings(r, app, r.URL.Query().Get("project"))
	if err != nil {
		rt.internalError(w, "api: app addresses failed", err)
		return
	}
	rt.writeAppAddresses(r.Context(), w, world, findings)
}

// handleCheckAppAddresses handles POST /api/v1/private-networks/addresses/check: it connects
// from each calling container, which needs exec allowed on that app.
func (rt *Router) handleCheckAppAddresses(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[apiclient.AppAddressCheckRequest](w, r, maxDecodeBodyBytes, decodeAllowEmpty())
	if !ok {
		return
	}
	if req.App != "" && (!rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusNotFound, "app not found"), appRef(req.App)) || !rt.authorizeAgentRefs(w, r, appRef(req.App))) {
		return
	}
	if req.App != "" {
		if _, ok := rt.loadRevealApp(w, r, req.App); !ok {
			return
		}
	}
	world, findings, err := rt.appAddressFindings(r, req.App, req.Project)
	if err != nil {
		rt.internalError(w, "api: app addresses check failed", err)
		return
	}
	caller, err := rt.newRefCaller(r)
	if err != nil {
		rt.internalError(w, "api: app addresses check: resolve caller", err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), rt.tunableDuration(r.Context(), runtimesettings.KeyNetworkAddressCheckBudget, envAddressCheckBudget, defaultAddressCheckBudget))
	defer cancel()
	for _, f := range findings {
		switch f.Kind {
		case appaddr.ProblemBrowser, appaddr.ProblemPublicDomain, appaddr.ProblemTargetStopped:
			continue
		}
		svc := world.services[f.App]
		allowed, err := rt.refAllowed(r.Context(), caller, AbilityRoot, appRef(svc.Name))
		if err != nil {
			rt.internalError(w, "api: app addresses check: authorize", err, slog.String("name", svc.Name))
			return
		}
		if allowed {
			if allowed, err = rt.agentMayActOnApps(r, AbilityRoot, r.Pattern, svc.Name); err != nil {
				rt.internalError(w, "api: app addresses check: agent access", err, slog.String("name", svc.Name))
				return
			}
		}
		result := addressCheckNotChecked
		if allowed && svc.ExecEnabled && !svc.Suspended && ctx.Err() == nil {
			result = rt.probeAddress(ctx, svc, f.Host, f.Port)
		}
		rt.addressChecks.set(f.ID, result)
	}
	rt.writeAppAddresses(r.Context(), w, world, findings)
}

// probeAddress resolves and connects from the app's own container. It reports
// not_checked when the image has no tool for it.
func (rt *Router) probeAddress(ctx context.Context, svc *store.DesiredService, host string, port int) string {
	if rt.execRuntime == nil {
		return addressCheckNotChecked
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		rt.logger.Warn("api: app addresses: resolve node runtime failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return addressCheckNotChecked
	}
	budget := envDurationOr(envDiagnoseProbeBudget, defaultProbeBudget)
	pctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	state, err := runtime.InspectByName(pctx, application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce))
	if err != nil || state == nil || !state.Running {
		return addressCheckNotChecked
	}
	// Shorter than the whole budget, so a silent peer still ends in an answer.
	wait := strconv.Itoa(max(int(budget/time.Second)-1, 1))
	if code, _, ran := probeExec(pctx, runtime, state.ID, []string{"getent", "hosts", host}); ran && code == 2 {
		return addressCheckFailed
	}
	for _, cmd := range [][]string{
		{"nc", "-z", "-w", wait, host, strconv.Itoa(port)},
		{"timeout", wait, "bash", "-c", addressBashProbe, "probe", host, strconv.Itoa(port)},
	} {
		code, stderr, ran := probeExec(pctx, runtime, state.ID, cmd)
		if !ran || probeToolMissing(code, stderr) {
			continue
		}
		if code == 0 {
			return addressCheckOK
		}
		return addressCheckFailed
	}
	return addressCheckNotChecked
}

// probeToolMissing reports an exit that says nothing about the connection.
func probeToolMissing(code int, stderr string) bool {
	low := strings.ToLower(stderr)
	return code == 126 || code == 127 || slices.ContainsFunc([]string{"usage:", "invalid option", "unrecognized option"}, func(s string) bool { return strings.Contains(low, s) })
}

func probeExec(ctx context.Context, runtime docker.Runtime, id string, cmd []string) (int, string, bool) {
	rc, err := runtime.Exec(ctx, id, cmd)
	if err != nil {
		return 0, "", false
	}
	done := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, io.LimitReader(rc, addressProbeOutputCap))
		done <- err
	}()
	select {
	case err = <-done:
		_ = rc.Close()
	case <-ctx.Done():
		_ = rc.Close()
		return 0, "", false
	}
	var exit *docker.ExecExitError
	switch {
	case err == nil:
		return 0, "", true
	case errors.As(err, &exit):
		return exit.ExitCode, exit.Stderr, true
	}
	return 0, "", false
}

// appAddressAttention lists only the findings a connection check has confirmed.
func (rt *Router) appAddressAttention(r *http.Request, abilities []string) []attention.Item {
	if !hasAbility(abilities, AbilityRead) || !rt.addressChecks.anyFailed() {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	w, err := rt.loadAddressWorld(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: app addresses failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, f := range appaddr.Analyze(w.world) {
		if rt.addressChecks.get(f.ID).outcome != addressCheckFailed || !canSee(f.App) || (f.Target != "" && !canSee(f.Target)) {
			continue
		}
		it := feedItem(attention.Warning, attention.KindAppAddressBroken, f.App, f.Explain(), map[string]string{
			"app": f.App, "key": f.Key, "address": f.Host + ":" + strconv.Itoa(f.Port),
		})
		it.ID = attention.KindAppAddressBroken + ":" + f.ID
		it.Link = "/apps/" + f.App + "/environment"
		items = append(items, it)
	}
	return items
}
