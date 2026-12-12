package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"

	"github.com/glincker/levelrail/internal/modedetect"
	"github.com/glincker/levelrail/internal/privateaccess"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// privateAccessInterfaces reads the host interface table; replaced in tests.
var privateAccessInterfaces = modedetect.HostInterfaces

type privateAccessApp struct {
	App      string `json:"app"`
	URL      string `json:"url,omitempty"`
	Eligible bool   `json:"eligible"`
	Reason   string `json:"reason,omitempty"`
}

// privateAccessResource is the page's whole state. Without a private link it
// carries the public list only and every change is refused.
type privateAccessResource struct {
	Detected          bool                     `json:"detected"`
	Links             []privateaccess.Link     `json:"links"`
	Selected          string                   `json:"selected,omitempty"`
	Address           string                   `json:"address,omitempty"`
	Enabled           bool                     `json:"enabled"`
	DashboardURL      string                   `json:"dashboard_url,omitempty"`
	URLs              []privateaccess.AppURL   `json:"urls"`
	Apps              []privateAccessApp       `json:"apps"`
	Rebound           []privateAccessRebound   `json:"rebound"`
	Exposures         []privateaccess.Exposure `json:"exposures"`
	Public            []privateaccess.Exposure `json:"public"`
	PublicFingerprint string                   `json:"public_fingerprint"`
	// Unchanged is set when the caller passed a baseline fingerprint.
	Baseline  string `json:"baseline,omitempty"`
	Unchanged *bool  `json:"unchanged,omitempty"`
}

type privateAccessApplyRequest struct {
	Apps []string `json:"apps"`
}

type privateAccessApplyResult struct {
	Applied []string                 `json:"applied"`
	Skipped []privateAccessApp       `json:"skipped"`
	Before  []privateaccess.Exposure `json:"before"`
	After   []privateaccess.Exposure `json:"after"`
	Diff    privateaccess.Diff       `json:"diff"`
}

func toPrivateApp(s store.DesiredService) privateaccess.App {
	// ref: 6b7c2e2da634
	a := privateaccess.App{Name: s.Name, BindAddress: s.BindAddress, Ports: s.PublishedPorts, Domains: s.Domains, Remote: s.NodeID != ""}
	if s.HostPort != nil {
		a.HostPort = *s.HostPort
	}
	return a
}

// privateAccessApps lists only apps the caller may read, so an org member never
// sees or rebinds another org's apps.
func (rt *Router) privateAccessApps(r *http.Request) ([]privateaccess.App, error) {
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		return nil, err
	}
	canRead, _, err := rt.callerAppAccess(r, AbilityRead)
	if err != nil {
		return nil, err
	}
	out := make([]privateaccess.App, 0, len(svcs))
	for _, s := range svcs {
		if canRead(s.Name) {
			out = append(out, toPrivateApp(s))
		}
	}
	return out, nil
}

// privateAccessLink resolves the link to use, honoring the pinned interface setting.
func (rt *Router) privateAccessLink(ctx context.Context) ([]privateaccess.Link, privateaccess.Link, bool) {
	links := privateaccess.Detect(privateAccessInterfaces())
	pin := ""
	if rt.runtimeSettings != nil {
		pin = rt.runtimeSettings.String(ctx, runtimesettings.KeyPrivateAccessInterface)
	}
	link, ok := privateaccess.Pick(links, pin)
	return links, link, ok
}

func (rt *Router) privateAccessEnabled(ctx context.Context) bool {
	return rt.runtimeSettings != nil && rt.runtimeSettings.Bool(ctx, runtimesettings.KeyPrivateAccessEnabled)
}

// handleGetPrivateAccess handles GET /api/v1/system/private-access. The optional
// baseline query is a fingerprint from an earlier read, to prove nothing new went public.
func (rt *Router) handleGetPrivateAccess(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	apps, err := rt.privateAccessApps(r)
	if err != nil {
		rt.internalError(w, "api: private access: list apps failed", err)
		return
	}
	links, link, ok := rt.privateAccessLink(ctx)
	res := privateAccessResource{Links: links, Enabled: rt.privateAccessEnabled(ctx), URLs: []privateaccess.AppURL{}, Apps: []privateAccessApp{}}
	res.Rebound = rt.privateAccessRebounds(ctx, apps, links)
	res.Exposures = privateaccess.Exposures(apps)
	res.Public = privateaccess.Public(res.Exposures)
	res.PublicFingerprint = privateaccess.Fingerprint(res.Exposures)
	if base := r.URL.Query().Get("baseline"); base != "" {
		same := base == res.PublicFingerprint
		res.Baseline, res.Unchanged = base, &same
	}
	if ok {
		res.Detected, res.Selected, res.Address = true, link.Name, link.Address()
		res.URLs = privateaccess.AppURLs(apps, res.Address)
		res.DashboardURL, _ = privateaccess.DashboardURL(rt.dashboardListenAddr, res.Address)
	}
	for _, a := range apps {
		good, why := privateaccess.Eligible(a, res.Address)
		if privateaccess.Classify(a.BindAddress) == privateaccess.ScopePublic && a.HostPort > 0 || good {
			res.Apps = append(res.Apps, privateAccessApp{App: a.Name, Eligible: good, Reason: why})
		}
	}
	sort.Slice(res.Apps, func(i, j int) bool { return res.Apps[i].App < res.Apps[j].App })
	writeJSON(w, http.StatusOK, res)
}

// handleApplyPrivateAccess handles POST /api/v1/system/private-access/apply:
// binds the named apps' direct ports to the private address through the same
// bind field the exposure route writes, so the docker guard sees nothing new.
func (rt *Router) handleApplyPrivateAccess(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req privateAccessApplyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Apps) == 0 {
		writeError(w, http.StatusBadRequest, "apps must list at least one app name")
		return
	}
	if !rt.privateAccessEnabled(ctx) {
		writeError(w, http.StatusConflict, "turn on "+runtimesettings.KeyPrivateAccessEnabled+" first")
		return
	}
	_, link, ok := rt.privateAccessLink(ctx)
	if !ok {
		writeError(w, http.StatusConflict, "no single Tailscale or WireGuard interface was found; nothing was changed")
		return
	}
	addr := link.Address()
	lanOpenMu.Lock()
	defer lanOpenMu.Unlock()
	before, err := rt.privateAccessApps(r)
	if err != nil {
		rt.internalError(w, "api: private access: list apps failed", err)
		return
	}
	res := privateAccessApplyResult{Applied: []string{}, Skipped: []privateAccessApp{}, Before: privateaccess.Exposures(before)}
	byName := map[string]privateaccess.App{}
	for _, a := range before {
		byName[a.Name] = a
	}
	for _, name := range req.Apps {
		a, found := byName[name]
		good, why := privateaccess.Eligible(a, addr)
		if !found {
			good, why = false, "not_found"
		}
		if !good {
			res.Skipped = append(res.Skipped, privateAccessApp{App: name, Reason: why})
			continue
		}
		if !rt.rebindApp(w, r, name, addr) {
			return
		}
		res.Applied = append(res.Applied, name)
	}
	after, err := rt.privateAccessApps(r)
	if err != nil {
		rt.internalError(w, "api: private access: list apps failed", err)
		return
	}
	res.After = privateaccess.Exposures(after)
	res.Diff = privateaccess.Compare(res.Before, res.After)
	if len(res.Applied) > 0 {
		rt.nudgeReconciler()
	}
	writeJSON(w, http.StatusOK, res)
}

// rebindApp writes the private address into one app, rebasing on the freshest row.
func (rt *Router) rebindApp(w http.ResponseWriter, r *http.Request, name, addr string) bool {
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: private access: load app failed", err, slog.String("name", name))
		return false
	}
	rec, _ := json.Marshal(newPrivateAccessRecord(*svc, addr))
	apply := func(s store.DesiredService) store.DesiredService {
		moved := privateaccess.Rebind(toPrivateApp(s), addr)
		s.BindAddress, s.PublishedPorts = moved.BindAddress, moved.Ports
		return s
	}
	if _, err := rt.saveOwned(r.Context(), apply(*svc), apply); err != nil {
		rt.internalError(w, "api: private access: save app failed", err, slog.String("name", name))
		return false
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventConfigChange, Title: privateAccessBoundTitle, Detail: string(rec)})
	return true
}
