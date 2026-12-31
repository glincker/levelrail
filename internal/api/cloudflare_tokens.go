package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudflareTokenBodyLimit = 1 << 16
	cloudflareTokenNameMax   = 100
	defaultTokenTTLMaxDays   = 90
	cloudflareMintReason     = "creates a new Cloudflare API token"
	cloudflareRevokeReason   = "revokes a Cloudflare API token, anything that uses it stops working"
)

var cloudflareTokenIDRE = lazyre.New(`^[A-Za-z0-9_-]{1,64}$`)

// hubTokenSource lets the real service hand out the stored token without a feature check.
type hubTokenSource interface {
	HubToken(ctx context.Context) (string, error)
}

// cloudflareRawToken returns the stored hub token, or writes the coded answer naming why there is none.
func (rt *Router) cloudflareRawToken(w http.ResponseWriter, r *http.Request) (string, bool) {
	// ref: 1a81be34056a
	if rt.cloudflareHub == nil {
		writeCloudflareError(w, http.StatusNotImplemented, "not_available", "cloudflare is not configured on this control plane")
		return "", false
	}
	var tok string
	var err error
	if src, ok := rt.cloudflareHub.(hubTokenSource); ok {
		tok, err = src.HubToken(r.Context())
	} else {
		tok, err = rt.cloudflareHub.TokenFor(r.Context(), cloudflarehub.FeatureAccount)
	}
	if err != nil {
		rt.internalError(w, "api: cloudflare token manager token", err)
		return "", false
	}
	if tok == "" {
		writeCloudflareError(w, http.StatusNotFound, "not_connected", "cloudflare is not connected")
		return "", false
	}
	return tok, true
}

// cloudflareAccountHint says which permission the stored token lacks to reveal its account.
func (rt *Router) cloudflareAccountHint(ctx context.Context) string {
	var chk *cloudflarehub.Check
	if rt.cloudflareHub != nil {
		if st, err := rt.cloudflareHub.Status(ctx); err == nil {
			chk = st.Check
		}
	}
	return cloudflarehub.AccountUnknownMessage(chk)
}

// cloudflareTokensClient builds the token manager client for the hub token.
func (rt *Router) cloudflareTokensClient(w http.ResponseWriter, r *http.Request) (*cloudflarehub.Tokens, bool) {
	tok, ok := rt.cloudflareRawToken(w, r)
	if !ok {
		return nil, false
	}
	t := &cloudflarehub.Tokens{C: rt.workersConsole(tok), AccountID: rt.cloudflareAccountID(r.Context())}
	if st, err := rt.cloudflareHub.Status(r.Context()); err == nil && st.Check != nil {
		t.Account = st.Check.TokenType == cloudflarehub.TypeAccount
	}
	if t.Account && t.AccountID == "" {
		writeCloudflareError(w, http.StatusConflict, "account_unknown", rt.cloudflareAccountHint(r.Context()))
		return nil, false
	}
	return t, true
}

type cloudflareTokenPolicyView struct {
	Effect           string   `json:"effect"`
	PermissionGroups []string `json:"permission_groups"`
	Resources        []string `json:"resources"`
}

type cloudflareHubTokenView struct {
	ID         string                      `json:"id"`
	Name       string                      `json:"name"`
	Status     string                      `json:"status"`
	ExpiresAt  *string                     `json:"expires_at"`
	LastUsedAt *string                     `json:"last_used_at"`
	Policies   []cloudflareTokenPolicyView `json:"policies"`
}

type cloudflareManagedTokenView struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Status            string  `json:"status"`
	ExpiresAt         *string `json:"expires_at"`
	IssuedByLevelrail bool    `json:"issued_by_levelrail"`
}

type cloudflareTokensList struct {
	HubToken cloudflareHubTokenView       `json:"hub_token"`
	Tokens   []cloudflareManagedTokenView `json:"tokens"`
	Sources  map[string]string            `json:"sources"`
}

func tokenTime(t *time.Time) *string {
	if t == nil || t.IsZero() {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

func hubTokenView(id string, info cloudflarehub.TokenInfo) cloudflareHubTokenView {
	v := cloudflareHubTokenView{ID: id, Name: info.Name, Status: info.Status, ExpiresAt: tokenTime(info.ExpiresAt), LastUsedAt: tokenTime(info.LastUsedAt), Policies: []cloudflareTokenPolicyView{}}
	if v.Status == "" {
		v.Status = "active"
	}
	for _, p := range info.Policies {
		v.Policies = append(v.Policies, cloudflareTokenPolicyView{Effect: p.Effect, PermissionGroups: p.PermissionGroups, Resources: p.Resources})
	}
	return v
}

func (rt *Router) handleListCloudflareTokens(w http.ResponseWriter, r *http.Request) {
	t, ok := rt.cloudflareTokensClient(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), rt.cloudflareSectionTimeout(r.Context()))
	defer cancel()
	out := cloudflareTokensList{Tokens: []cloudflareManagedTokenView{}, Sources: map[string]string{"tokens": "ok"}}
	id, err := t.VerifyID(ctx)
	if err != nil {
		rt.workersError(w, "api: cloudflare tokens: verify hub token", err)
		return
	}
	info, err := t.Get(ctx, id)
	if err != nil && certSourceState(err) != "forbidden" {
		rt.workersError(w, "api: cloudflare tokens: read hub token", err)
		return
	}
	out.HubToken = hubTokenView(id, info)
	rt.fillHubTokenLifetime(r.Context(), &out.HubToken)
	if err != nil {
		out.Sources["tokens"] = "forbidden"
		writeJSON(w, http.StatusOK, out)
		return
	}
	all, err := t.List(ctx)
	if err != nil {
		if certSourceState(err) != "forbidden" {
			rt.workersError(w, "api: cloudflare tokens: list", err)
			return
		}
		out.Sources["tokens"] = "forbidden"
		writeJSON(w, http.StatusOK, out)
		return
	}
	for _, a := range all {
		out.Tokens = append(out.Tokens, cloudflareManagedTokenView{ID: a.ID, Name: a.Name, Status: a.Status, ExpiresAt: tokenTime(a.ExpiresAt),
			IssuedByLevelrail: strings.HasPrefix(a.Name, cloudflarehub.TokenNamePrefix)})
	}
	writeJSON(w, http.StatusOK, out)
}

type cloudflareMintRequest struct {
	Name             string   `json:"name"`
	PermissionGroups []string `json:"permission_groups"`
	Resources        []string `json:"resources"`
	TTLDays          *int     `json:"ttl_days"`
	DryRun           bool     `json:"dry_run"`
}

type cloudflareMintPlan struct {
	Plan     cloudflarehub.MintPlan `json:"plan"`
	Critical bool                   `json:"critical"`
	StepUp   *cloudflareDNSStepUp   `json:"step_up"`
}

// tokenError maps a Cloudflare failure of a token call; a missing token is a coded 404.
func (rt *Router) tokenError(w http.ResponseWriter, msg string, err error) {
	if errors.Is(err, cloudflarehub.ErrNotFound) {
		writeCloudflareError(w, http.StatusNotFound, "token_not_found", "no such token")
		return
	}
	rt.workersError(w, msg, err)
}

func (rt *Router) handleMintCloudflareToken(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[cloudflareMintRequest](w, r, cloudflareTokenBodyLimit)
	if !ok {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > cloudflareTokenNameMax || strings.ContainsAny(name, "\x00\r\n") {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_name", "the name must be 1 to 100 characters")
		return
	}
	account, zones, err := cloudflarehub.ParseResources(req.Resources, cloudflareZoneIDRE.MatchString)
	if err != nil {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_resource", `resources accept only "account" or "zone/<zone id>"`)
		return
	}
	ttlMax := rt.settingInt(r.Context(), runtimesettings.KeyCloudflareTokenTTLMaxDays, defaultTokenTTLMaxDays)
	ttl := ttlMax
	if req.TTLDays != nil {
		ttl = *req.TTLDays
	}
	if ttl < 1 || ttl > ttlMax {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_ttl", "ttl_days must be from 1 up to the configured maximum")
		return
	}
	expires := time.Now().UTC().Add(time.Duration(ttl) * 24 * time.Hour).Truncate(time.Second)
	if !wantsDryRun(r, req.DryRun) && !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareMintReason) {
		return
	}
	t, ok := rt.cloudflareTokensClient(w, r)
	if !ok {
		return
	}
	if t.AccountID == "" {
		writeCloudflareError(w, http.StatusConflict, "account_unknown", rt.cloudflareAccountHint(r.Context()))
		return
	}
	if len(zones) > 0 {
		known, zerr := t.C.ZoneIDs(r.Context())
		if zerr != nil {
			rt.tokenError(w, "api: cloudflare tokens: zones", zerr)
			return
		}
		have := make(map[string]bool, len(known))
		for _, id := range known {
			have[id] = true
		}
		for _, z := range zones {
			if !have[z] {
				writeCloudflareError(w, http.StatusBadRequest, "invalid_resource", "a zone is not in the hub account")
				return
			}
		}
	}
	all, err := t.PermissionGroups(r.Context())
	if err != nil {
		rt.tokenError(w, "api: cloudflare tokens: permission groups", err)
		return
	}
	groups, err := cloudflarehub.ResolveGroups(req.PermissionGroups, all)
	if errors.Is(err, cloudflarehub.ErrForbiddenGroup) {
		writeCloudflareError(w, http.StatusBadRequest, "forbidden_group", "token management groups cannot be minted")
		return
	}
	if err != nil {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_permission_group", "a permission group is not in Cloudflare's list")
		return
	}
	names := make([]string, 0, len(groups))
	for _, g := range groups {
		names = append(names, g.Name)
	}
	full := cloudflarehub.PrefixedName(name)
	exp := expires.Format(time.RFC3339)
	plan := cloudflarehub.MintPlan{Name: full, Groups: names, Resources: append([]string{}, req.Resources...), ExpiresAt: &exp}
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, cloudflareMintPlan{Plan: plan, Critical: true, StepUp: &cloudflareDNSStepUp{Required: true, Reason: cloudflareMintReason}})
		return
	}
	minted, err := t.Mint(r.Context(), full, groups, account, zones, &expires)
	if err != nil {
		if errors.Is(err, cloudflarehub.ErrInvalidResource) {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_resource", "the permission groups do not fit the resources")
			return
		}
		rt.auditCloudflareToken(r, "cloudflare.token.mint", map[string]any{"name": full, "resources": plan.Resources, "failed": true}, http.StatusBadGateway)
		rt.tokenError(w, "api: cloudflare tokens: mint", err)
		return
	}
	// The row names the token, never its value.
	rt.auditCloudflareToken(r, "cloudflare.token.mint", map[string]any{"id": minted.ID, "name": full, "resources": plan.Resources}, http.StatusCreated)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"token": map[string]string{"id": minted.ID, "value": minted.Value}})
}

func (rt *Router) handleRevokeCloudflareToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !cloudflareTokenIDRE.MatchString(id) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_token_id", "the token id is not valid")
		return
	}
	t, ok := rt.cloudflareTokensClient(w, r)
	if !ok {
		return
	}
	hubID, err := t.VerifyID(r.Context())
	if err != nil {
		rt.tokenError(w, "api: cloudflare tokens: verify hub token", err)
		return
	}
	if hubID == id {
		writeCloudflareError(w, http.StatusConflict, "hub_token_in_use", "this is the token Levelrail uses for Cloudflare, roll or replace it instead")
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareRevokeReason) {
		return
	}
	if err := t.Revoke(r.Context(), id); err != nil {
		rt.auditCloudflareToken(r, "cloudflare.token.revoke", map[string]any{"id": id, "failed": true}, http.StatusBadGateway)
		rt.tokenError(w, "api: cloudflare tokens: revoke", err)
		return
	}
	rt.auditCloudflareToken(r, "cloudflare.token.revoke", map[string]any{"id": id}, http.StatusOK)
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": id})
}

// auditCloudflareToken records the real status and the root ability; details never hold a token value.
func (rt *Router) auditCloudflareToken(r *http.Request, action string, detail map[string]any, status int) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	raw, _ := json.Marshal(detail)
	entry := store.AuditEntry{ID: id, ActorType: auditActorSystem, Ability: AbilityRoot, Method: r.Method, Path: r.URL.Path, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, Detail: string(raw)}
	if pt, pid, _, perr := rt.callerPrincipal(r); perr == nil {
		entry.ActorType, entry.ActorID = "session", pid
		if pt == store.PrincipalTypeToken {
			entry.ActorType = "token"
		}
		entry.ActorName = rt.auditActorName(r.Context(), entry.ActorType, pid, pid)
	}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil {
		rt.logger.Warn("api: save cloudflare token audit entry failed", slog.String("action", action))
	}
}

// fillHubTokenLifetime takes the expiry from the last token check when the token cannot read itself, so the lifetime bar still fills.
func (rt *Router) fillHubTokenLifetime(ctx context.Context, v *cloudflareHubTokenView) {
	if v.ExpiresAt != nil || rt.cloudflareHub == nil {
		return
	}
	if st, err := rt.cloudflareHub.Status(ctx); err == nil && st.Check != nil {
		v.ExpiresAt = tokenTime(st.Check.ExpiresAt)
	}
}
