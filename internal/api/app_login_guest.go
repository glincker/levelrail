package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/accesslog"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envGuestLinkMaxTTL        = "APP_GUEST_LINK_MAX_TTL"
	envGuestLinkMaxPerApp     = "APP_GUEST_LINK_MAX_PER_APP"
	envGuestLinkRatePerMinute = "APP_GUEST_LINK_RATE_PER_IP_PER_MINUTE"

	defaultGuestLinkMaxTTL        = 30 * 24 * time.Hour
	defaultGuestLinkMaxPerApp     = 25
	defaultGuestLinkRatePerMinute = 10
	maxGuestLinkLabelLen          = 80

	gateCookieGuest      = "gate_guest"
	gateReasonGuestLink  = "guest_link"
	gateReasonGuestLimit = "guest_link_rate_limited"
)

type guestLinkResource struct {
	ID         string     `json:"id"`
	App        string     `json:"app"`
	Label      string     `json:"label"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	// Status is "active", "expired" or "revoked".
	Status string `json:"status"`
}

type createGuestLinkRequest struct {
	Label string `json:"label"`
	// ExpiresIn is required: a Go duration or whole days ("24h", "7d").
	ExpiresIn string `json:"expires_in"`
}

type createGuestLinkResponse struct {
	guestLinkResource
	// URL carries the secret and is returned only once.
	URL string `json:"url"`
}

func toGuestLinkResource(l store.GuestLink, now time.Time) guestLinkResource {
	// ref: f04dbccc8d75
	r := guestLinkResource{
		ID: l.ID, App: l.App, Label: l.Label, CreatedBy: l.CreatedBy,
		CreatedAt: l.CreatedAt, ExpiresAt: l.ExpiresAt, Status: "active",
	}
	if !l.LastUsedAt.IsZero() {
		r.LastUsedAt = &l.LastUsedAt
	}
	switch {
	case !l.RevokedAt.IsZero():
		r.RevokedAt, r.Status = &l.RevokedAt, "revoked"
	case !now.Before(l.ExpiresAt):
		r.Status = "expired"
	}
	return r
}

func guestLinkMaxTTL() time.Duration {
	if d, err := parseAuthGateDuration(os.Getenv(envGuestLinkMaxTTL)); err == nil {
		return d
	}
	return defaultGuestLinkMaxTTL
}

// handleListGuestLinks handles GET .../guest-links. Secrets are never returned.
func (rt *Router) handleListGuestLinks(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loginGateApp(w, r)
	if !ok {
		return
	}
	links, err := rt.gate.ListGuestLinks(r.Context(), svc.Name)
	if err != nil {
		rt.internalError(w, "api: guest links: list failed", err, slog.String("name", svc.Name))
		return
	}
	out := make([]guestLinkResource, 0, len(links))
	now := time.Now()
	for _, l := range links {
		out = append(out, toGuestLinkResource(l, now))
	}
	writeJSON(w, http.StatusOK, out)
}

// guestLinkDomain is the first domain of app that the app's own sign-in protects.
func (rt *Router) guestLinkDomain(r *http.Request, app string, domains []string) (string, error) {
	for _, d := range domains {
		target, err := rt.resolveGateTarget(r.Context(), d)
		if err != nil {
			return "", err
		}
		if target.login != nil && target.login.App == app {
			return d, nil
		}
	}
	return "", nil
}

// handleCreateGuestLink handles POST .../guest-links.
func (rt *Router) handleCreateGuestLink(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loginGateApp(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	req, ok := decodeGuestLinkRequest(w, r)
	if !ok {
		return
	}
	state, err := rt.appLoginGateState(ctx, svc)
	if err != nil {
		rt.internalError(w, "api: guest links: read sign-in failed", err, slog.String("name", svc.Name))
		return
	}
	if !state.Enabled || state.InheritedFrom != "" || !state.BuiltinAvailable {
		writeError(w, http.StatusBadRequest, "turn on require sign-in for this app first, a guest link opens that sign-in")
		return
	}
	domain, err := rt.guestLinkDomain(r, svc.Name, state.Domains)
	if err != nil {
		rt.internalError(w, "api: guest links: domain lookup failed", err, slog.String("name", svc.Name))
		return
	}
	if domain == "" {
		writeError(w, http.StatusBadRequest, "no domain of this app uses its sign-in")
		return
	}
	rt.issueGuestLink(w, r, svc.Name, domain, req, false)
}

type guestLinkRequest struct {
	label string
	ttl   time.Duration
}

// decodeGuestLinkRequest reads and checks the body, writing the error response itself.
func decodeGuestLinkRequest(w http.ResponseWriter, r *http.Request) (guestLinkRequest, bool) {
	var req createGuestLinkRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return guestLinkRequest{}, false
	}
	label := strings.TrimSpace(req.Label)
	if label == "" || len(label) > maxGuestLinkLabelLen || strings.ContainsAny(label, gateRuleSubjectNotAllowed) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("label is required, up to %d characters", maxGuestLinkLabelLen))
		return guestLinkRequest{}, false
	}
	ttl, err := parseAuthGateDuration(req.ExpiresIn)
	if err != nil {
		writeError(w, http.StatusBadRequest, "expires_in is required, for example 24h or 7d")
		return guestLinkRequest{}, false
	}
	if maxTTL := guestLinkMaxTTL(); ttl > maxTTL {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("expires_in must be at most %s", maxTTL))
		return guestLinkRequest{}, false
	}
	return guestLinkRequest{label: label, ttl: ttl}, true
}

// issueGuestLink mints a link that opens domain for app and answers with its URL, once.
// applyIngress waits for the route to accept the link before the URL is handed out.
func (rt *Router) issueGuestLink(w http.ResponseWriter, r *http.Request, app, domain string, req guestLinkRequest, applyIngress bool) {
	ctx := r.Context()
	now := time.Now()
	links, err := rt.gate.ListGuestLinks(ctx, app)
	if err != nil {
		rt.internalError(w, "api: guest links: list failed", err, slog.String("name", app))
		return
	}
	live := 0
	for _, l := range links {
		if l.Live(now) {
			live++
		}
	}
	if limit := envPositiveInt(envGuestLinkMaxPerApp, defaultGuestLinkMaxPerApp); live >= limit {
		writeError(w, http.StatusConflict, fmt.Sprintf("this app already has %d active guest links, revoke one first", limit))
		return
	}
	token, hash, err := newGateSecretToken()
	if err != nil {
		rt.internalError(w, "api: guest links: mint token failed", err)
		return
	}
	idBytes := make([]byte, 8)
	if _, err := rand.Read(idBytes); err != nil {
		rt.internalError(w, "api: guest links: mint id failed", err)
		return
	}
	_, _, actor, _ := rt.currentActor(r)
	link := store.GuestLink{
		ID: "gl_" + hex.EncodeToString(idBytes), App: app, Label: req.label, TokenHash: hash,
		CreatedBy: actor, CreatedAt: now, ExpiresAt: now.Add(req.ttl),
	}
	err = rt.gate.CreateGuestLink(ctx, link)
	if errors.Is(err, store.ErrGuestLinkAppGone) {
		writeError(w, http.StatusConflict, "this app was removed meanwhile, so no guest link was made")
		return
	}
	if err != nil {
		rt.internalError(w, "api: guest links: save failed", err, slog.String("name", app))
		return
	}
	if applyIngress {
		rt.applyAccessChange(ctx, domain)
	}
	writeJSON(w, http.StatusCreated, createGuestLinkResponse{
		guestLinkResource: toGuestLinkResource(link, now),
		URL:               "https://" + domain + accesslog.GuestLinkPathPrefix + token,
	})
}

// handleRevokeGuestLink handles DELETE .../guest-links/{id}; its sessions end at once.
func (rt *Router) handleRevokeGuestLink(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loginGateApp(w, r)
	if !ok {
		return
	}
	err := rt.gate.RevokeGuestLink(r.Context(), svc.Name, r.PathValue("id"), time.Now())
	if errors.Is(err, store.ErrGuestLinkNotFound) {
		writeError(w, http.StatusNotFound, "guest link not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: guest links: revoke failed", err, slog.String("name", svc.Name))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// guestLinkToken reports whether uri is a guest link address, and its secret.
func guestLinkToken(uri string) (string, bool) {
	raw, _, _ := strings.Cut(uri, "?")
	// Cleaned like RedactSecretPath, so both agree on what is a guest link.
	return strings.CutPrefix(path.Clean(raw), accesslog.GuestLinkPathPrefix)
}

func (rt *Router) guestRateLimiter() *apiRateLimiter {
	rt.guestLimitOnce.Do(func() {
		rt.guestLimit = newAPIRateLimiter(envPositiveInt(envGuestLinkRatePerMinute, defaultGuestLinkRatePerMinute))
	})
	return rt.guestLimit
}

// guestExchange trades a guest link for a session on this host only. Every
// failure answers the same page, and the secret never reaches the app.
func (rt *Router) guestExchange(w http.ResponseWriter, r *http.Request, req gateRequest, g store.AppLoginGate, token string) {
	ctx := r.Context()
	w.Header().Set("Referrer-Policy", "no-referrer")
	deny := func(status int, reason, msg string) {
		rt.recordGateCoalesced(ctx, store.GateEvent{Domain: req.host, Decision: store.GateDecisionDenied, Reason: reason, IP: req.ip})
		rt.writeGatePage(w, status, gatePage{Title: "Guest link unavailable", Message: msg})
	}
	const gone = "This guest link is not valid. It may have expired, been revoked or reached its sign-in limit. Ask whoever invited you for a new one."
	if ok, retry := rt.guestRateLimiter().allow(req.ip); !ok {
		w.Header().Set("Retry-After", fmt.Sprintf("%d", int(retry.Seconds())+1))
		deny(http.StatusTooManyRequests, gateReasonGuestLimit, "Too many attempts. Wait a minute and try again.")
		return
	}
	if !validGateTokenShape(token) {
		deny(http.StatusForbidden, gateReasonTokenInvalid, gone)
		return
	}
	link, found, err := rt.gate.GetGuestLinkByToken(ctx, hashGateToken(token))
	if err != nil {
		rt.internalError(w, "api: guest link: lookup failed", err, slog.String("domain", req.host))
		return
	}
	now := time.Now()
	if !found || link.App != g.App || !link.Live(now) {
		deny(http.StatusForbidden, gateReasonTokenInvalid, gone)
		return
	}
	session, hash, err := newGateSecretToken()
	if err != nil {
		rt.internalError(w, "api: guest link: mint session failed", err)
		return
	}
	expires := now.Add(rt.effectiveGateSettings().SessionTTL)
	if link.ExpiresAt.Before(expires) {
		expires = link.ExpiresAt
	}
	created, err := rt.gate.CreateGuestSession(ctx, store.GuestSession{TokenHash: hash, LinkID: link.ID, Domain: req.host, ExpiresAt: expires}, now,
		rt.runtimeSettings.Int(ctx, runtimesettings.KeyGuestLinkMaxSessions))
	if err != nil {
		rt.internalError(w, "api: guest link: save session failed", err, slog.String("domain", req.host))
		return
	}
	if !created {
		deny(http.StatusForbidden, gateReasonTokenInvalid, gone)
		return
	}
	rt.recordGateEvent(ctx, store.GateEvent{Domain: req.host, UserEmail: "guest: " + link.Label, Decision: store.GateDecisionTokenExchange, Reason: gateReasonGuestLink, IP: req.ip})
	setGateCookie(w, gateCookieGuest, session, req.https, expires.Sub(now))
	w.Header().Set("Location", "/")
	w.WriteHeader(http.StatusFound)
}

// guestAllow answers the check for a live guest session on the app that g gates.
func (rt *Router) guestAllow(w http.ResponseWriter, r *http.Request, req gateRequest, g store.AppLoginGate) bool {
	c, err := r.Cookie(gateCookieName(gateCookieGuest, req.https))
	if err != nil || !validGateTokenShape(c.Value) {
		return false
	}
	s, link, found, err := rt.gate.GetGuestSession(r.Context(), hashGateToken(c.Value))
	if err != nil {
		rt.logger.Warn("api: guest link: session lookup failed", slog.String("domain", req.host), slog.String("error", err.Error()))
		return false
	}
	now := time.Now()
	if !found || s.Domain != req.host || link.App != g.App || !link.Live(now) || !now.Before(s.ExpiresAt) {
		setGateCookie(w, gateCookieGuest, "", req.https, 0)
		return false
	}
	rt.recordGateCoalesced(r.Context(), store.GateEvent{Domain: req.host, UserEmail: "guest: " + link.Label, Decision: store.GateDecisionAllowed, Reason: gateReasonGuestLink, IP: req.ip})
	w.WriteHeader(http.StatusOK)
	return true
}
