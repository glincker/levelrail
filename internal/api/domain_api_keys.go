package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/appkeys"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// DomainAPIKeyStore keeps the API key gate of a domain, its keys and their usage.
type DomainAPIKeyStore interface {
	appkeys.UsageStore
	GetDomainKeyGate(ctx context.Context, domain string) (store.DomainKeyGate, bool, error)
	SetDomainKeyGate(ctx context.Context, g store.DomainKeyGate) error
	DeleteDomainKeyGate(ctx context.Context, domain string) error
	ListDomainKeyGates(ctx context.Context) ([]store.DomainKeyGate, error)
	CreateDomainAPIKey(ctx context.Context, k store.DomainAPIKey, maxLive int) error
	GetDomainAPIKey(ctx context.Context, domain, id string) (*store.DomainAPIKey, error)
	FindDomainAPIKey(ctx context.Context, domain, keyHash string) (*store.DomainAPIKey, error)
	ListDomainAPIKeys(ctx context.Context, domain string) ([]store.DomainAPIKey, error)
	RevokeDomainAPIKey(ctx context.Context, domain, id string, now time.Time) error
	RotateDomainAPIKey(ctx context.Context, oldID string, next store.DomainAPIKey, graceUntil *time.Time, now time.Time) error
	ListDomainAPIKeyUsage(ctx context.Context, keyID, sinceDay string) ([]store.DomainAPIKeyUsage, error)
}

const (
	proxyCodeKeyGate = "key_gate_enabled"

	keyGateUpstreamTLSMessage = "a domain on this server requires API keys, which cannot be accepted when TLS ends at a proxy in front of it; turn that requirement off first"

	maxDomainAPIKeyBody   = 4 << 10
	maxDomainAPIKeyName   = 64
	maxDomainAPIKeyRPM    = 100000
	maxDomainAPIKeyQuota  = 1_000_000_000
	defaultUsageDays      = 30
	auditActionAppKeyRoll = "domain.api_key.rotate" //nolint:gosec // action name, not a credential

	keyGateConfirmMessage = "This domain has no API keys yet, so every request to it will be refused until you create one. Browser preflight requests and health checks without a key are refused too."
)

type domainKeyGateResource struct {
	Domain     string `json:"domain"`
	Enabled    bool   `json:"enabled"`
	HeaderName string `json:"header_name"`
	ActiveKeys int    `json:"active_keys"`
	Pending    bool   `json:"pending,omitempty"`
}

type setDomainKeyGateRequest struct {
	Enabled    bool   `json:"enabled"`
	HeaderName string `json:"header_name"`
	Confirm    bool   `json:"confirm"`
}

type domainAPIKeyResource struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"key_prefix"`
	Status     string     `json:"status"`
	RPM        int        `json:"rpm"`
	DailyQuota int        `json:"daily_quota"`
	ReplacedBy string     `json:"replaced_by,omitempty"`
	CreatedBy  string     `json:"created_by,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

type createdDomainAPIKeyResource struct {
	domainAPIKeyResource
	APIKey string `json:"api_key"`
}

type createDomainAPIKeyRequest struct {
	Name       string     `json:"name"`
	RPM        int        `json:"rpm"`
	DailyQuota int        `json:"daily_quota"`
	ExpiresAt  *time.Time `json:"expires_at"`
}

type rotateDomainAPIKeyRequest struct {
	GraceHours *int `json:"grace_hours"`
}

type domainAPIKeyUsageResource struct {
	Day     string `json:"day"`
	Allowed int64  `json:"allowed"`
	Limited int64  `json:"limited"`
}

func toDomainAPIKeyResource(k store.DomainAPIKey, now time.Time) domainAPIKeyResource {
	status := "active"
	switch {
	case k.RevokedAt != nil && !now.Before(*k.RevokedAt):
		status = "revoked"
	case !appkeys.Usable(k, now):
		status = "expired"
	case k.ReplacedBy != "":
		status = "rotating"
	}
	return domainAPIKeyResource{
		ID: k.ID, Name: k.Name, KeyPrefix: k.KeyPrefix, Status: status, RPM: k.RPM, DailyQuota: k.DailyQuota,
		ReplacedBy: k.ReplacedBy, CreatedBy: k.CreatedBy, CreatedAt: k.CreatedAt, ExpiresAt: k.ExpiresAt,
		RevokedAt: k.RevokedAt, LastUsedAt: k.LastUsedAt,
	}
}

func (rt *Router) writeDomainKeyGate(w http.ResponseWriter, r *http.Request, domain string, pending bool) {
	g, found, err := rt.appKeys.GetDomainKeyGate(r.Context(), domain)
	if err != nil {
		rt.internalError(w, "api: get domain key gate failed", err, slog.String("domain", domain))
		return
	}
	if !found {
		g.HeaderName = appkeys.DefaultHeader
	}
	active, err := rt.activeDomainAPIKeys(r.Context(), domain)
	if err != nil {
		rt.internalError(w, "api: list domain api keys failed", err, slog.String("domain", domain))
		return
	}
	writeJSON(w, http.StatusOK, domainKeyGateResource{Domain: domain, Enabled: g.Enabled, HeaderName: g.HeaderName, ActiveKeys: active, Pending: pending})
}

func (rt *Router) activeDomainAPIKeys(ctx context.Context, domain string) (int, error) {
	keys, err := rt.appKeys.ListDomainAPIKeys(ctx, domain)
	if err != nil {
		return 0, err
	}
	n, now := 0, time.Now()
	for _, k := range keys {
		if appkeys.Usable(k, now) {
			n++
		}
	}
	return n, nil
}

// anyKeyGateEnabled reports whether some domain requires an API key, which needs TLS to end here.
func (rt *Router) anyKeyGateEnabled(ctx context.Context) (bool, error) {
	if rt.appKeys == nil {
		return false, nil
	}
	gates, err := rt.appKeys.ListDomainKeyGates(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(gates, func(g store.DomainKeyGate) bool { return g.Enabled }), nil
}

// handleGetDomainKeyGate handles GET .../domains/{domain}/key-gate.
func (rt *Router) handleGetDomainKeyGate(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	rt.writeDomainKeyGate(w, r, domain, false)
}

// handleSetDomainKeyGate handles PUT .../domains/{domain}/key-gate.
func (rt *Router) handleSetDomainKeyGate(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[setDomainKeyGateRequest](w, r, maxDomainAPIKeyBody)
	if !ok {
		return
	}
	header, err := appkeys.HeaderName(req.HeaderName)
	if err != nil {
		writeError(w, http.StatusBadRequest, "header_name may use letters, digits and dashes, and cannot be a header the server or the browser already uses")
		return
	}
	if strings.HasPrefix(domain, "*.") {
		writeError(w, http.StatusBadRequest, "API keys can be required on an exact domain, not a wildcard")
		return
	}
	ctx := r.Context()
	if req.Enabled {
		gate, found, err := rt.domainAuthGate.GetDomainAuthGate(ctx, domain)
		if err != nil {
			rt.internalError(w, "api: get domain auth gate failed", err, slog.String("domain", domain))
			return
		}
		if found && gate.Enabled && slices.ContainsFunc(gate.CopyHeaders, func(h string) bool { return strings.EqualFold(h, header) }) {
			writeError(w, http.StatusConflict, "the sign-in gate on this domain already sets that header")
			return
		}
		settings, err := rt.ingressSettings.GetIngressSettings(ctx)
		if err != nil {
			rt.internalError(w, "api: get ingress settings failed", err)
			return
		}
		if settings.TLSTerminatedUpstream {
			writeError(w, http.StatusConflict, "TLS ends at a proxy in front of this server, so keys cannot be accepted over HTTPS here; check them on that proxy")
			return
		}
		active, err := rt.activeDomainAPIKeys(ctx, domain)
		if err != nil {
			rt.internalError(w, "api: list domain api keys failed", err, slog.String("domain", domain))
			return
		}
		if active == 0 && !req.Confirm {
			writeCodedError(w, http.StatusConflict, "confirm_required", keyGateConfirmMessage)
			return
		}
	}
	if err := rt.appKeys.SetDomainKeyGate(ctx, store.DomainKeyGate{Domain: domain, Enabled: req.Enabled, HeaderName: header, UpdatedAt: time.Now()}); err != nil {
		rt.internalError(w, "api: set domain key gate failed", err, slog.String("domain", domain))
		return
	}
	setAuditDetail(w, map[string]string{"enabled": strconv.FormatBool(req.Enabled), "header_name": header})
	rt.writeDomainKeyGate(w, r, domain, rt.applyAccessChange(ctx, domain) != "live")
}

// handleClearDomainKeyGate handles DELETE .../domains/{domain}/key-gate. Keys stay.
func (rt *Router) handleClearDomainKeyGate(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	if err := rt.appKeys.DeleteDomainKeyGate(r.Context(), domain); err != nil {
		rt.internalError(w, "api: clear domain key gate failed", err, slog.String("domain", domain))
		return
	}
	setAuditDetail(w, map[string]string{"enabled": "false"})
	rt.writeDomainKeyGate(w, r, domain, rt.applyAccessChange(r.Context(), domain) != "live")
}

// handleListDomainAPIKeys handles GET .../domains/{domain}/api-keys. Only the prefix is returned.
func (rt *Router) handleListDomainAPIKeys(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	keys, err := rt.appKeys.ListDomainAPIKeys(r.Context(), domain)
	if err != nil {
		rt.internalError(w, "api: list domain api keys failed", err, slog.String("domain", domain))
		return
	}
	now := time.Now()
	out := make([]domainAPIKeyResource, len(keys))
	for i, k := range keys {
		out[i] = toDomainAPIKeyResource(k, now)
	}
	writeJSON(w, http.StatusOK, out)
}

func validDomainAPIKeyName(name string) bool {
	if name == "" || len(name) > maxDomainAPIKeyName {
		return false
	}
	for _, c := range name {
		if c < ' ' || c > '~' {
			return false
		}
	}
	return true
}

func setDomainAPIKeyAudit(w http.ResponseWriter, k store.DomainAPIKey) {
	setAuditDetail(w, map[string]string{"key_id": k.ID, "name": k.Name, "key_prefix": k.KeyPrefix})
}

func writeCreatedDomainAPIKey(w http.ResponseWriter, status int, k store.DomainAPIKey, plaintext string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, createdDomainAPIKeyResource{domainAPIKeyResource: toDomainAPIKeyResource(k, time.Now()), APIKey: plaintext})
}

// handleCreateDomainAPIKey handles POST .../domains/{domain}/api-keys, returning the key once.
func (rt *Router) handleCreateDomainAPIKey(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[createDomainAPIKeyRequest](w, r, maxDomainAPIKeyBody)
	if !ok {
		return
	}
	ctx, now := r.Context(), time.Now()
	name := strings.TrimSpace(req.Name)
	switch {
	case !validDomainAPIKeyName(name):
		writeError(w, http.StatusBadRequest, "name must be 1 to 64 printable ASCII characters")
		return
	case req.RPM < 0 || req.RPM > maxDomainAPIKeyRPM || req.DailyQuota < 0 || req.DailyQuota > maxDomainAPIKeyQuota:
		writeError(w, http.StatusBadRequest, "rpm or daily_quota is out of range")
		return
	case req.ExpiresAt != nil && !req.ExpiresAt.After(now):
		writeError(w, http.StatusBadRequest, "expires_at must be in the future")
		return
	}
	if req.RPM == 0 {
		req.RPM = rt.runtimeSettings.Int(ctx, runtimesettings.KeyAppKeysDefaultRPM)
	}
	secret, err := appkeys.NewSecret()
	if err != nil {
		rt.internalError(w, "api: create domain api key failed", err)
		return
	}
	k := store.DomainAPIKey{
		ID: secret.ID, Domain: domain, Name: name, KeyHash: secret.Hash, KeyPrefix: secret.Prefix,
		RPM: req.RPM, DailyQuota: req.DailyQuota, CreatedBy: rt.eventActor(r), CreatedAt: now, ExpiresAt: req.ExpiresAt,
	}
	err = rt.appKeys.CreateDomainAPIKey(ctx, k, rt.runtimeSettings.Int(ctx, runtimesettings.KeyAppKeysMaxPerDomain))
	if errors.Is(err, store.ErrDomainAPIKeyLimit) {
		writeError(w, http.StatusConflict, "this domain already has the most keys allowed; revoke one first")
		return
	}
	if err != nil {
		rt.internalError(w, "api: create domain api key failed", err, slog.String("domain", domain))
		return
	}
	setDomainAPIKeyAudit(w, k)
	writeCreatedDomainAPIKey(w, http.StatusCreated, k, secret.Plaintext)
}

func (rt *Router) writeDomainAPIKeyError(w http.ResponseWriter, msg string, err error) {
	if errors.Is(err, store.ErrDomainAPIKeyNotFound) {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	rt.internalError(w, msg, err)
}

// handleRevokeDomainAPIKey handles DELETE .../domains/{domain}/api-keys/{id}.
func (rt *Router) handleRevokeDomainAPIKey(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := rt.appKeys.RevokeDomainAPIKey(r.Context(), domain, id, time.Now()); err != nil {
		rt.writeDomainAPIKeyError(w, "api: revoke domain api key failed", err)
		return
	}
	setAuditDetail(w, map[string]string{"key_id": id})
	w.WriteHeader(http.StatusNoContent)
}

// handleRotateDomainAPIKey handles POST .../domains/{domain}/api-keys/{id}/rotate.
func (rt *Router) handleRotateDomainAPIKey(w http.ResponseWriter, r *http.Request) {
	plain := w
	w, auditDone := rt.auditRotationScope(w, r, auditActionAppKeyRoll, r.PathValue("domain")+"/"+r.PathValue("id"))
	defer auditDone()
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	req, ok := decodeJSON[rotateDomainAPIKeyRequest](w, r, maxDomainAPIKeyBody, decodeAllowEmpty())
	if !ok {
		return
	}
	ctx, now := r.Context(), time.Now()
	hours := rt.runtimeSettings.Int(ctx, runtimesettings.KeyAppKeysRotateGraceHours)
	if req.GraceHours != nil {
		if *req.GraceHours < 0 || *req.GraceHours > 720 {
			writeError(w, http.StatusBadRequest, "grace_hours must be between 0 and 720")
			return
		}
		hours = *req.GraceHours
	}
	old, err := rt.appKeys.GetDomainAPIKey(ctx, domain, r.PathValue("id"))
	if err != nil {
		rt.writeDomainAPIKeyError(w, "api: rotate domain api key failed", err)
		return
	}
	if !appkeys.Usable(*old, now) || old.ReplacedBy != "" {
		writeError(w, http.StatusConflict, "only a working key that was not rotated yet can be rotated")
		return
	}
	secret, err := appkeys.NewSecret()
	if err != nil {
		rt.internalError(w, "api: rotate domain api key failed", err)
		return
	}
	next := store.DomainAPIKey{
		ID: secret.ID, Domain: domain, Name: old.Name, KeyHash: secret.Hash, KeyPrefix: secret.Prefix,
		RPM: old.RPM, DailyQuota: old.DailyQuota, CreatedBy: rt.eventActor(r), CreatedAt: now, ExpiresAt: old.ExpiresAt,
	}
	var grace *time.Time
	if hours > 0 {
		until := now.Add(time.Duration(hours) * time.Hour)
		grace = &until
	}
	if err := rt.appKeys.RotateDomainAPIKey(ctx, old.ID, next, grace, now); err != nil {
		rt.writeDomainAPIKeyError(w, "api: rotate domain api key failed", err)
		return
	}
	setDomainAPIKeyAudit(plain, next)
	writeCreatedDomainAPIKey(w, http.StatusOK, next, secret.Plaintext)
}

// handleDomainAPIKeyUsage handles GET .../domains/{domain}/api-keys/{id}/usage?days=30.
func (rt *Router) handleDomainAPIKeyUsage(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	days := defaultUsageDays
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 3650 {
			writeError(w, http.StatusBadRequest, "days must be between 1 and 3650")
			return
		}
		days = n
	}
	k, err := rt.appKeys.GetDomainAPIKey(r.Context(), domain, r.PathValue("id"))
	if err != nil {
		rt.writeDomainAPIKeyError(w, "api: domain api key usage failed", err)
		return
	}
	rows, err := rt.appKeys.ListDomainAPIKeyUsage(r.Context(), k.ID, appkeys.Day(time.Now().AddDate(0, 0, 1-days)))
	if err != nil {
		rt.internalError(w, "api: domain api key usage failed", err)
		return
	}
	out := make([]domainAPIKeyUsageResource, len(rows))
	for i, u := range rows {
		out[i] = domainAPIKeyUsageResource{Day: u.Day, Allowed: u.Allowed, Limited: u.Limited}
	}
	writeJSON(w, http.StatusOK, out)
}
