package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/workloadid"
)

type workloadIdentityStore interface {
	GetAppWorkloadIdentity(ctx context.Context, app string) (store.AppWorkloadIdentity, error)
	PutAppWorkloadIdentity(ctx context.Context, wi store.AppWorkloadIdentity) error
	GetProject(ctx context.Context, id string) (store.Project, error)
}

type workloadIdentityResource struct {
	App        string   `json:"app"`
	Enabled    bool     `json:"enabled"`
	Audiences  []string `json:"audiences"`
	TTLSeconds int      `json:"ttl_seconds"`
	// Configured is false when this install has no reachable issuer, so no token can be minted.
	Configured bool                 `json:"configured"`
	IssuerURL  string               `json:"issuer_url,omitempty"`
	JWKSURL    string               `json:"jwks_url,omitempty"`
	Subject    string               `json:"subject"`
	MountPath  string               `json:"mount_path,omitempty"`
	Trust      []workloadid.Snippet `json:"trust"`
}

type setWorkloadIdentityRequest struct {
	Enabled    *bool     `json:"enabled"`
	Audiences  *[]string `json:"audiences"`
	TTLSeconds *int      `json:"ttl_seconds"`
}

func (rt *Router) loadWorkloadIdentityApp(w http.ResponseWriter, r *http.Request) (string, *store.DesiredService, workloadIdentityStore, bool) {
	// ref: 01d9586051c6
	// ref: 61d9b0e4f2a7
	name := r.PathValue("name")
	st, ok := rt.apps.(workloadIdentityStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "workload identity is not available")
		return "", nil, nil, false
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		rt.writeAppNotFound(r.Context(), w, name)
		return "", nil, nil, false
	} else if err != nil {
		rt.internalError(w, "api: workload identity: load app", err, slog.String("name", name))
		return "", nil, nil, false
	}
	return name, svc, st, true
}

func (rt *Router) workloadIdentityView(ctx context.Context, st workloadIdentityStore, svc *store.DesiredService, wi store.AppWorkloadIdentity) workloadIdentityResource {
	project := ""
	if svc.ProjectID != "" {
		if p, err := st.GetProject(ctx, svc.ProjectID); err == nil {
			project = p.Name
		}
	}
	out := workloadIdentityResource{
		App: wi.App, Enabled: wi.Enabled, Audiences: wi.Audiences, TTLSeconds: wi.TTLSeconds,
		Configured: rt.oidcJWKS != nil && rt.oidcIssuerURL != "",
		Subject:    workloadid.Subject(project, wi.App),
	}
	if out.Audiences == nil {
		out.Audiences = []string{}
	}
	if rt.runtimeSettings != nil {
		out.MountPath = rt.runtimeSettings.String(ctx, runtimesettings.KeyIdentityMountPath)
	}
	aud := ""
	if len(wi.Audiences) > 0 {
		aud = wi.Audiences[0]
	}
	if out.Configured {
		out.IssuerURL = rt.oidcIssuerURL
		out.JWKSURL = rt.oidcIssuerURL + "/.well-known/jwks.json"
		out.Trust = workloadid.Snippets(out.IssuerURL, out.Subject, aud)
	} else {
		out.Trust = []workloadid.Snippet{}
	}
	return out
}

// handleGetAppWorkloadIdentity returns the app's identity setting, its issuer and subject, and trust setups per provider.
//
// GET /api/v1/apps/{name}/identity
func (rt *Router) handleGetAppWorkloadIdentity(w http.ResponseWriter, r *http.Request) {
	name, svc, st, ok := rt.loadWorkloadIdentityApp(w, r)
	if !ok {
		return
	}
	wi, err := st.GetAppWorkloadIdentity(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: get workload identity", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, rt.workloadIdentityView(r.Context(), st, svc, wi))
}

// handleSetAppWorkloadIdentity changes only the fields sent; enabling needs a reachable issuer and an audience.
//
// PUT /api/v1/apps/{name}/identity
func (rt *Router) handleSetAppWorkloadIdentity(w http.ResponseWriter, r *http.Request) {
	name, svc, st, ok := rt.loadWorkloadIdentityApp(w, r)
	if !ok {
		return
	}
	var req setWorkloadIdentityRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	wi, err := st.GetAppWorkloadIdentity(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: set workload identity: load", err, slog.String("name", name))
		return
	}
	if req.Audiences != nil {
		auds, err := cleanIdentityAudiences(*req.Audiences)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		wi.Audiences = auds
	}
	if req.TTLSeconds != nil {
		if *req.TTLSeconds < 0 {
			writeError(w, http.StatusBadRequest, "ttl_seconds must not be negative")
			return
		}
		wi.TTLSeconds = *req.TTLSeconds
	}
	if req.Enabled != nil {
		wi.Enabled = *req.Enabled
	}
	if wi.Enabled && len(wi.Audiences) == 0 {
		writeError(w, http.StatusBadRequest, "set at least one audience before enabling identity")
		return
	}
	if wi.Enabled && (rt.oidcJWKS == nil || rt.oidcIssuerURL == "") {
		writeError(w, http.StatusConflict, "no reachable issuer URL: set the dashboard URL or APP_OIDC_ISSUER_URL")
		return
	}
	if err := st.PutAppWorkloadIdentity(r.Context(), wi); err != nil {
		rt.internalError(w, "api: set workload identity", err, slog.String("name", name))
		return
	}
	title := "Workload identity turned off"
	if wi.Enabled {
		title = "Workload identity settings changed"
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventConfigChange, Title: title})
	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, rt.workloadIdentityView(r.Context(), st, svc, wi))
}

func cleanIdentityAudiences(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, a := range in {
		a = strings.TrimSpace(a)
		if a == "" {
			return nil, errors.New("audience must not be empty")
		}
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out, nil
}
