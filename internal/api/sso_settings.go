package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

const (
	maxSSOGroupMappings = 200
	maxSSOGroupNameLen  = 256
)

type ssoGroupMappingResource struct {
	Group    string `json:"group"`
	RoleID   string `json:"role_id"`
	Priority int    `json:"priority"`
	// TeamIDs are optional: clients that omit it map the role only.
	TeamIDs []string `json:"team_ids,omitempty"`
}

type ssoGroupMappingsBody struct {
	Mappings []ssoGroupMappingResource `json:"mappings"`
}

// ssoGroupMappingPut is one PUT row. A nil TeamIDs keeps the stored teams of that group, only [] clears them.
type ssoGroupMappingPut struct {
	Group    string    `json:"group"`
	RoleID   string    `json:"role_id"`
	Priority int       `json:"priority"`
	TeamIDs  *[]string `json:"team_ids,omitempty"`
}

type ssoGroupMappingsPutBody struct {
	Mappings []ssoGroupMappingPut `json:"mappings"`
}

// carryMappingTeams fills the teams of rows that omitted team_ids from the stored mapping of the same group.
func carryMappingTeams(rows []ssoGroupMappingPut, stored []store.SSOGroupMapping) []store.SSOGroupMapping {
	byGroup := make(map[string][]string, len(stored))
	for _, m := range stored {
		byGroup[strings.ToLower(strings.TrimSpace(m.Group))] = m.TeamIDs
	}
	out := make([]store.SSOGroupMapping, 0, len(rows))
	for _, m := range rows {
		g := strings.TrimSpace(m.Group)
		m2 := store.SSOGroupMapping{Group: g, RoleID: m.RoleID, Priority: m.Priority}
		if m.TeamIDs != nil {
			m2.TeamIDs = *m.TeamIDs
		} else {
			m2.TeamIDs = byGroup[strings.ToLower(g)]
		}
		out = append(out, m2)
	}
	return out
}

type ssoSettingsResource struct {
	EnforceSSO       bool   `json:"enforce_sso"`
	SPCertificatePEM string `json:"sp_certificate"`
	BaseURL          string `json:"base_url"`
	BaseURLError     string `json:"base_url_error,omitempty"`
	MasterKeyMissing bool   `json:"master_key_missing"`
	SCIMBaseURL      string `json:"scim_base_url"`
	SCIMDefaultRole  string `json:"scim_default_role_id"`
}

// ssoSettingsRequest changes only the fields it carries.
type ssoSettingsRequest struct {
	EnforceSSO        *bool   `json:"enforce_sso"`
	SCIMDefaultRoleID *string `json:"scim_default_role_id"`
}

func (rt *Router) handleListSSOGroupMappings(w http.ResponseWriter, r *http.Request) {
	if !rt.ssoReady(w) {
		return
	}
	ms, err := rt.sso.ListSSOGroupMappings(r.Context())
	if err != nil {
		rt.internalError(w, "api: list sso group mappings failed", err)
		return
	}
	out := ssoGroupMappingsBody{Mappings: make([]ssoGroupMappingResource, 0, len(ms))}
	for _, m := range ms {
		out.Mappings = append(out.Mappings, ssoGroupMappingResource{Group: m.Group, RoleID: m.RoleID, Priority: m.Priority, TeamIDs: m.TeamIDs})
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePutSSOGroupMappings replaces the whole mapping set in one step.
func (rt *Router) handlePutSSOGroupMappings(w http.ResponseWriter, r *http.Request) {
	if !rt.ssoReady(w) {
		return
	}
	var body ssoGroupMappingsPutBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(body.Mappings) > maxSSOGroupMappings {
		writeError(w, http.StatusBadRequest, "at most 200 group mappings")
		return
	}
	for _, m := range body.Mappings {
		g := strings.TrimSpace(m.Group)
		if g == "" || len(g) > maxSSOGroupNameLen || m.RoleID == "" {
			writeError(w, http.StatusBadRequest, "every mapping needs a group (at most 256 characters) and a role_id")
			return
		}
	}
	stored, err := rt.sso.ListSSOGroupMappings(r.Context())
	if err != nil {
		rt.internalError(w, "api: list sso group mappings failed", err)
		return
	}
	ms := carryMappingTeams(body.Mappings, stored)
	for _, m := range ms {
		if err := rt.ssoGrantableRole(r.Context(), m.RoleID); errors.Is(err, errSSORoleGrantsRoot) {
			writeError(w, http.StatusBadRequest, "a group mapping cannot grant a role that holds root: grant root to a person directly")
			return
		}
	}
	err = rt.sso.ReplaceSSOGroupMappings(r.Context(), ms, time.Now())
	switch {
	case errors.Is(err, store.ErrSSOGroupDuplicate):
		writeError(w, http.StatusBadRequest, "a group is mapped more than once")
		return
	case errors.Is(err, store.ErrOrganizationNotFound):
		writeError(w, http.StatusBadRequest, "a team_id does not name a team")
		return
	case errors.Is(err, store.ErrRoleNotFound):
		writeError(w, http.StatusBadRequest, "a role_id does not name a stored role")
		return
	case err != nil:
		rt.internalError(w, "api: replace sso group mappings failed", err)
		return
	}
	rt.handleListSSOGroupMappings(w, r)
}

func (rt *Router) ssoSettingsView(ctx context.Context) (ssoSettingsResource, error) {
	s, err := rt.sso.GetSSOSettings(ctx)
	if err != nil {
		return ssoSettingsResource{}, err
	}
	res := ssoSettingsResource{EnforceSSO: s.EnforceSSO, SPCertificatePEM: rt.authEngine.SAMLCertificatePEM(),
		MasterKeyMissing: !rt.authEngine.SAMLEnabled(), SCIMBaseURL: rt.scimBase(ctx), SCIMDefaultRole: s.SCIMDefaultRoleID}
	if base, err := rt.samlBaseURL(ctx); err != nil {
		res.BaseURLError = err.Error()
	} else {
		res.BaseURL = base
	}
	return res, nil
}

func (rt *Router) handleGetSSOSettings(w http.ResponseWriter, r *http.Request) {
	if !rt.ssoReady(w) {
		return
	}
	res, err := rt.ssoSettingsView(r.Context())
	if err != nil {
		rt.internalError(w, "api: get sso settings failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handlePutSSOSettings toggles SSO enforcement and the SCIM default role.
// Turning enforcement on needs at least one usable connection, so nobody but
// root is ever left with no way in.
func (rt *Router) handlePutSSOSettings(w http.ResponseWriter, r *http.Request) {
	if !rt.ssoReady(w) {
		return
	}
	var req ssoSettingsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.SCIMDefaultRoleID != nil {
		err := rt.sso.SetSCIMDefaultRole(r.Context(), *req.SCIMDefaultRoleID, time.Now())
		if errors.Is(err, store.ErrRoleNotFound) {
			writeError(w, http.StatusBadRequest, "scim_default_role_id does not name a stored role")
			return
		}
		if err != nil {
			rt.internalError(w, "api: put sso settings failed", err)
			return
		}
	}
	if req.EnforceSSO == nil {
		rt.handleGetSSOSettings(w, r)
		return
	}
	if *req.EnforceSSO {
		conns, err := rt.sso.ListSSOConnections(r.Context())
		if err != nil {
			rt.internalError(w, "api: put sso settings failed", err)
			return
		}
		if !rt.authEngine.SAMLEnabled() || !slices.ContainsFunc(conns, samlUsable) {
			writeError(w, http.StatusConflict, "enable a SAML connection before requiring single sign-on")
			return
		}
	}
	if err := rt.sso.SetSSOEnforce(r.Context(), *req.EnforceSSO, time.Now()); err != nil {
		rt.internalError(w, "api: put sso settings failed", err)
		return
	}
	rt.handleGetSSOSettings(w, r)
}

// ssoBlocksLocalSignIn reports whether a disabled account or SSO enforcement
// refuses a local sign-in. Root keeps password sign-in as the break-glass path;
// an unreadable policy refuses, and enforcement is ignored while SAML is gated off.
func (rt *Router) ssoBlocksLocalSignIn(ctx context.Context, userID string) bool {
	if rt.accountDisabled(ctx, userID) {
		return true
	}
	if rt.sso == nil || !experimental.Enabled(experimental.SAMLSCIM) {
		return false
	}
	s, err := rt.sso.GetSSOSettings(ctx)
	if err != nil {
		rt.logger.Error("api: read sso enforcement failed, refusing password sign-in", slog.String("user_id", userID), slog.String("error", err.Error()))
		return true
	}
	if !s.EnforceSSO {
		return false
	}
	user, err := rt.auth.GetUserByID(ctx, userID)
	if err != nil {
		return true
	}
	return !slices.Contains(user.Abilities, AbilityRoot)
}

const ssoRequiredMessage = "this account cannot sign in this way: use single sign-on from the sign-in page, or ask an administrator"

const passwordChangeRequiredMessage = "a password change is required: use forgot password on the sign-in page to set a new one"
