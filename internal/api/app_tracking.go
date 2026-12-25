package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/integrations"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tracking"
)

// trackingReleasesShown is how many reported deploys an app page lists.
const trackingReleasesShown = 10

type trackingReleaseResource struct {
	DeployID string `json:"deploy_id"`
	Version  string `json:"version"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
	// NewErrors is absent until the provider answered, which is not the same as zero.
	NewErrors  *int       `json:"new_errors,omitempty"`
	FinishedAt time.Time  `json:"finished_at"`
	CheckedAt  *time.Time `json:"checked_at,omitempty"`
}

type appTrackingLinkResource struct {
	ID             string                    `json:"id"`
	Provider       string                    `json:"provider"`
	ProviderName   string                    `json:"provider_name"`
	Connection     string                    `json:"connection"`
	ProjectName    string                    `json:"project_name,omitempty"`
	ProjectURL     string                    `json:"project_url,omitempty"`
	SendsEvents    bool                      `json:"sends_events"`
	EventCheckedAt *time.Time                `json:"event_checked_at,omitempty"`
	EventError     string                    `json:"event_error,omitempty"`
	Releases       []trackingReleaseResource `json:"releases"`
}

// appTrackingChoiceResource is a connection the caller may attach with. It leaves out the address and organization.
type appTrackingChoiceResource struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Provider     string `json:"provider"`
	ProviderName string `json:"provider_name"`
	Projects     bool   `json:"projects"`
}

type appTrackingResponse struct {
	Links       []appTrackingLinkResource   `json:"links"`
	Connections []appTrackingChoiceResource `json:"connections"`
	// CanManage is true for an instance admin, who may also pick an existing project.
	CanManage bool `json:"can_manage"`
}

type attachAppTrackingRequest struct {
	ConnectionID string `json:"connection_id"`
	// Project picks an existing project; empty creates one named after the app.
	Project string `json:"project"`
}

// callerManagesTracking is true for an instance admin. A root token narrowed to a team is not one.
func (rt *Router) callerManagesTracking(r *http.Request) bool {
	// ref: b4d1e7c3ae2c
	ptype, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil || !hasAbility(abilities, AbilityRoot) {
		return false
	}
	scope, err := rt.principalTeamScope(r.Context(), ptype, pid)
	return err == nil && (scope == nil || scope.instance)
}

func (rt *Router) appTrackingLink(ctx context.Context, rows TrackingStore, l store.TrackingLink, deployID string) (appTrackingLinkResource, error) {
	c, err := rows.GetTrackingConnection(ctx, l.ConnectionID)
	if err != nil {
		return appTrackingLinkResource{}, err
	}
	releases, err := rows.ListTrackingReleases(ctx, l.ID, deployID, trackingReleasesShown)
	if err != nil {
		return appTrackingLinkResource{}, err
	}
	info, _ := tracking.Lookup(c.Provider)
	out := appTrackingLinkResource{
		ID: l.ID, Provider: c.Provider, ProviderName: info.Name, Connection: c.Name, ProjectName: l.ProjectName, ProjectURL: l.ProjectURL,
		SendsEvents: info.Projects, EventCheckedAt: optionalTime(l.EventCheckedAt), EventError: l.EventError, Releases: []trackingReleaseResource{},
	}
	for _, rel := range releases {
		if rel.Status == store.TrackingReleaseClaimed {
			continue // being sent right now, so neither recorded nor failed
		}
		item := trackingReleaseResource{
			DeployID: rel.DeployID, Version: rel.Version, Status: rel.Status, Error: rel.Error,
			FinishedAt: rel.FinishedAt, CheckedAt: optionalTime(rel.CheckedAt),
		}
		if rel.NewErrors >= 0 {
			item.NewErrors = &rel.NewErrors
		}
		out.Releases = append(out.Releases, item)
	}
	return out, nil
}

// handleGetAppTracking lists the app's links with their latest reported deploys; ?deploy= narrows to one deploy.
func (rt *Router) handleGetAppTracking(w http.ResponseWriter, r *http.Request) {
	rows, ok := rt.trackingOrNotImplemented(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !rt.trackingAppExists(w, r, name) {
		return
	}
	links, err := rows.ListTrackingLinksForApp(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list app tracking failed", err)
		return
	}
	out := appTrackingResponse{Links: []appTrackingLinkResource{}, Connections: []appTrackingChoiceResource{}, CanManage: rt.callerManagesTracking(r)}
	used := map[string]bool{}
	for _, l := range links {
		used[l.ConnectionID] = true
		res, err := rt.appTrackingLink(r.Context(), rows, l, r.URL.Query().Get("deploy"))
		if err != nil {
			rt.internalError(w, "api: load app tracking failed", err)
			return
		}
		out.Links = append(out.Links, res)
	}
	connections, err := rows.ListTrackingConnections(r.Context())
	if err != nil {
		rt.internalError(w, "api: list tracking connections failed", err)
		return
	}
	for _, c := range connections {
		if used[c.ID] || (!c.Shared && !out.CanManage) {
			continue
		}
		info, _ := tracking.Lookup(c.Provider)
		out.Connections = append(out.Connections, appTrackingChoiceResource{ID: c.ID, Name: c.Name, Provider: c.Provider, ProviderName: info.Name, Projects: info.Projects})
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) trackingAppExists(w http.ResponseWriter, r *http.Request, name string) bool {
	_, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return false
	}
	if err != nil {
		rt.internalError(w, "api: app tracking: load app failed", err, slog.String("name", name))
		return false
	}
	return true
}

// trackingConflict names an attached tool that already sets a variable this provider needs, such as SENTRY_DSN.
func (rt *Router) trackingConflict(ctx context.Context, app string, def integrations.Integration) (string, error) {
	attached, err := rt.appIntegrations.ListAppIntegrationsForService(ctx, app)
	if err != nil {
		return "", err
	}
	names := map[string]bool{}
	for _, v := range def.EnvVars {
		names[v.Name] = true
	}
	for _, a := range attached {
		other, _ := integrations.Get(a.IntegrationKey)
		for _, v := range other.EnvVars {
			if names[v.Name] {
				return other.Name, nil
			}
		}
	}
	return "", nil
}

// handleAttachAppTracking finds or creates the project, stores its variables on the app and links the two.
func (rt *Router) handleAttachAppTracking(w http.ResponseWriter, r *http.Request) {
	rows, ok := rt.trackingOrNotImplemented(w)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if !rt.trackingAppExists(w, r, name) {
		return
	}
	var req attachAppTrackingRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, trackingMaxBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	c, ok := rt.loadTrackingConnection(w, r, rows, req.ConnectionID)
	if !ok {
		return
	}
	manages := rt.callerManagesTracking(r)
	if !c.Shared && !manages {
		// The same answer as an unknown id, so its existence is not disclosed.
		writeError(w, http.StatusNotFound, "connection not found")
		return
	}
	// An existing project may belong to another team's app, so only an instance admin may point at one.
	if req.Project != "" && !manages {
		writeError(w, http.StatusForbidden, "only an instance admin can pick an existing project; leave project empty to create one for this app")
		return
	}
	ctx := r.Context()
	links, err := rows.ListTrackingLinksForApp(ctx, name)
	if err != nil {
		rt.internalError(w, "api: list app tracking failed", err)
		return
	}
	for _, l := range links {
		if l.ConnectionID == c.ID {
			writeError(w, http.StatusConflict, "this app is already attached to this connection")
			return
		}
	}
	id, err := newTrackingID("trl_")
	if err != nil {
		rt.internalError(w, "api: attach app tracking failed", err)
		return
	}
	link := store.TrackingLink{ID: id, ServiceName: name, ConnectionID: c.ID, CreatedAt: time.Now().UTC()}
	info, _ := tracking.Lookup(c.Provider)
	var attachment store.AppIntegration
	if info.Projects {
		if attachment, ok = rt.attachTrackingProject(w, r, rows, c, req.Project, &link); !ok {
			return
		}
	}
	if err := rows.CreateTrackingLink(ctx, link); err != nil {
		if attachment.ID != "" {
			if rerr := rt.removeAppIntegration(context.WithoutCancel(ctx), attachment); rerr != nil {
				rt.logger.Error("api: roll back tracking attachment failed", slog.String("app", name), slog.String("error", rerr.Error()))
			}
		}
		if errors.Is(err, store.ErrTrackingLinkExists) {
			writeError(w, http.StatusConflict, "this app is already attached to this connection")
			return
		}
		rt.internalError(w, "api: save app tracking failed", err)
		return
	}
	res, err := rt.appTrackingLink(ctx, rows, link, "")
	if err != nil {
		rt.internalError(w, "api: load app tracking failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// attachTrackingProject resolves or creates the project and stores its variables, filling the project fields of link.
func (rt *Router) attachTrackingProject(w http.ResponseWriter, r *http.Request, rows TrackingStore, c store.TrackingConnection, ref string, link *store.TrackingLink) (store.AppIntegration, bool) {
	none := store.AppIntegration{}
	ctx := r.Context()
	def, ok := integrations.Get(c.Provider)
	if !ok {
		rt.internalError(w, "api: attach app tracking failed", errors.New("provider has no integration entry"), slog.String("provider", c.Provider))
		return none, false
	}
	// Checked before the outside call, so a refused attach leaves no empty project behind.
	other, err := rt.trackingConflict(ctx, link.ServiceName, def)
	if err != nil {
		rt.internalError(w, "api: attach app tracking failed", err)
		return none, false
	}
	if other != "" {
		writeError(w, http.StatusConflict, other+" is already attached to this app and sets the same variables: detach it first")
		return none, false
	}
	provider, err := rt.trackingProvider(ctx, c)
	if err != nil {
		writeTrackingProviderError(w, err)
		return none, false
	}
	var project tracking.Project
	if ref == "" {
		if project, ok = rt.ownTrackingProject(w, r, rows, provider, link); !ok {
			return none, false
		}
	} else if project, err = provider.Project(ctx, ref); err != nil {
		writeTrackingProviderError(w, err)
		return none, false
	}
	env, err := provider.Env(ctx, project)
	if err != nil {
		writeTrackingProviderError(w, err)
		return none, false
	}
	if name := rt.badTrackingEnv(ctx, def, env); name != "" {
		writeError(w, http.StatusBadGateway, "the server answered with a value for "+name+" that is not a plain address or key, so nothing was attached")
		return none, false
	}
	attachment, err := rt.saveAppIntegration(ctx, link.ServiceName, def, env)
	if errors.Is(err, store.ErrAppIntegrationAlreadyAttached) {
		writeError(w, http.StatusConflict, "this integration is already attached to this app")
		return none, false
	}
	if err != nil {
		rt.internalError(w, "api: store tracking variables failed", err, slog.String("app", link.ServiceName))
		return none, false
	}
	link.AttachmentID = attachment.ID
	link.ProjectID, link.ProjectSlug, link.ProjectName, link.ProjectURL = project.ID, project.Slug, project.Name, project.URL
	return attachment, true
}

// ownTrackingProject returns the project made for this app earlier, or creates one. Another app's project never matches.
func (rt *Router) ownTrackingProject(w http.ResponseWriter, r *http.Request, rows TrackingStore, provider tracking.Provider, link *store.TrackingLink) (tracking.Project, bool) {
	none := tracking.Project{}
	ctx := r.Context()
	made, err := rows.GetTrackingProject(ctx, link.ServiceName, link.ConnectionID)
	if err != nil {
		rt.internalError(w, "api: load tracking project failed", err)
		return none, false
	}
	if made.ID != "" {
		project, err := provider.Project(ctx, made.Slug)
		if err == nil && project.ID == made.ID {
			return project, true
		}
		if err != nil && !errors.Is(err, tracking.ErrNotFound) {
			writeTrackingProviderError(w, err)
			return none, false
		}
	}
	cooldown := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyTrackingCreateCooldown)
	claimed, err := rows.ClaimTrackingProject(ctx, link.ServiceName, link.ConnectionID, time.Now(), cooldown)
	if err != nil {
		rt.internalError(w, "api: claim tracking project failed", err)
		return none, false
	}
	if !claimed {
		w.Header().Set("Retry-After", strconv.Itoa(int(cooldown.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "a project for this app was requested less than "+cooldown.String()+" ago, try again shortly")
		return none, false
	}
	project, err := provider.CreateProject(ctx, link.ServiceName)
	if err != nil {
		writeTrackingProviderError(w, err)
		return none, false
	}
	// Saved even when the caller has gone, so the next try finds the project instead of making a second one.
	if err := rows.SaveTrackingProject(context.WithoutCancel(ctx), link.ServiceName, link.ConnectionID, store.TrackingProject{ID: project.ID, Slug: project.Slug}); err != nil {
		rt.internalError(w, "api: save tracking project failed", err)
		return none, false
	}
	return project, true
}

var trackingKeyRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,256}$`)

// badTrackingEnv names the first variable whose value is not a plain web address or key. The outside server picks
// these values, so a secret provider reference among them would read our secrets into the app.
func (rt *Router) badTrackingEnv(ctx context.Context, def integrations.Integration, env map[string]string) string {
	for _, field := range def.EnvVars {
		v := strings.TrimSpace(env[field.Name])
		if v == "" {
			continue
		}
		plain := trackingKeyRe.MatchString(v)
		if field.Type == integrations.FieldTypeDSN || field.Type == integrations.FieldTypeHost {
			u, err := url.Parse(v)
			plain = err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && !strings.ContainsAny(v, " ${}`\"'<>\\")
		}
		if !plain || rt.resolvesThroughProvider(ctx, v) {
			return field.Name
		}
	}
	return ""
}

func (rt *Router) loadAppTrackingLink(w http.ResponseWriter, r *http.Request, rows TrackingStore) (store.TrackingLink, bool) {
	links, err := rows.ListTrackingLinksForApp(r.Context(), r.PathValue("name"))
	if err != nil {
		rt.internalError(w, "api: list app tracking failed", err)
		return store.TrackingLink{}, false
	}
	for _, l := range links {
		if l.ID == r.PathValue("id") {
			return l, true
		}
	}
	writeError(w, http.StatusNotFound, "this app has no such error tracking link")
	return store.TrackingLink{}, false
}

// handleDetachAppTracking removes the link and its variables. The project and its data stay on the server.
func (rt *Router) handleDetachAppTracking(w http.ResponseWriter, r *http.Request) {
	rows, ok := rt.trackingOrNotImplemented(w)
	if !ok {
		return
	}
	l, ok := rt.loadAppTrackingLink(w, r, rows)
	if !ok {
		return
	}
	if l.AttachmentID != "" {
		ai, err := rt.appIntegrations.GetAppIntegration(r.Context(), l.AttachmentID)
		if err == nil {
			// Deleting the attachment cascades to the link.
			err = rt.removeAppIntegration(r.Context(), ai)
		}
		if err != nil && !errors.Is(err, store.ErrAppIntegrationNotFound) {
			rt.internalError(w, "api: detach app tracking failed", err, slog.String("id", l.ID))
			return
		}
	} else if err := rows.DeleteTrackingLink(r.Context(), l.ID); err != nil && !errors.Is(err, store.ErrTrackingLinkNotFound) {
		rt.internalError(w, "api: detach app tracking failed", err, slog.String("id", l.ID))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTestAppTracking sends one test event into the app's project.
func (rt *Router) handleTestAppTracking(w http.ResponseWriter, r *http.Request) {
	rows, ok := rt.trackingOrNotImplemented(w)
	if !ok {
		return
	}
	l, ok := rt.loadAppTrackingLink(w, r, rows)
	if !ok {
		return
	}
	if l.AttachmentID == "" {
		writeError(w, http.StatusBadRequest, "this provider only records deploys, so there is no event to send")
		return
	}
	c, ok := rt.loadTrackingConnection(w, r, rows, l.ConnectionID)
	if !ok {
		return
	}
	provider, err := rt.trackingProvider(r.Context(), c)
	if err == nil {
		err = provider.SendTest(r.Context(), trackingProjectOf(l))
	}
	l.EventCheckedAt, l.EventError = time.Now().UTC(), ""
	if err != nil {
		l.EventError = tracking.Message(err)
	}
	if err := rows.SetTrackingLinkEvent(r.Context(), l.ID, l.EventError, l.EventCheckedAt); err != nil {
		rt.internalError(w, "api: save tracking event check failed", err)
		return
	}
	res, err := rt.appTrackingLink(r.Context(), rows, l, "")
	if err != nil {
		rt.internalError(w, "api: load app tracking failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func trackingProjectOf(l store.TrackingLink) tracking.Project {
	return tracking.Project{ID: l.ProjectID, Slug: l.ProjectSlug, Name: l.ProjectName, URL: l.ProjectURL}
}
