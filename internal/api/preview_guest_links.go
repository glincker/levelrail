package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// previewFromPath loads the {name} app's preview {number}, writing the error response itself.
func (rt *Router) previewFromPath(w http.ResponseWriter, r *http.Request) (*store.PreviewEnvironment, bool) {
	name := r.PathValue("name")
	number, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "pr number must be an integer")
		return nil, false
	}
	p, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(r.Context(), name, number)
	if errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		writeError(w, http.StatusNotFound, "no preview environment found for this pull request")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: load preview failed", err, slog.String("name", name), slog.Int("pr_number", number))
		return nil, false
	}
	return p, true
}

func (rt *Router) previewGuestTarget(w http.ResponseWriter, r *http.Request) (*store.PreviewEnvironment, bool) {
	if rt.gate == nil || rt.gateSecret == "" {
		writeError(w, http.StatusNotImplemented, "guest links are not available on this server")
		return nil, false
	}
	return rt.previewFromPath(w, r)
}

// handleListPreviewGuestLinks lists one preview's guest links. Secrets are never returned.
func (rt *Router) handleListPreviewGuestLinks(w http.ResponseWriter, r *http.Request) {
	p, ok := rt.previewGuestTarget(w, r)
	if !ok {
		return
	}
	links, err := rt.gate.ListGuestLinks(r.Context(), p.PreviewAppID)
	if err != nil {
		rt.internalError(w, "api: preview guest links: list failed", err, slog.String("name", p.PreviewAppID))
		return
	}
	out := make([]guestLinkResource, 0, len(links))
	now := time.Now()
	for _, l := range links {
		out = append(out, toGuestLinkResource(l, now))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCreatePreviewGuestLink makes a link that opens one preview until it expires, without its password.
func (rt *Router) handleCreatePreviewGuestLink(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	p, ok := rt.previewGuestTarget(w, r)
	if !ok {
		return
	}
	req, ok := decodeGuestLinkRequest(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	app, served, err := rt.gate.PreviewAppForHost(ctx, p.Domain)
	if err != nil {
		rt.internalError(w, "api: preview guest links: host lookup failed", err, slog.String("name", p.PreviewAppID))
		return
	}
	if !served || app != p.PreviewAppID {
		writeError(w, http.StatusConflict, "this preview cannot be shared with a link: it has no running app domain, or the domain uses its own sign-in service")
		return
	}
	protected := false
	if rt.domainBasicAuth != nil {
		if _, protected, err = rt.domainBasicAuth.GetDomainBasicAuth(ctx, p.Domain); err != nil {
			rt.internalError(w, "api: preview guest links: read password gate failed", err, slog.String("domain", p.Domain))
			return
		}
	}
	if !protected {
		login, gated, err := rt.gate.LoginGateForDomain(ctx, p.Domain)
		if err != nil {
			rt.internalError(w, "api: preview guest links: read sign-in failed", err, slog.String("domain", p.Domain))
			return
		}
		protected = gated && login.App == p.PreviewAppID
	}
	if !protected {
		writeError(w, http.StatusConflict, "this preview has no password, so its address can be shared as it is")
		return
	}
	rt.issueGuestLink(w, r, p.PreviewAppID, p.Domain, req, true)
}

// handleRevokePreviewGuestLink ends one link of the preview and its sessions at once.
func (rt *Router) handleRevokePreviewGuestLink(w http.ResponseWriter, r *http.Request) {
	p, ok := rt.previewGuestTarget(w, r)
	if !ok {
		return
	}
	err := rt.gate.RevokeGuestLink(r.Context(), p.PreviewAppID, r.PathValue("id"), time.Now())
	if errors.Is(err, store.ErrGuestLinkNotFound) {
		writeError(w, http.StatusNotFound, "guest link not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: preview guest links: revoke failed", err, slog.String("name", p.PreviewAppID))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// previewGuestCheck answers the ingress for a request that carries a preview guest link or its cookie.
// It admits only a live link of the preview that serves this host.
func (rt *Router) previewGuestCheck(w http.ResponseWriter, r *http.Request, req gateRequest) {
	if !req.https && !rt.effectiveGateSettings().AllowHTTP {
		rt.gateRefuse(w, r, req, nil, gateReasonHTTPSRequired)
		return
	}
	app, found, err := rt.gate.PreviewAppForHost(r.Context(), req.host)
	if err != nil {
		rt.internalError(w, "api: preview guest check: host lookup failed", err, slog.String("domain", req.host))
		return
	}
	if found {
		g := store.AppLoginGate{App: app}
		if token, ok := guestLinkToken(req.uri); ok {
			rt.guestExchange(w, r, req, g, token)
			return
		}
		if rt.guestAllow(w, r, req, g) {
			return
		}
	}
	// Dropping the cookie sends the next request to the preview's normal sign-in.
	setGateCookie(w, gateCookieGuest, "", req.https, 0)
	w.Header().Set("WWW-Authenticate", `Basic realm="restricted"`)
	rt.writeGatePage(w, http.StatusUnauthorized, gatePage{Title: "Guest access ended", Message: "Your guest access to this preview has expired or was revoked. Ask whoever invited you for a new link."})
}
