package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/accesspolicy"
	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

type gateLoginRequired struct {
	Error    string `json:"error"`
	LoginURL string `json:"login_url,omitempty"`
}

// handleGateCheck handles GET /api/v1/gate/check, the built-in provider's
// forward auth endpoint. Only this process's ingress can call it: a
// request without the gate secret gets a plain 404.
func (rt *Router) handleGateCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !rt.gateRequestAuthentic(r) {
		http.NotFound(w, r)
		return
	}
	req, err := parseGateRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid gate request")
		return
	}
	if r.Header.Get(ingress.GateHeaderMode) == ingress.GateModePreviewGuest {
		rt.previewGuestCheck(w, r, req)
		return
	}
	if r.Header.Get(ingress.GateHeaderMode) == ingress.GateModeAppKey {
		rt.appKeyCheck(w, r, req)
		return
	}
	ctx := r.Context()
	protected, err := rt.resolveGateTarget(ctx, req.host)
	if err != nil {
		rt.internalError(w, "api: gate check: domain lookup failed", err, slog.String("domain", req.host))
		return
	}
	if !protected.builtin {
		rt.gateRefuse(w, r, req, nil, gateReasonNotBuiltin)
		return
	}
	if !req.https && !rt.effectiveGateSettings().AllowHTTP {
		rt.gateRefuse(w, r, req, nil, gateReasonHTTPSRequired)
		return
	}
	if protected.login != nil {
		if token, ok := guestLinkToken(req.uri); ok {
			rt.guestExchange(w, r, req, *protected.login, token)
			return
		}
		if rt.guestAllow(w, r, req, *protected.login) {
			return
		}
	}
	if req.token != "" {
		rt.gateExchange(w, r, req)
		return
	}
	reason := gateReasonNoSession
	if c, err := r.Cookie(gateCookieName(gateCookieSession, req.https)); err == nil && c.Value != "" {
		user, parentID, why, err := rt.gateSessionUser(r, req, c.Value)
		if err != nil {
			rt.internalError(w, "api: gate check: session lookup failed", err, slog.String("domain", req.host))
			return
		}
		if user != nil {
			rt.gateAuthorizeAndAllow(w, r, req, user, parentID)
			return
		}
		reason = why
		setGateCookie(w, gateCookieSession, "", req.https, 0)
	}
	rt.gateLoginRedirect(w, r, req, reason)
}

// gateSessionUser resolves a gate session cookie to its user and parent dashboard session. A nil
// user with a reason means the cookie is no longer good; revocations are logged here.
func (rt *Router) gateSessionUser(r *http.Request, req gateRequest, token string) (user *store.User, parentID, reason string, err error) {
	if !validGateTokenShape(token) {
		return nil, "", gateReasonNoSession, nil
	}
	ctx := r.Context()
	s, found, err := rt.gate.GetGateSession(ctx, hashGateToken(token))
	if err != nil || !found {
		return nil, "", gateReasonNoSession, err
	}
	switch {
	case s.Domain != req.host:
		reason = gateReasonWrongHost
	case s.Revoked:
		reason = gateReasonSessionRevoked
	case time.Now().After(s.ExpiresAt):
		reason = gateReasonSessionExpired
	}
	if reason == "" {
		live, err := rt.gateParentLive(ctx, s.UserID, s.ParentSessionID)
		if err != nil {
			return nil, "", "", err
		}
		if !live {
			reason = gateReasonSignedOut
		}
	}
	if reason == "" {
		user, err = rt.gate.GetUserByID(ctx, s.UserID)
		if errors.Is(err, store.ErrUserNotFound) {
			reason, err = gateReasonUserRemoved, nil
		}
		if err != nil {
			return nil, "", "", err
		}
	}
	if reason != "" {
		rt.recordGateEvent(ctx, store.GateEvent{Domain: req.host, UserID: s.UserID, Decision: store.GateDecisionSessionRevoked, Reason: reason, IP: req.ip})
		return nil, "", reason, nil
	}
	return user, s.ParentSessionID, "", nil
}

// gateParentLive reports whether the dashboard session behind an app sign-in is still good, live idle
// and lifetime limits included. An error means unknown, and callers refuse.
func (rt *Router) gateParentLive(ctx context.Context, userID, sessionID string) (bool, error) {
	live, err := rt.gate.DashboardSessionLive(ctx, sessionID)
	if err != nil || !live || rt.accessPolicy == nil {
		return live, err
	}
	v, err := rt.sessionLimitVerdict(ctx, userID, sessionID)
	if err != nil {
		return false, fmt.Errorf("api: session limits: %w", err)
	}
	if v == accesspolicy.Allowed {
		return true, nil
	}
	// Ended here as a dashboard request would, so the sign-in redirect asks for a new sign-in.
	if _, err := rt.libSessions.RevokeUserSession(context.WithoutCancel(ctx), userID, sessionID); err != nil {
		rt.logger.Warn("api: end session past its limits failed", slog.String("user_id", userID), slog.String("error", err.Error()))
	}
	return false, nil
}

func (rt *Router) gateAuthorizeAndAllow(w http.ResponseWriter, r *http.Request, req gateRequest, user *store.User, parentID string) {
	allowed, reason, err := rt.authorizeGateUser(r.Context(), req.host, user)
	if err != nil {
		rt.internalError(w, "api: gate check: authorize failed", err, slog.String("domain", req.host))
		return
	}
	if !allowed {
		rt.gateRefuse(w, r, req, user, reason)
		return
	}
	// Work inside the app counts as use of the dashboard session; the maximum lifetime never moves.
	if rt.accessPolicy != nil {
		rt.touchSession(r.Context(), user.ID, parentID, time.Now())
	}
	rt.recordGateCoalesced(r.Context(), store.GateEvent{Domain: req.host, UserID: user.ID, UserEmail: user.Email, Decision: store.GateDecisionAllowed, Reason: reason, IP: req.ip})
	w.Header().Set("X-User", user.Email)
	w.Header().Set("X-Email", user.Email)
	w.Header().Set("X-Name", user.DisplayName)
	w.WriteHeader(http.StatusOK)
}

// gateRefuse answers 403 without a redirect, so a denied user never loops
// between the app and the dashboard.
func (rt *Router) gateRefuse(w http.ResponseWriter, r *http.Request, req gateRequest, user *store.User, reason string) {
	e := store.GateEvent{Domain: req.host, Decision: store.GateDecisionDenied, Reason: reason, IP: req.ip}
	if user != nil {
		e.UserID, e.UserEmail = user.ID, user.Email
	}
	rt.recordGateCoalesced(r.Context(), e)
	if req.xhr {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusForbidden, gateLoginRequired{Error: "access denied"})
		return
	}
	msg := fmt.Sprintf("You do not have access to %s. Ask an administrator to add you.", req.host)
	if user != nil {
		msg = fmt.Sprintf("You are signed in as %s, but you do not have access to %s. Ask an administrator to add you.", user.Email, req.host)
	}
	if reason == gateReasonHTTPSRequired {
		msg = fmt.Sprintf("Sign-in for %s needs HTTPS.", req.host)
	}
	rt.writeGatePage(w, http.StatusForbidden, gatePage{Title: "Access denied", Message: msg})
}

// gateOrigins returns the dashboard origin and the gated app's own, both with
// the port browsers use: the configured public one, else the one this request
// came in on, since one ingress serves both hosts.
func (rt *Router) gateOrigins(ctx context.Context, req gateRequest) (dashboard, app string, err error) {
	dashboard, source, err := rt.controlPlaneBase(ctx)
	if err != nil {
		return "", "", err
	}
	if !req.https {
		return dashboard, "http://" + strings.ToLower(req.authority), nil
	}
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return "", "", fmt.Errorf("api: get ingress settings: %w", err)
	}
	port := settings.PublicLinkPort()
	if _, p, splitErr := net.SplitHostPort(req.authority); port == 0 && splitErr == nil {
		port, _ = strconv.Atoi(p) // parseGateRequest already checked it
	}
	if source == webhookSourcePrimary {
		dashboard = httpsURL(settings.PrimaryDomain, port)
	}
	return dashboard, httpsURL(req.host, port), nil
}

func (rt *Router) gateLoginRedirect(w http.ResponseWriter, r *http.Request, req gateRequest, reason string) {
	ctx := r.Context()
	rt.recordGateCoalesced(ctx, store.GateEvent{Domain: req.host, Decision: store.GateDecisionLoginRedirect, Reason: reason, IP: req.ip})
	base, origin, err := rt.gateOrigins(ctx, req)
	if err != nil {
		rt.logger.Warn("api: gate check: no dashboard address for sign-in", slog.String("domain", req.host), slog.String("error", err.Error()))
		if req.xhr {
			writeJSON(w, http.StatusServiceUnavailable, gateLoginRequired{Error: "sign-in is not available"})
			return
		}
		rt.writeGatePage(w, http.StatusServiceUnavailable, gatePage{Title: "Sign-in unavailable", Message: "Sign-in is not set up for this site yet. Ask an administrator to set the platform's primary domain."})
		return
	}
	state, _, err := newGateSecretToken()
	if err != nil {
		rt.internalError(w, "api: gate check: mint state failed", err)
		return
	}
	rd := origin + req.uri
	loginURL := base + "/gate/login?" + url.Values{"rd": {rd}, "state": {state}}.Encode()
	setGateCookie(w, gateCookieState, state, req.https, gateStateMaxAge)
	if req.xhr {
		writeJSON(w, http.StatusUnauthorized, gateLoginRequired{Error: "sign in required", LoginURL: loginURL})
		return
	}
	w.Header().Set("Location", loginURL)
	w.WriteHeader(http.StatusFound)
}

// gateExchange trades a single-use handoff token for a host-bound gate
// session, then redirects to the same URL without the token.
func (rt *Router) gateExchange(w http.ResponseWriter, r *http.Request, req gateRequest) {
	ctx := r.Context()
	fail := func(reason string, userID string) {
		rt.recordGateEvent(ctx, store.GateEvent{Domain: req.host, UserID: userID, Decision: store.GateDecisionDenied, Reason: reason, IP: req.ip})
		setGateCookie(w, gateCookieState, "", req.https, 0)
		rt.writeGatePage(w, http.StatusForbidden, gatePage{
			Title: "Sign-in could not be completed", Message: "The sign-in link was already used, expired, or was opened in a different browser.",
			Link: req.uri, LinkLabel: "Try again",
		})
	}
	if !validGateTokenShape(req.token) {
		fail(gateReasonTokenInvalid, "")
		return
	}
	t, found, err := rt.gate.ConsumeGateToken(ctx, hashGateToken(req.token))
	if err != nil {
		rt.internalError(w, "api: gate exchange: consume token failed", err, slog.String("domain", req.host))
		return
	}
	switch {
	case !found:
		fail(gateReasonTokenInvalid, "")
		return
	case time.Now().After(t.ExpiresAt):
		fail(gateReasonTokenExpired, t.UserID)
		return
	case t.Domain != req.host:
		fail(gateReasonWrongHost, t.UserID)
		return
	}
	sc, err := r.Cookie(gateCookieName(gateCookieState, req.https))
	if err != nil || subtle.ConstantTimeCompare([]byte(hashGateToken(sc.Value)), []byte(t.StateHash)) != 1 {
		fail(gateReasonStateMismatch, t.UserID)
		return
	}
	live, err := rt.gateParentLive(ctx, t.UserID, t.ParentSessionID)
	if err != nil {
		rt.internalError(w, "api: gate exchange: dashboard session check failed", err)
		return
	}
	if !live {
		fail(gateReasonSignedOut, t.UserID)
		return
	}
	user, err := rt.gate.GetUserByID(ctx, t.UserID)
	if errors.Is(err, store.ErrUserNotFound) {
		fail(gateReasonUserRemoved, t.UserID)
		return
	}
	if err != nil {
		rt.internalError(w, "api: gate exchange: load user failed", err)
		return
	}
	allowed, reason, err := rt.authorizeGateUser(ctx, req.host, user)
	if err != nil {
		rt.internalError(w, "api: gate exchange: authorize failed", err)
		return
	}
	if !allowed {
		setGateCookie(w, gateCookieState, "", req.https, 0)
		rt.gateRefuse(w, r, req, user, reason)
		return
	}
	token, hash, err := newGateSecretToken()
	if err != nil {
		rt.internalError(w, "api: gate exchange: mint session failed", err)
		return
	}
	ttl := rt.effectiveGateSettings().SessionTTL
	if err := rt.gate.CreateGateSession(ctx, store.GateSession{TokenHash: hash, Domain: req.host, UserID: user.ID, ParentSessionID: t.ParentSessionID, ExpiresAt: time.Now().Add(ttl)}); err != nil {
		rt.internalError(w, "api: gate exchange: save session failed", err)
		return
	}
	rt.recordGateEvent(ctx, store.GateEvent{Domain: req.host, UserID: user.ID, UserEmail: user.Email, Decision: store.GateDecisionTokenExchange, Reason: reason, IP: req.ip})
	setGateCookie(w, gateCookieSession, token, req.https, ttl)
	setGateCookie(w, gateCookieState, "", req.https, 0)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Location", req.uri)
	w.WriteHeader(http.StatusFound)
}

// dashboardSessionInfo resolves the dashboard sign-in on r. It fails closed
// on a session still waiting for its second factor.
func (rt *Router) dashboardSessionInfo(r *http.Request) (authengine.SessionInfo, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" || rt.sessions == nil || rt.sessions.lib == nil {
		return authengine.SessionInfo{}, false
	}
	info, ok := rt.sessions.lib.Lookup(r.Context(), c.Value)
	if !ok || info.LegacyUserID == "" || info.SessionID == "" {
		return authengine.SessionInfo{}, false
	}
	return info, true
}

// handleGateLogin handles GET /gate/login on the dashboard host: a signed
// in, authorized user is sent back to the gated app with a handoff token.
func (rt *Router) handleGateLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if rt.gate == nil || rt.gateSecret == "" {
		rt.writeGatePage(w, http.StatusServiceUnavailable, gatePage{Title: "Sign-in unavailable", Message: "App sign-in is not enabled on this server."})
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	state := q.Get("state")
	target, host, err := rt.validateGateRedirect(ctx, q.Get("rd"))
	if err == nil && !validGateTokenShape(state) {
		err = errGateBadRedirect
	}
	if errors.Is(err, errGateBadRedirect) {
		rt.writeGatePage(w, http.StatusBadRequest, gatePage{Title: "Invalid sign-in link", Message: "This sign-in link does not point to an app protected by this server."})
		return
	}
	if err != nil {
		rt.internalError(w, "api: gate login: validate redirect failed", err)
		return
	}
	info, ok := rt.dashboardSessionInfo(r)
	if !ok {
		back := "/gate/login?" + url.Values{"rd": {q.Get("rd")}, "state": {state}}.Encode()
		w.Header().Set("Location", "/login?"+url.Values{"redirect": {back}}.Encode())
		w.WriteHeader(http.StatusFound)
		return
	}
	user, err := rt.gate.GetUserByID(ctx, info.LegacyUserID)
	if err != nil {
		rt.internalError(w, "api: gate login: load user failed", err)
		return
	}
	allowed, reason, err := rt.authorizeGateUser(ctx, host, user)
	if err != nil {
		rt.internalError(w, "api: gate login: authorize failed", err)
		return
	}
	ip := clientIP(r)
	if !allowed {
		rt.recordGateEvent(ctx, store.GateEvent{Domain: host, UserID: user.ID, UserEmail: user.Email, Decision: store.GateDecisionDenied, Reason: reason, IP: ip})
		rt.writeGatePage(w, http.StatusForbidden, gatePage{Title: "Access denied", Message: fmt.Sprintf("You are signed in as %s, but you do not have access to %s. Ask an administrator to add you.", user.Email, host)})
		return
	}
	token, hash, err := newGateSecretToken()
	if err != nil {
		rt.internalError(w, "api: gate login: mint token failed", err)
		return
	}
	if err := rt.gate.CreateGateToken(ctx, store.GateToken{
		TokenHash: hash, Domain: host, UserID: user.ID, ParentSessionID: info.SessionID,
		StateHash: hashGateToken(state), ExpiresAt: time.Now().Add(rt.effectiveGateSettings().TokenTTL),
	}); err != nil {
		rt.internalError(w, "api: gate login: save token failed", err)
		return
	}
	rt.recordGateEvent(ctx, store.GateEvent{Domain: host, UserID: user.ID, UserEmail: user.Email, Decision: store.GateDecisionTokenIssued, Reason: reason, IP: ip})
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	w.Header().Set("Location", target+sep+gateTokenParam+"="+token)
	w.WriteHeader(http.StatusFound)
}
