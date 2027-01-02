package api

import (
	"context"
	"errors"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/statuswebhook"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

const (
	maxStatusComponents = 100
	maxStatusBody       = 4000
	maxStatusTitle      = 140
	maxDisplayName      = 80
)

var statusDomainRe = lazyre.New(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)+$`)

// StatusPageStore is the persistence surface of the status page handlers. *store.DB satisfies it.
type StatusPageStore interface {
	GetStatusPageSettings(ctx context.Context) (store.StatusPageSettings, error)
	SaveStatusPageSettings(ctx context.Context, s store.StatusPageSettings) error
	ListStatusComponents(ctx context.Context) ([]store.StatusComponent, error)
	GetStatusComponent(ctx context.Context, id string) (store.StatusComponent, error)
	SaveStatusComponent(ctx context.Context, c store.StatusComponent) error
	DeleteStatusComponent(ctx context.Context, id string) error
	ListStatusGroups(ctx context.Context) ([]store.StatusGroup, error)
	GetStatusGroup(ctx context.Context, id string) (store.StatusGroup, error)
	SaveStatusGroup(ctx context.Context, g store.StatusGroup) error
	DeleteStatusGroup(ctx context.Context, id string) error
	SaveStatusIncident(ctx context.Context, i store.StatusIncident) error
	GetStatusIncident(ctx context.Context, id string) (store.StatusIncident, error)
	ListStatusIncidents(ctx context.Context, limit int) ([]store.StatusIncident, error)
	ListPublicStatusIncidents(ctx context.Context, limit int) ([]store.StatusIncident, error)
	DeleteStatusIncident(ctx context.Context, id string) error
	AddStatusIncidentUpdate(ctx context.Context, u store.StatusIncidentUpdate) error
	ListStatusIncidentUpdates(ctx context.Context) ([]store.StatusIncidentUpdate, error)
	ListPublicStatusIncidentUpdates(ctx context.Context) ([]store.StatusIncidentUpdate, error)
	GetPublicStatusIncident(ctx context.Context, id string) (store.StatusIncident, error)
	ListStatusPages(ctx context.Context) ([]store.StatusSubPage, error)
	GetStatusPage(ctx context.Context, id string) (store.StatusSubPage, error)
	GetStatusPageBySlug(ctx context.Context, slug string) (store.StatusSubPage, error)
	SaveStatusPage(ctx context.Context, p store.StatusSubPage) error
	DeleteStatusPage(ctx context.Context, id string) error
	StatusComponentPages(ctx context.Context) (map[string]string, error)
	SetStatusPageComponents(ctx context.Context, pageID string, componentIDs []string) error
}

// StatusPageViewer builds the public view. *statuspage.Service satisfies it.
type StatusPageViewer interface {
	View(ctx context.Context) (statuspage.View, error)
	PreviewView(ctx context.Context) (statuspage.View, error)
	History(ctx context.Context) (statuspage.View, error)
	PageView(ctx context.Context, p store.StatusSubPage, history bool) (statuspage.View, error)
	Enabled(ctx context.Context) (bool, error)
	Invalidate()
}

// StatusPageDB is everything the status page needs from the database.
type StatusPageDB interface {
	StatusPageStore
	statuspage.Store
}

// WithStatusPage enables the status page management routes, the public
// page and the health sampler (see RunStatusPageSampler). perMinute is
// the per-client-IP budget on public reads.
func WithStatusPage(db StatusPageDB, cfg statuspage.Config, perMinute int) Option {
	return func(rt *Router) {
		svc := statuspage.New(db, statusAppSource{rt}, rt, cfg, rt.logger)
		if ws, ok := any(db).(statuspage.WindowSource); ok {
			svc.SetWindows(ws)
		}
		svc.SetMonitors(statusMonitorSource{rt})
		svc.SetSleep(statusAppSource{rt})
		svc.SetHistoryDays(func(ctx context.Context) int {
			if rt.runtimeSettings == nil {
				return runtimesettings.StatusHistoryDaysDefault
			}
			return rt.runtimeSettings.Int(ctx, runtimesettings.KeyStatusHistoryDays)
		})
		rt.statusPage, rt.statusView, rt.statusSampler = db, svc, svc
		rt.statusLimiter = newAPIRateLimiter(perMinute)
		if ts, ok := any(db).(statusTemplateStore); ok {
			rt.statusTemplates = ts
		}
		if ws, ok := any(db).(statuswebhook.Store); ok {
			rt.statusHooksStore = ws
			rt.statusHooks = statuswebhook.New(ws, rt.statusWebhookSealer, statuswebhook.ConfigFromEnv(), rt.logger)
		}
	}
}

// WithStatusPageViewer wires a custom view builder, for tests.
func WithStatusPageViewer(st StatusPageStore, v StatusPageViewer, perMinute int) Option {
	return func(rt *Router) {
		rt.statusPage, rt.statusView = st, v
		rt.statusLimiter = newAPIRateLimiter(perMinute)
	}
}

// RunStatusPageSampler schedules the status page probes and webhook delivery until ctx ends and
// returns at once. It does nothing when the status page is not configured.
func (rt *Router) RunStatusPageSampler(ctx context.Context) error {
	if rt.statusSampler == nil {
		return nil
	}
	if rt.statusHooks != nil {
		_ = rt.statusHooks.Run(ctx)
	}
	return rt.statusSampler.Run(ctx)
}

// statusMonitorSource reads rt.monitors lazily because the engine is wired after the status page.
type statusMonitorSource struct{ rt *Router }

func (s statusMonitorSource) MonitorState(_ context.Context, id string) string {
	svc := s.rt.monitorSvc()
	if svc == nil {
		return ""
	}
	return svc.State(id)
}

type statusAppSource struct{ rt *Router }

func (s statusAppSource) AppStatus(ctx context.Context, name string) (string, error) {
	return s.rt.StatusPageAppStatus(ctx, name)
}

// SleepingHost reports whether host serves an app asleep by design, and
// whether its last wake failed, so a status check never wakes it.
func (s statusAppSource) SleepingHost(ctx context.Context, host string) (asleep, wakeFailed bool) {
	if s.rt.appSleep == nil || host == "" {
		return false, false
	}
	rows, err := s.rt.appSleep.ListAppSleep(ctx)
	if err != nil {
		return false, false
	}
	for _, a := range rows {
		if !a.Sleeping {
			continue
		}
		for _, name := range append([]string{a.ServiceName}, a.StackMembers...) {
			hosts := append(s.rt.appHosts(ctx, name), s.rt.DeployURLHost(ctx, name))
			if slices.ContainsFunc(hosts, func(h string) bool { return h != "" && strings.EqualFold(h, host) }) {
				return true, a.WakeError != ""
			}
		}
	}
	return false, false
}

func statusPageResource(*http.Request) string { return "status-page" }

func (rt *Router) statusPageReady(w http.ResponseWriter) bool {
	if rt.statusPage == nil || rt.statusView == nil {
		writeError(w, http.StatusNotImplemented, "the status page is not configured on this control plane")
		return false
	}
	return true
}

type statusSettingsResource struct {
	Enabled      bool   `json:"enabled"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	CustomDomain string `json:"custom_domain"`
	Accent       string `json:"accent"`
	LogoURL      string `json:"logo_url"`
	About        string `json:"about"`
	Website      string `json:"website"`
	NoIndex      bool   `json:"noindex"`
	PoweredBy    bool   `json:"powered_by"`
	PublicPath   string `json:"public_path"`
	// PasswordProtected reports that a password is set; the hash is never returned.
	PasswordProtected bool `json:"has_password"`
}

// statusSettingsRequest uses pointers for the branding fields so a client
// that predates them leaves the stored values alone.
type statusSettingsRequest struct {
	Enabled      bool    `json:"enabled"`
	Title        string  `json:"title"`
	Description  string  `json:"description"`
	CustomDomain string  `json:"custom_domain"`
	Accent       *string `json:"accent"`
	LogoURL      *string `json:"logo_url"`
	About        *string `json:"about"`
	Website      *string `json:"website"`
	NoIndex      *bool   `json:"noindex"`
	PoweredBy    *bool   `json:"powered_by"`
	// Password sets the public page password; empty removes it, omitted keeps it.
	Password *string `json:"password"`
	// ConfirmDashboardRisk accepts that the host may be an unseen tunnel or proxy name.
	ConfirmDashboardRisk bool `json:"confirm_dashboard_risk"`
}

var statusAccentRe = lazyre.New(`^#[0-9a-fA-F]{6}$`)

// validateStatusBranding trims and checks the branding fields in place and
// returns a message for the first problem.
func validateStatusBranding(ctx context.Context, s *store.StatusPageSettings, t statuspage.Tuning) string {
	s.Accent, s.LogoURL = strings.TrimSpace(s.Accent), strings.TrimSpace(s.LogoURL)
	s.About, s.Website = strings.TrimSpace(s.About), strings.TrimSpace(s.Website)
	switch {
	case s.Accent != "" && !statusAccentRe.MatchString(s.Accent):
		return "accent must be a hex colour such as #3b5bdb"
	case len(s.About) > t.AboutMax:
		return "about is too long"
	case len(s.LogoURL) > t.LogoURLMax || len(s.Website) > t.LogoURLMax:
		return "logo_url and website are too long"
	}
	if s.LogoURL != "" {
		u, err := url.Parse(s.LogoURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
			return "logo_url must be an https URL without credentials"
		}
		if err := netguard.ValidateURL(ctx, s.LogoURL); err != nil {
			return "logo_url must point to a public host"
		}
	}
	if s.Website != "" {
		u, err := url.Parse(s.Website)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return "website must be an http or https URL without credentials"
		}
	}
	return ""
}

// validateStatusBrandingPatch trims and checks only the branding fields a request sends. It may
// resolve DNS, so call it before taking saveMu.
func validateStatusBrandingPatch(ctx context.Context, accent, logoURL, about, website *string) string {
	var s store.StatusPageSettings
	fields := []struct{ req, dst *string }{{accent, &s.Accent}, {logoURL, &s.LogoURL}, {about, &s.About}, {website, &s.Website}}
	for _, f := range fields {
		setIf(f.dst, f.req)
	}
	msg := validateStatusBranding(ctx, &s, statuspage.TuningFromEnv())
	for _, f := range fields {
		if f.req != nil {
			*f.req = *f.dst
		}
	}
	return msg
}

func (rt *Router) handleGetStatusPage(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	s, err := rt.statusPage.GetStatusPageSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: get status page settings failed", err)
		return
	}
	writeJSON(w, http.StatusOK, statusSettingsResource{Enabled: s.Enabled, Title: s.Title, Description: s.Description,
		CustomDomain: s.CustomDomain, Accent: s.Accent, LogoURL: s.LogoURL, About: s.About, Website: s.Website,
		NoIndex: s.NoIndex, PoweredBy: s.PoweredBy, PublicPath: statuspage.PagePath,
		PasswordProtected: s.PasswordHash != ""})
}

func (rt *Router) handlePutStatusPage(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	req, ok := decodeJSON[statusSettingsRequest](w, r, 1<<16)
	if !ok {
		return
	}
	req.Title, req.Description = strings.TrimSpace(req.Title), strings.TrimSpace(req.Description)
	domain, domainErr := normalizeStatusDomain(req.CustomDomain)
	req.CustomDomain = domain
	switch {
	case len(req.Title) > maxStatusTitle:
		writeError(w, http.StatusBadRequest, "title is too long")
		return
	case len(req.Description) > 500:
		writeError(w, http.StatusBadRequest, "description is too long")
		return
	case domainErr != nil:
		writeError(w, http.StatusBadRequest, domainErr.Error())
		return
	}
	if msg := validateStatusBrandingPatch(r.Context(), req.Accent, req.LogoURL, req.About, req.Website); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	rt.statusHost.saveMu.Lock()
	defer rt.statusHost.saveMu.Unlock()
	next, err := rt.statusPage.GetStatusPageSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: save status page settings: load failed", err)
		return
	}
	// Checked on change or publish only, so an older row never blocks unrelated edits.
	changed := req.CustomDomain != comparableHost(next.CustomDomain)
	// The host decides what the control plane serves, so only root moves or clears it.
	if changed && !rt.callerIsRoot(r) {
		writeError(w, http.StatusForbidden, "changing the status page custom domain requires the root ability")
		return
	}
	claiming := req.CustomDomain != "" && (changed || (req.Enabled && !next.Enabled))
	if claiming && !rt.allowStatusDomain(w, r, req.CustomDomain) {
		return
	}
	if changed && req.CustomDomain != "" && !rt.confirmStatusDomainRisk(w, r, req.CustomDomain, req.ConfirmDashboardRisk) {
		return
	}
	next.Enabled, next.Title, next.Description, next.CustomDomain = req.Enabled, req.Title, req.Description, req.CustomDomain
	setIf(&next.Accent, req.Accent)
	setIf(&next.LogoURL, req.LogoURL)
	setIf(&next.About, req.About)
	setIf(&next.Website, req.Website)
	setIf(&next.NoIndex, req.NoIndex)
	setIf(&next.PoweredBy, req.PoweredBy)
	if !rt.applyStatusPassword(w, &next.PasswordHash, req.Password) {
		return
	}
	if err = rt.statusPage.SaveStatusPageSettings(r.Context(), next); err != nil {
		rt.internalError(w, "api: save status page settings failed", err)
		return
	}
	rt.statusView.Invalidate()
	rt.statusHost.invalidate()
	rt.handleGetStatusPage(w, r)
}

// applyStatusPassword changes *hash as the request asks: nil keeps it, empty
// removes it. It reports false after writing the error response.
func (rt *Router) applyStatusPassword(w http.ResponseWriter, hash, password *string) bool {
	switch {
	case password == nil:
	case *password == "":
		*hash = ""
	case len(*password) < statusPasswordMin || len(*password) > statusPasswordMax:
		writeError(w, http.StatusBadRequest, "password must be 8 to 72 characters")
		return false
	default:
		hashed, err := hashPassword(*password)
		if err != nil {
			rt.internalError(w, "api: save status page password: hash failed", err)
			return false
		}
		*hash = string(hashed)
	}
	return true
}

func (rt *Router) handleStatusPagePreview(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	v, err := rt.statusView.PreviewView(r.Context())
	if err != nil {
		rt.internalError(w, "api: status page preview failed", err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

type statusComponentResource struct {
	ID          string `json:"id,omitempty"`
	Kind        string `json:"kind"`
	Target      string `json:"target"`
	DisplayName string `json:"display_name"`
	Position    int    `json:"position"`
	GroupID     string `json:"group_id"`
	Description string `json:"description"`
}

func toStatusComponentResource(c store.StatusComponent) statusComponentResource {
	return statusComponentResource{ID: c.ID, Kind: c.Kind, Target: c.Target, DisplayName: c.DisplayName, Position: c.Position,
		GroupID: c.GroupID, Description: c.Description}
}

func (rt *Router) validateStatusComponent(ctx context.Context, req *statusComponentResource) string {
	req.DisplayName, req.Target = strings.TrimSpace(req.DisplayName), strings.TrimSpace(req.Target)
	if req.DisplayName == "" || len(req.DisplayName) > maxDisplayName {
		return "display_name is required (at most 80 characters): it is the only name shown publicly"
	}
	req.Description, req.GroupID = strings.TrimSpace(req.Description), strings.TrimSpace(req.GroupID)
	if len(req.Description) > statuspage.TuningFromEnv().DescriptionMax {
		return "description is too long"
	}
	if req.GroupID != "" {
		if _, err := rt.statusPage.GetStatusGroup(ctx, req.GroupID); errors.Is(err, store.ErrStatusGroupNotFound) {
			return "unknown group_id"
		} else if err != nil {
			return "could not verify the group"
		}
	}
	switch req.Kind {
	case statuspage.KindApp:
		if _, err := rt.apps.GetDesiredService(ctx, req.Target); errors.Is(err, store.ErrServiceNotFound) {
			return "unknown app"
		} else if err != nil {
			return "could not verify the app"
		}
	case statuspage.KindDomain:
		req.Target = strings.ToLower(req.Target)
		if !statusDomainRe.MatchString(req.Target) {
			return "target must be a hostname such as example.com"
		}
	case statuspage.KindCheck:
		u, err := url.Parse(req.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return "target must be an http or https URL without credentials"
		}
	case statuspage.KindMonitor:
		svc := rt.monitorSvc()
		if svc == nil {
			return "monitors are not enabled (turn them on in Settings, Runtime settings)"
		}
		if _, err := svc.Get(ctx, req.Target); err != nil {
			return "unknown monitor"
		}
	default:
		return "kind must be app, domain, check or monitor"
	}
	return ""
}

func (rt *Router) handleListStatusComponents(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	list, err := rt.statusPage.ListStatusComponents(r.Context())
	if err != nil {
		rt.internalError(w, "api: list status components failed", err)
		return
	}
	out := make([]statusComponentResource, 0, len(list))
	for _, c := range list {
		out = append(out, toStatusComponentResource(c))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) saveStatusComponent(w http.ResponseWriter, r *http.Request, id string, status int) {
	req, ok := decodeJSON[statusComponentResource](w, r, 1<<16)
	if !ok {
		return
	}
	if msg := rt.validateStatusComponent(r.Context(), &req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	c := store.StatusComponent{ID: id, Kind: req.Kind, Target: req.Target, DisplayName: req.DisplayName, Position: req.Position,
		GroupID: req.GroupID, Description: req.Description}
	if err := rt.statusPage.SaveStatusComponent(r.Context(), c); err != nil {
		rt.internalError(w, "api: save status component failed", err)
		return
	}
	rt.statusView.Invalidate()
	change := "updated"
	if status == http.StatusCreated {
		change = "created"
	}
	rt.emitStatusComponentEvent(r.Context(), c, change)
	writeJSON(w, status, toStatusComponentResource(c))
}

func (rt *Router) handleCreateStatusComponent(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	existing, err := rt.statusPage.ListStatusComponents(r.Context())
	if err != nil {
		rt.internalError(w, "api: create status component: list failed", err)
		return
	}
	if len(existing) >= maxStatusComponents {
		writeError(w, http.StatusBadRequest, "too many components")
		return
	}
	id, err := store.NewStatusID("sc_")
	if err != nil {
		rt.internalError(w, "api: create status component: mint id failed", err)
		return
	}
	rt.saveStatusComponent(w, r, id, http.StatusCreated)
}

func (rt *Router) handleUpdateStatusComponent(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	id := r.PathValue("id")
	if _, err := rt.statusPage.GetStatusComponent(r.Context(), id); errors.Is(err, store.ErrStatusComponentNotFound) {
		writeError(w, http.StatusNotFound, "component not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: update status component: load failed", err)
		return
	}
	rt.saveStatusComponent(w, r, id, http.StatusOK)
}

func (rt *Router) handleDeleteStatusComponent(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	gone, getErr := rt.statusPage.GetStatusComponent(r.Context(), r.PathValue("id"))
	if err := rt.statusPage.DeleteStatusComponent(r.Context(), r.PathValue("id")); err != nil {
		rt.internalError(w, "api: delete status component failed", err)
		return
	}
	rt.statusView.Invalidate()
	if getErr == nil {
		rt.emitStatusComponentEvent(r.Context(), gone, "deleted")
	}
	w.WriteHeader(http.StatusNoContent)
}

type statusIncidentResource struct {
	ID           string                 `json:"id,omitempty"`
	Kind         string                 `json:"kind"`
	Title        string                 `json:"title"`
	Status       string                 `json:"status"`
	Impact       string                 `json:"impact"`
	ComponentIDs []string               `json:"component_ids"`
	StartsAt     *time.Time             `json:"starts_at,omitempty"`
	EndsAt       *time.Time             `json:"ends_at,omitempty"`
	ResolvedAt   *time.Time             `json:"resolved_at,omitempty"`
	Body         string                 `json:"body,omitempty"`
	Updates      []statusUpdateResource `json:"updates,omitempty"`
}

type statusUpdateResource struct {
	Status    string    `json:"status"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

func validIncidentStatus(kind, status string) bool {
	switch kind {
	case statuspage.IncidentKind:
		return status == statuspage.StatusInvestigating || status == statuspage.StatusIdentified ||
			status == statuspage.StatusMonitoring || status == statuspage.StatusResolved
	case statuspage.MaintenanceKind:
		return status == statuspage.StatusScheduled || status == statuspage.StatusInProgress || status == statuspage.StatusCompleted
	default:
		return false
	}
}

func isClosedStatus(status string) bool {
	return status == statuspage.StatusResolved || status == statuspage.StatusCompleted
}

func (rt *Router) handleListStatusIncidents(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	// Internal incidents are served only by /api/v1/incidents behind read:sensitive, never here.
	list, err := rt.statusPage.ListPublicStatusIncidents(r.Context(), 100)
	if err != nil {
		rt.internalError(w, "api: list status incidents failed", err)
		return
	}
	updates, err := rt.statusPage.ListPublicStatusIncidentUpdates(r.Context())
	if err != nil {
		rt.internalError(w, "api: list status incident updates failed", err)
		return
	}
	byIncident := map[string][]statusUpdateResource{}
	for _, u := range updates {
		byIncident[u.IncidentID] = append(byIncident[u.IncidentID], statusUpdateResource{Status: u.Status, Body: u.Body, CreatedAt: u.CreatedAt.UTC()})
	}
	out := make([]statusIncidentResource, 0, len(list))
	for _, i := range list {
		res := toStatusIncidentResource(i)
		res.Updates = byIncident[i.ID]
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

func toStatusIncidentResource(i store.StatusIncident) statusIncidentResource {
	starts := i.StartsAt.UTC()
	return statusIncidentResource{ID: i.ID, Kind: i.Kind, Title: i.Title, Status: statuspage.EffectiveStatus(i, time.Now()), Impact: i.Impact,
		ComponentIDs: i.ComponentIDs, StartsAt: &starts, EndsAt: i.EndsAt, ResolvedAt: i.ResolvedAt}
}

func (rt *Router) validateIncidentFields(ctx context.Context, res *statusIncidentResource) string {
	res.Title, res.Body = strings.TrimSpace(res.Title), strings.TrimSpace(res.Body)
	if res.Title == "" || len(res.Title) > maxStatusTitle {
		return "title is required (at most 140 characters)"
	}
	if len(res.Body) > maxStatusBody {
		return "body is too long"
	}
	if res.Kind != statuspage.IncidentKind && res.Kind != statuspage.MaintenanceKind {
		return "kind must be incident or maintenance"
	}
	if res.Impact == "" {
		res.Impact = statuspage.ImpactNone
	}
	switch res.Impact {
	case statuspage.ImpactNone, statuspage.ImpactMinor, statuspage.ImpactMajor, statuspage.ImpactCritical:
	default:
		return "impact must be none, minor, major or critical"
	}
	if res.Status == "" {
		res.Status = statuspage.StatusInvestigating
		if res.Kind == statuspage.MaintenanceKind {
			res.Status = statuspage.StatusScheduled
		}
	}
	if !validIncidentStatus(res.Kind, res.Status) {
		return "status is not valid for this kind"
	}
	if res.Kind == statuspage.MaintenanceKind && (res.StartsAt == nil || res.EndsAt == nil || !res.EndsAt.After(*res.StartsAt)) {
		return "maintenance needs starts_at and a later ends_at"
	}
	for _, id := range res.ComponentIDs {
		if _, err := rt.statusPage.GetStatusComponent(ctx, id); err != nil {
			return "unknown component in component_ids"
		}
	}
	return ""
}

func (rt *Router) handleCreateStatusIncident(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	req, ok := decodeJSON[statusIncidentResource](w, r, 1<<16)
	if !ok {
		return
	}
	if msg := rt.validateIncidentFields(r.Context(), &req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	now := time.Now().UTC()
	starts := now
	if req.StartsAt != nil {
		starts = req.StartsAt.UTC()
	}
	id, err := store.NewStatusID("si_")
	if err != nil {
		rt.internalError(w, "api: create status incident: mint id failed", err)
		return
	}
	inc := store.StatusIncident{ID: id, Kind: req.Kind, Title: req.Title, Status: req.Status, Impact: req.Impact,
		ComponentIDs: req.ComponentIDs, StartsAt: starts, EndsAt: req.EndsAt}
	if isClosedStatus(inc.Status) {
		inc.ResolvedAt = &now
	}
	if err := rt.statusPage.SaveStatusIncident(r.Context(), inc); err != nil {
		rt.internalError(w, "api: create status incident failed", err)
		return
	}
	if req.Body != "" {
		if err := rt.addIncidentUpdate(r.Context(), id, req.Status, req.Body, now); err != nil {
			rt.internalError(w, "api: create status incident: add update failed", err)
			return
		}
	}
	rt.statusView.Invalidate()
	rt.emitStatusIncidentEvent(r.Context(), inc.ID, true)
	writeJSON(w, http.StatusCreated, toStatusIncidentResource(inc))
}

func (rt *Router) addIncidentUpdate(ctx context.Context, incidentID, status, body string, at time.Time) error {
	id, err := store.NewStatusID("su_")
	if err != nil {
		return err
	}
	return rt.statusPage.AddStatusIncidentUpdate(ctx, store.StatusIncidentUpdate{ID: id, IncidentID: incidentID, Status: status, Body: body, CreatedAt: at})
}

// handlePostStatusIncidentUpdate appends a timeline entry and moves the incident to its status.
func (rt *Router) handlePostStatusIncidentUpdate(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	// Unpublished incidents are not addressable here; publishing is a separate step.
	inc, err := rt.statusPage.GetPublicStatusIncident(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrStatusIncidentNotFound) {
		writeError(w, http.StatusNotFound, "incident not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: status incident update: load failed", err)
		return
	}
	req, ok := decodeJSON[statusUpdateResource](w, r, 1<<16)
	if !ok {
		return
	}
	req.Body = strings.TrimSpace(req.Body)
	if req.Body == "" || len(req.Body) > maxStatusBody {
		writeError(w, http.StatusBadRequest, "body is required (at most 4000 characters)")
		return
	}
	if !validIncidentStatus(inc.Kind, req.Status) {
		writeError(w, http.StatusBadRequest, "status is not valid for this kind")
		return
	}
	now := time.Now().UTC()
	wasResolved := isClosedStatus(inc.Status)
	inc.Status = req.Status
	// A later note on a closed incident keeps the original resolve time.
	switch {
	case !isClosedStatus(req.Status):
		inc.ResolvedAt = nil
	case !wasResolved || inc.ResolvedAt == nil:
		inc.ResolvedAt = &now
	}
	if err := rt.statusPage.SaveStatusIncident(r.Context(), inc); err != nil {
		rt.internalError(w, "api: status incident update: save failed", err)
		return
	}
	if err := rt.addIncidentUpdate(r.Context(), inc.ID, req.Status, req.Body, now); err != nil {
		rt.internalError(w, "api: status incident update: add failed", err)
		return
	}
	rt.statusView.Invalidate()
	rt.emitStatusIncidentTransition(r.Context(), inc.ID, false, wasResolved)
	writeJSON(w, http.StatusOK, toStatusIncidentResource(inc))
}

func (rt *Router) handleDeleteStatusIncident(w http.ResponseWriter, r *http.Request) {
	if !rt.statusPageReady(w) {
		return
	}
	// Unpublished internal incidents are not addressable here, whatever the caller's sight.
	if _, err := rt.statusPage.GetPublicStatusIncident(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrStatusIncidentNotFound) {
			writeError(w, http.StatusNotFound, "incident not found")
			return
		}
		rt.internalError(w, "api: delete status incident: load failed", err)
		return
	}
	if err := rt.statusPage.DeleteStatusIncident(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrIncidentPostmortemPublished) {
			writeError(w, http.StatusConflict, "this incident has a published postmortem and is kept")
			return
		}
		rt.internalError(w, "api: delete status incident failed", err)
		return
	}
	rt.statusView.Invalidate()
	w.WriteHeader(http.StatusNoContent)
}

// StatusPageAppStatus reports an app's status for the status page sampler.
func (rt *Router) StatusPageAppStatus(ctx context.Context, name string) (string, error) {
	conds, err := rt.deploys.GetConditionsForControllers(ctx, []string{applicationControllerName(name)})
	if err != nil {
		return "", err
	}
	sleeping, err := rt.sleepingApps(ctx)
	if err != nil {
		return "", err
	}
	summary := withSleepStatus(summarizeAppConditions(conds[applicationControllerName(name)]), sleeping[name])
	// Asleep by design wakes on request, and the public page never says it sleeps.
	if summary.Label == asleepStatusLabel {
		// A wake that failed means a visitor cannot reach it.
		if a, err := rt.appSleep.GetAppSleep(ctx, name); err == nil && a.WakeError != "" {
			return statuspage.Outage, nil
		}
		return statuspage.Operational, nil
	}
	switch summary.Variant {
	case "success":
		return statuspage.Operational, nil
	case "destructive":
		return statuspage.Outage, nil
	default:
		if summary.Label == "Reconciling" {
			return statuspage.Degraded, nil
		}
		if summary.Label == "Stopped" {
			// Stopped on purpose is not an outage; a retained copy that gave up still is.
			svc, err := rt.apps.GetDesiredService(ctx, name)
			if err == nil && svc.Suspended {
				return statuspage.Maintenance, nil
			}
			return statuspage.Outage, nil
		}
		return statuspage.Unknown, nil
	}
}
