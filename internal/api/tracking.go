package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tracking"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

const (
	trackingSecretAPIKey = "api_key" //nolint:gosec // a secret name, not a credential
	trackingMaxBody      = 16 << 10
)

var trackingNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// TrackingStore is the store surface of error tracking connections, app links and reported releases.
type TrackingStore interface {
	ListTrackingConnections(ctx context.Context) ([]store.TrackingConnection, error)
	GetTrackingConnection(ctx context.Context, id string) (store.TrackingConnection, error)
	CreateTrackingConnection(ctx context.Context, c store.TrackingConnection) error
	SetTrackingConnectionCheck(ctx context.Context, id, message string, at time.Time) error
	SetTrackingConnectionOutage(ctx context.Context, id string, outages int, retryAt time.Time) error
	OrphanTrackingKeys(ctx context.Context) ([]string, error)
	DeleteTrackingConnection(ctx context.Context, id string) error
	GetTrackingProject(ctx context.Context, app, connectionID string) (store.TrackingProject, error)
	ClaimTrackingProject(ctx context.Context, app, connectionID string, now time.Time, cooldown time.Duration) (bool, error)
	SaveTrackingProject(ctx context.Context, app, connectionID string, p store.TrackingProject) error
	CreateTrackingLink(ctx context.Context, l store.TrackingLink) error
	ListTrackingLinks(ctx context.Context) ([]store.TrackingLink, error)
	ListTrackingLinksForApp(ctx context.Context, app string) ([]store.TrackingLink, error)
	DeleteTrackingLink(ctx context.Context, id string) error
	SetTrackingLinkEvent(ctx context.Context, id, message string, at time.Time) error
	PendingTrackingReleases(ctx context.Context, now time.Time, maxAttempts, perConnection int) ([]store.PendingTrackingRelease, error)
	ClaimTrackingRelease(ctx context.Context, p store.PendingTrackingRelease, version string, until time.Time) (bool, error)
	ReleaseTrackingClaims(ctx context.Context, now time.Time) error
	FinishTrackingRelease(ctx context.Context, p store.PendingTrackingRelease, o store.TrackingOutcome) error
	ListTrackingReleases(ctx context.Context, linkID, deployID string, limit int) ([]store.TrackingRelease, error)
	SetTrackingReleaseErrors(ctx context.Context, linkID, deployID string, count int, at time.Time) error
	PruneTrackingReleases(ctx context.Context) error
}

func trackingStoreOf(s Store) TrackingStore {
	// ref: a646dff3fdb8
	t, _ := s.(TrackingStore)
	return t
}

type trackingProviderResource struct {
	Key            string `json:"key"`
	Name           string `json:"name"`
	DefaultBaseURL string `json:"default_base_url,omitempty"`
	KeyURL         string `json:"key_url"`
	Scopes         string `json:"scopes"`
	Projects       bool   `json:"projects"`
	Errors         bool   `json:"errors"`
	Beta           bool   `json:"beta"`
}

// trackingConnectionResource never carries the API key.
type trackingConnectionResource struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Provider      string     `json:"provider"`
	BaseURL       string     `json:"base_url"`
	Org           string     `json:"org,omitempty"`
	Team          string     `json:"team,omitempty"`
	Shared        bool       `json:"shared"`
	Apps          []string   `json:"apps"`
	CreatedAt     time.Time  `json:"created_at"`
	LastCheckedAt *time.Time `json:"last_checked_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
}

// trackingSuggestionResource is a server that already runs here as an app.
type trackingSuggestionResource struct {
	Provider string `json:"provider"`
	App      string `json:"app"`
	BaseURL  string `json:"base_url"`
}

type trackingConnectionsResponse struct {
	Connections []trackingConnectionResource `json:"connections"`
	Providers   []trackingProviderResource   `json:"providers"`
	Suggestions []trackingSuggestionResource `json:"suggestions"`
}

type createTrackingConnectionRequest struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Org      string `json:"org"`
	Team     string `json:"team"`
	APIKey   string `json:"api_key"` //nolint:gosec // request only, sealed on arrival
	Shared   bool   `json:"shared"`
}

func toTrackingConnectionResource(c store.TrackingConnection, apps []string) trackingConnectionResource {
	if apps == nil {
		apps = []string{}
	}
	return trackingConnectionResource{
		ID: c.ID, Name: c.Name, Provider: c.Provider, BaseURL: c.BaseURL, Org: c.Org, Team: c.Team, Shared: c.Shared,
		Apps: apps, CreatedAt: c.CreatedAt, LastCheckedAt: optionalTime(c.LastCheckedAt), LastError: c.LastError,
	}
}

func newTrackingID(prefix string) (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate tracking id: %w", err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

func (rt *Router) trackingOrNotImplemented(w http.ResponseWriter) (TrackingStore, bool) {
	if rt.trackingRows == nil {
		writeError(w, http.StatusNotImplemented, "error tracking connections are not available on this store")
		return nil, false
	}
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "error tracking connections are not configured on this control plane (no master key set)")
		return nil, false
	}
	return rt.trackingRows, true
}

func (rt *Router) trackingClientOptions(ctx context.Context) tracking.ClientOptions {
	allow := rt.runtimeSettings.Bool(ctx, runtimesettings.KeyTrackingAllowPrivate)
	return tracking.ClientOptions{
		Guard:   trafficpolicy.EgressGuard{AllowPrivate: allow, AllowLoopback: allow},
		Timeout: rt.runtimeSettings.Duration(ctx, runtimesettings.KeyTrackingRequestTimeout),
	}
}

func (rt *Router) trackingProvider(ctx context.Context, c store.TrackingConnection) (tracking.Provider, error) {
	key, err := rt.secrets.Resolve(ctx, store.TrackingConnectionSecretsKey(c.ID), trackingSecretAPIKey)
	if err != nil {
		return nil, errors.New("the stored API key cannot be read: disconnect and connect again")
	}
	return tracking.New(c.Provider, c.BaseURL, c.Org, c.Team, key, rt.trackingClientOptions(ctx))
}

// writeTrackingProviderError answers for a call to the outside server; none of these texts carries a key.
func writeTrackingProviderError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	for _, bad := range []error{tracking.ErrBaseURL, tracking.ErrUnauthorized, tracking.ErrNotFound, tracking.ErrOrgRequired, tracking.ErrTeamRequired, tracking.ErrNoKey, tracking.ErrUnsupported, tracking.ErrPlainHTTP, trafficpolicy.ErrBlockedTarget} {
		if errors.Is(err, bad) {
			status = http.StatusUnprocessableEntity
		}
	}
	writeError(w, status, tracking.Message(err))
}

// handleListTrackingConnections lists the connected servers. The API key is never returned.
func (rt *Router) handleListTrackingConnections(w http.ResponseWriter, r *http.Request) {
	rows, ok := rt.trackingOrNotImplemented(w)
	if !ok {
		return
	}
	list, err := rows.ListTrackingConnections(r.Context())
	if err != nil {
		rt.internalError(w, "api: list tracking connections failed", err)
		return
	}
	links, err := rows.ListTrackingLinks(r.Context())
	if err != nil {
		rt.internalError(w, "api: list tracking links failed", err)
		return
	}
	apps := map[string][]string{}
	for _, l := range links {
		apps[l.ConnectionID] = append(apps[l.ConnectionID], l.ServiceName)
	}
	out := trackingConnectionsResponse{Connections: []trackingConnectionResource{}, Providers: []trackingProviderResource{}}
	for _, c := range list {
		out.Connections = append(out.Connections, toTrackingConnectionResource(c, apps[c.ID]))
	}
	for _, p := range tracking.Catalog {
		out.Providers = append(out.Providers, trackingProviderResource(p))
	}
	if out.Suggestions, err = rt.trackingSuggestions(r.Context(), list); err != nil {
		rt.internalError(w, "api: find tracking servers failed", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// trackingServerImages names the images our templates run for a provider.
var trackingServerImages = []struct{ image, provider string }{
	{"glitchtip/glitchtip", tracking.GlitchTip},
	{"grafana/grafana", tracking.Grafana},
}

// trackingSuggestions finds servers that run here with a domain and are not connected yet.
func (rt *Router) trackingSuggestions(ctx context.Context, connected []store.TrackingConnection) ([]trackingSuggestionResource, error) {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	domains, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, c := range connected {
		known[strings.ToLower(c.BaseURL)] = true
	}
	first := map[string]string{}
	for _, d := range domains {
		if first[d.ServiceName] == "" && !strings.HasPrefix(d.Domain, "*") {
			first[d.ServiceName] = d.Domain
		}
	}
	out := []trackingSuggestionResource{}
	for _, svc := range services {
		base := "https://" + first[svc.Name]
		if first[svc.Name] == "" || known[strings.ToLower(base)] {
			continue
		}
		for _, k := range trackingServerImages {
			image := strings.TrimPrefix(svc.Image, "docker.io/")
			if rest, ok := strings.CutPrefix(image, k.image); ok && (rest == "" || rest[0] == ':' || rest[0] == '@') {
				out = append(out, trackingSuggestionResource{Provider: k.provider, App: svc.Name, BaseURL: base})
			}
		}
	}
	return out, nil
}

// handleCreateTrackingConnection checks the key against the server before anything is stored.
func (rt *Router) handleCreateTrackingConnection(w http.ResponseWriter, r *http.Request) {
	rows, ok := rt.trackingOrNotImplemented(w)
	if !ok {
		return
	}
	var req createTrackingConnectionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, trackingMaxBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	info, found := tracking.Lookup(req.Provider)
	if !found {
		writeError(w, http.StatusBadRequest, "unknown provider")
		return
	}
	if req.Name == "" {
		req.Name = info.Key
	}
	if !trackingNameRe.MatchString(req.Name) {
		writeError(w, http.StatusBadRequest, "name must be 1 to 32 lowercase letters, digits or dashes")
		return
	}
	req.APIKey = strings.TrimSpace(req.APIKey)
	if req.APIKey == "" {
		writeError(w, http.StatusBadRequest, "api_key is required")
		return
	}
	if req.BaseURL == "" {
		req.BaseURL = info.DefaultBaseURL
	}
	ctx := r.Context()
	opts := rt.trackingClientOptions(ctx)
	base, err := tracking.ParseBaseURL(req.BaseURL, opts.Guard.AllowPrivate)
	if err != nil {
		writeTrackingProviderError(w, err)
		return
	}
	provider, err := tracking.New(info.Key, base, strings.TrimSpace(req.Org), strings.TrimSpace(req.Team), req.APIKey, opts)
	if err != nil {
		writeTrackingProviderError(w, err)
		return
	}
	org, err := provider.Check(ctx)
	if err != nil {
		writeTrackingProviderError(w, err)
		return
	}
	id, err := newTrackingID("trk_")
	if err != nil {
		rt.internalError(w, "api: create tracking connection failed", err)
		return
	}
	_, actor, _, _ := rt.callerPrincipal(r)
	now := time.Now().UTC()
	c := store.TrackingConnection{
		ID: id, Name: req.Name, Provider: info.Key, BaseURL: base, Org: org, Team: strings.TrimSpace(req.Team),
		Shared: req.Shared, CreatedBy: actor, CreatedAt: now, LastCheckedAt: now,
	}
	if err := rows.CreateTrackingConnection(ctx, c); errors.Is(err, store.ErrTrackingConnectionExists) {
		writeError(w, http.StatusConflict, "a connection with this name already exists")
		return
	} else if err != nil {
		rt.internalError(w, "api: create tracking connection failed", err)
		return
	}
	if err := rt.secrets.SetValueGuarded(ctx, store.TrackingConnectionSecretsKey(id), trackingSecretAPIKey, req.APIKey, true); err != nil {
		if derr := rows.DeleteTrackingConnection(context.WithoutCancel(ctx), id); derr != nil {
			rt.logger.Error("api: roll back tracking connection failed", slog.String("id", id), slog.String("error", derr.Error()))
		}
		rt.internalError(w, "api: store tracking key failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, toTrackingConnectionResource(c, nil))
}

func (rt *Router) loadTrackingConnection(w http.ResponseWriter, r *http.Request, rows TrackingStore, id string) (store.TrackingConnection, bool) {
	c, err := rows.GetTrackingConnection(r.Context(), id)
	if errors.Is(err, store.ErrTrackingConnectionNotFound) {
		writeError(w, http.StatusNotFound, "connection not found")
		return c, false
	}
	if err != nil {
		rt.internalError(w, "api: load tracking connection failed", err)
		return c, false
	}
	return c, true
}

// handleDeleteTrackingConnection refuses while an app is linked, so no app loses its reports by surprise.
func (rt *Router) handleDeleteTrackingConnection(w http.ResponseWriter, r *http.Request) {
	rows, ok := rt.trackingOrNotImplemented(w)
	if !ok {
		return
	}
	c, ok := rt.loadTrackingConnection(w, r, rows, r.PathValue("id"))
	if !ok {
		return
	}
	// The row goes first: its foreign key is what decides whether the key may be destroyed.
	err := rows.DeleteTrackingConnection(r.Context(), c.ID)
	switch {
	case errors.Is(err, store.ErrTrackingConnectionInUse):
		writeError(w, http.StatusConflict, "this connection is still used by an app: detach it there first")
		return
	case errors.Is(err, store.ErrTrackingConnectionNotFound):
		writeError(w, http.StatusNotFound, "connection not found")
		return
	case err != nil:
		rt.internalError(w, "api: delete tracking connection failed", err)
		return
	}
	if err := rt.secrets.DeleteAll(context.WithoutCancel(r.Context()), store.TrackingConnectionSecretsKey(c.ID)); err != nil {
		rt.internalError(w, "api: clear tracking key failed", err, slog.String("id", c.ID))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTestTrackingConnection signs in to the server again with the stored key and records the result.
func (rt *Router) handleTestTrackingConnection(w http.ResponseWriter, r *http.Request) {
	rows, ok := rt.trackingOrNotImplemented(w)
	if !ok {
		return
	}
	c, ok := rt.loadTrackingConnection(w, r, rows, r.PathValue("id"))
	if !ok {
		return
	}
	provider, err := rt.trackingProvider(r.Context(), c)
	if err == nil {
		_, err = provider.Check(r.Context())
	}
	c.LastCheckedAt, c.LastError = time.Now().UTC(), ""
	if err != nil {
		c.LastError = tracking.Message(err)
	}
	if err := rows.SetTrackingConnectionCheck(r.Context(), c.ID, c.LastError, c.LastCheckedAt); err != nil {
		rt.internalError(w, "api: save tracking check failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toTrackingConnectionResource(c, nil))
}

type trackingProjectsResponse struct {
	Projects []tracking.Project `json:"projects"`
}

// handleListTrackingProjects lists the projects the stored key can see on the server.
func (rt *Router) handleListTrackingProjects(w http.ResponseWriter, r *http.Request) {
	rows, ok := rt.trackingOrNotImplemented(w)
	if !ok {
		return
	}
	c, ok := rt.loadTrackingConnection(w, r, rows, r.PathValue("id"))
	if !ok {
		return
	}
	if info, _ := tracking.Lookup(c.Provider); !info.Projects {
		writeJSON(w, http.StatusOK, trackingProjectsResponse{Projects: []tracking.Project{}})
		return
	}
	provider, err := rt.trackingProvider(r.Context(), c)
	if err != nil {
		writeTrackingProviderError(w, err)
		return
	}
	list, err := provider.Projects(r.Context())
	if err != nil {
		writeTrackingProviderError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, trackingProjectsResponse{Projects: list})
}
