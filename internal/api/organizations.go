package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// organizationResource is the wire shape for an organization.
type organizationResource struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	CreatedAt   string `json:"created_at"`
	Slug        string `json:"slug,omitempty"`
	Description string `json:"description,omitempty"`
	AvatarURL   string `json:"avatar_url,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
	Banner      string `json:"banner"`
	Accent      string `json:"accent"`
	// BannerImageURL is set when an uploaded banner exists; it takes precedence over the Banner preset.
	BannerImageURL string `json:"banner_image_url,omitempty"`
	ProjectCount   int    `json:"project_count"`
	AppCount       int    `json:"app_count"`
	MemberCount    int    `json:"member_count"`
	IsDefault      bool   `json:"is_default"`
}

func toOrganizationResource(o store.Organization) organizationResource {
	return organizationResource{ID: o.ID, Name: o.Name, CreatedAt: o.CreatedAt, Slug: o.Slug, Description: o.Description, AvatarURL: orgAvatarURL(o), UpdatedAt: o.UpdatedAt,
		Banner: orElse(o.Banner, store.DefaultOrgBanner), Accent: orElse(o.Accent, store.DefaultOrgAccent), BannerImageURL: orgBannerImageURL(o), ProjectCount: o.ProjectCount,
		AppCount: o.AppCount, MemberCount: o.MemberCount, IsDefault: o.ID == store.DefaultTeamID}
}

func orElse(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

type createOrganizationRequest struct {
	Name   string `json:"name"`
	Banner string `json:"banner"`
	Accent string `json:"accent"`
}

type organizationPresetsResource struct {
	Banners []string `json:"banner_presets"`
	Accents []string `json:"accent_presets"`
}

// handleListOrganizationPresets handles GET /api/v1/organizations/presets so the UI
// does not duplicate the allowlists.
func (rt *Router) handleListOrganizationPresets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, organizationPresetsResource{Banners: store.OrgBannerPresets, Accents: store.OrgAccentPresets})
}

// writeOrgDesignError maps a design validation error to its coded 400; false if err is another error.
func writeOrgDesignError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, store.ErrInvalidOrgBanner):
		writeCodedError(w, http.StatusBadRequest, errCodeOrgBannerInvalid, "unknown banner; use one of: "+strings.Join(store.OrgBannerPresets, ", "))
	case errors.Is(err, store.ErrInvalidOrgAccent):
		writeCodedError(w, http.StatusBadRequest, errCodeOrgAccentInvalid, "unknown accent; use one of: "+strings.Join(store.OrgAccentPresets, ", "))
	default:
		return false
	}
	return true
}

// handleListOrganizations handles GET /api/v1/organizations.
func (rt *Router) handleListOrganizations(w http.ResponseWriter, r *http.Request) {
	orgs, err := rt.organizations.ListOrganizations(r.Context())
	if err != nil {
		rt.internalError(w, "api: list organizations failed", err)
		return
	}
	out := make([]organizationResource, 0, len(orgs))
	for _, o := range orgs {
		if !visibleOrganization(r, o.ID) {
			continue
		}
		out = append(out, toOrganizationResource(o))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetOrganization handles GET /api/v1/organizations/{id}.
func (rt *Router) handleGetOrganization(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	o, err := rt.organizations.GetOrganization(r.Context(), id)
	if errors.Is(err, store.ErrOrganizationNotFound) {
		writeError(w, http.StatusNotFound, "organization not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get organization failed", err, slog.String("id", id))
		return
	}
	writeJSON(w, http.StatusOK, toOrganizationResource(o))
}

// handleCreateOrganization handles POST /api/v1/organizations.
func (rt *Router) handleCreateOrganization(w http.ResponseWriter, r *http.Request) {
	var req createOrganizationRequest
	if !decodeReq(w, r, &req) {
		return
	}
	name, ok := cleanNameInput(w, "name", req.Name)
	if !ok {
		return
	}
	req.Name = name
	if req.Banner != "" {
		if err := store.ValidateOrgBanner(req.Banner); writeOrgDesignError(w, err) {
			return
		}
	}
	if req.Accent != "" {
		if err := store.ValidateOrgAccent(req.Accent); writeOrgDesignError(w, err) {
			return
		}
	}

	caller, err := rt.resolveTeamCaller(r, "")
	if err != nil {
		rt.internalError(w, "api: create organization: caller", err)
		return
	}
	if rt.orgCreateNeedsRoot(r.Context()) && !caller.root {
		writeError(w, http.StatusForbidden, "creating an organization needs the root ability")
		return
	}
	o, err := rt.createOrganizationDesigned(r.Context(), store.Organization{Name: req.Name, Banner: req.Banner, Accent: req.Accent}, caller.userID)
	if err != nil {
		rt.internalError(w, "api: create organization failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, toOrganizationResource(o))
}

// createOrganizationWithOwner is the one create path behind POST
// /organizations and POST /teams, so both give the creator an owner row.
// An empty ownerUserID (a token with no owner) creates the org without one.
func (rt *Router) createOrganizationWithOwner(ctx context.Context, name, ownerUserID string) (store.Organization, error) {
	return rt.createOrganizationDesigned(ctx, store.Organization{Name: name}, ownerUserID)
}

func (rt *Router) createOrganizationDesigned(ctx context.Context, in store.Organization, ownerUserID string) (store.Organization, error) {
	id, err := randomOrganizationID()
	if err != nil {
		return store.Organization{}, fmt.Errorf("generate id: %w", err)
	}
	in.ID, in.Name, in.CreatedAt = id, strings.TrimSpace(in.Name), time.Now().UTC().Format(time.RFC3339)
	in.Banner, in.Accent = orElse(in.Banner, store.DefaultOrgBanner), orElse(in.Accent, store.DefaultOrgAccent)
	o := in
	if err := rt.organizations.SaveOrganization(ctx, o); err != nil {
		return store.Organization{}, fmt.Errorf("save: %w", err)
	}
	if ownerUserID != "" {
		if err := rt.teamAdmin().AddTeamMember(ctx, id, ownerUserID, store.TeamRoleOwner); err != nil {
			// Without its owner row the org would be unreachable, so undo the save.
			err = errors.Join(err, rt.organizations.DeleteOrganization(context.WithoutCancel(ctx), id))
			return store.Organization{}, fmt.Errorf("add owner: %w", err)
		}
	}
	return o, nil
}

// strictOrgIsolation reports the live strict isolation setting.
func (rt *Router) strictOrgIsolation(ctx context.Context) bool {
	return rt.runtimeSettings != nil && rt.runtimeSettings.Bool(ctx, runtimesettings.KeyOrgsStrictIsolation)
}

// provisionCtx drops the default org membership of a provisioned user when
// strict isolation is on and orgs.provisioned_default_membership is off.
func (rt *Router) provisionCtx(ctx context.Context) context.Context {
	if rt.strictOrgIsolation(ctx) && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyOrgsProvisionedDefaultMembership) {
		return store.WithoutDefaultTeam(ctx)
	}
	return ctx
}

// orgCreateNeedsRoot is true under strict isolation unless write admins may create orgs.
func (rt *Router) orgCreateNeedsRoot(ctx context.Context) bool {
	return rt.strictOrgIsolation(ctx) && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyOrgsAdminsCanCreate)
}

// handleDeleteOrganization handles DELETE /api/v1/organizations/{id}. By
// default member projects survive (projects.org_id is ON DELETE SET NULL).
// cascade=true tears down every app and database in them first, see
// deleteWithMembers.
func (rt *Router) handleDeleteOrganization(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == store.DefaultTeamID {
		writeError(w, http.StatusConflict, "the default team cannot be deleted")
		return
	}
	if rt.refuseOrphaningDelete(w, r, "organization", id) {
		return
	}
	rt.deleteWithMembers(w, r, "organization", func(ctx context.Context) (cascadeScope, error) {
		return rt.organizationScope(ctx, id)
	}, func(ctx context.Context, sc cascadeScope) error {
		for _, projectID := range sc.projects {
			if err := rt.deleteProjectAndCanvasPrefs(ctx, projectID); err != nil && !errors.Is(err, store.ErrProjectNotFound) {
				return fmt.Errorf("delete project %q: %w", projectID, err)
			}
		}
		return rt.organizations.DeleteOrganization(ctx, id)
	})
}

type setProjectOrganizationRequest struct {
	OrgID string `json:"org_id"`
}

// refuseTeamMoveMounts keeps a team's code-running keys away from host mounts joining it.
func (rt *Router) refuseTeamMoveMounts(w http.ResponseWriter, r *http.Request, projectID, orgID string) bool {
	if rt.callerHasAbility(r, AbilityRoot) {
		return false
	}
	holds, err := rt.tiersHoldRunKeys(r.Context(), envTier{sharedKindOrganization, orgID})
	if err != nil {
		rt.internalError(w, "api: move project: check host mounts failed", err)
		return true
	}
	if !holds {
		return false
	}
	names, err := rt.projectConsumers(r.Context(), projectID)
	if err != nil {
		rt.internalError(w, "api: move project: check host mounts failed", err)
		return true
	}
	return rt.refuseBindMountApps(w, r, names...)
}

// handleSetProjectOrganization moves a project to another team, or previews the move with ?dry_run=true.
//
// handleSetProjectOrganization handles PUT /api/v1/projects/{id}/organization.
// org_id "" clears the assignment. The preview is a query flag on the same PUT
// so it shares this route's authorization and body.
func (rt *Router) handleSetProjectOrganization(w http.ResponseWriter, r *http.Request) {
	projectID := r.PathValue("id")

	var req setProjectOrganizationRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.OrgID != "" {
		if _, err := rt.organizations.GetOrganization(r.Context(), req.OrgID); err != nil {
			writeError(w, http.StatusBadRequest, "unknown org_id")
			return
		}
	}
	src, actor, ok := rt.mayMoveProjectBetweenTeams(w, r, projectID, req.OrgID)
	if !ok {
		return
	}
	mover, ok := rt.teamDB().(projectTeamMover)
	if !ok {
		writeError(w, http.StatusNotImplemented, "moving projects is not available on this control plane")
		return
	}

	dryRun := r.URL.Query().Get("dry_run") == "true"
	move := store.ProjectMove{
		ProjectID: projectID, OrgID: req.OrgID, DryRun: dryRun, QuotaDefaults: rt.quotaDefaults(r.Context()),
		ExpectedFrom: src, ActorID: actor, ActorName: actor,
	}
	if u, err := rt.auth.GetUserByID(r.Context(), actor); err == nil {
		move.ActorName = u.Email
	}
	for i := range move.EventIDs {
		id, err := randomOpaqueID("tev_")
		if err != nil {
			rt.internalError(w, "api: move project: event id", err)
			return
		}
		move.EventIDs[i] = id
	}
	if req.OrgID != "" && req.OrgID != src {
		defer lockRunKeys()()
		if rt.refuseTeamMoveMounts(w, r, projectID, req.OrgID) {
			return
		}
	}
	plan, err := mover.MoveProjectTeam(r.Context(), move)
	switch {
	case errors.Is(err, store.ErrProjectNotFound):
		writeError(w, http.StatusNotFound, "project not found")
		return
	case errors.Is(err, store.ErrProjectTeamChanged):
		writeError(w, http.StatusConflict, "the project changed teams meanwhile, check it and try again")
		return
	case errors.Is(err, store.ErrProjectMoveBlocked):
		codes := make([]string, 0, len(plan.Blockers))
		for _, b := range plan.Blockers {
			codes = append(codes, b.Code+" ("+strings.Join(b.Items, ", ")+")")
		}
		writeError(w, http.StatusConflict, "project cannot be moved: "+strings.Join(codes, "; "))
		return
	case err != nil:
		rt.internalError(w, "api: set project organization failed", err, slog.String("project_id", projectID))
		return
	}
	if dryRun {
		writeJSON(w, http.StatusOK, plan)
		return
	}
	p, err := rt.projects.GetProject(r.Context(), projectID)
	if err != nil {
		rt.internalError(w, "api: reload project after org assignment failed", err, slog.String("project_id", projectID))
		return
	}
	writeJSON(w, http.StatusOK, toProjectResource(p))
}

type projectTeamMover interface {
	MoveProjectTeam(ctx context.Context, m store.ProjectMove) (store.ProjectMovePlan, error)
}

// randomOrganizationID mirrors randomProjectID exactly.
func randomOrganizationID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate organization id: %w", err)
	}
	return "org_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// OrganizationStore is the store surface the organizations handlers need.
type OrganizationStore interface {
	SaveOrganization(ctx context.Context, o store.Organization) error
	GetOrganization(ctx context.Context, id string) (store.Organization, error)
	ListOrganizations(ctx context.Context) ([]store.Organization, error)
	DeleteOrganization(ctx context.Context, id string) error
	SetProjectOrganization(ctx context.Context, projectID, orgID string) error
	// SetOrganizationEnvVars/ListOrganizationEnvVars back GET/PUT
	// /api/v1/organizations/{id}/env (organization_env.go): shared env
	// vars every project filed under this organization inherits as the
	// base layer beneath its own project_env_vars tier
	// (internal/reconcile/application's resolveEnv), full-replace on
	// write, mirroring ProjectStore's SetProjectEnvVars/ListProjectEnvVars
	// one level up.
	SetOrganizationEnvVars(ctx context.Context, orgID string, vars map[string]string) error
	ListOrganizationEnvVars(ctx context.Context, orgID string) (map[string]string, error)
	// ListOrganizationEnvVarsDetailed/SetOrganizationSecretEnvVar/
	// DeleteOrganizationSecretEnvVar/ListOrganizationSecretEnvKeys back
	// GET /api/v1/organizations/{id}/env/all and the secret-var
	// sub-resource routes (organization_env.go), mirroring ProjectStore's
	// own secret-capable extension one tier down.
	ListOrganizationEnvVarsDetailed(ctx context.Context, orgID string) ([]store.SharedEnvVar, error)
	SetOrganizationSecretEnvVar(ctx context.Context, orgID, key string) error
	DeleteOrganizationSecretEnvVar(ctx context.Context, orgID, key string) error
	ListOrganizationSecretEnvKeys(ctx context.Context, orgID string) ([]string, error)
}
