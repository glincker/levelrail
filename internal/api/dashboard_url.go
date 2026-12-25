package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

type dashboardURLResource struct {
	DashboardURL string `json:"dashboard_url"`
	// EffectiveURL is the address to print in commands and links: the saved one, APP_DASHBOARD_URL, or the primary domain.
	EffectiveURL string `json:"effective_url,omitempty"`
}

type dashboardURLUpdateRequest struct {
	DashboardURL string `json:"dashboard_url"`
	// AcceptPasskeyReset confirms that passkeys bound to the current host stop working.
	AcceptPasskeyReset bool `json:"accept_passkey_reset"`
	// AcceptUnverified confirms an address this server cannot prove leads to it.
	AcceptUnverified bool `json:"accept_unverified"`
}

const (
	errCodePasskeysWouldStop      = "passkeys_would_stop"
	errCodeDashboardURLUnverified = "dashboard_url_unverified"
)

// dashboardURLDoubt says why an https dashboard URL is not proven to reach this dashboard.
type dashboardURLDoubt struct {
	reason string
	// confirmable is false when saving it anyway must not be offered.
	confirmable bool
}

// doubtDashboardURL returns nil for a URL that is safe to save: plain http, unchanged, or proven.
// arrived means the caller already uses the dashboard over https at that very host.
func (rt *Router) doubtDashboardURL(ctx context.Context, raw string, arrived bool) (*dashboardURLDoubt, error) {
	if !strings.HasPrefix(raw, "https://") {
		return nil, nil
	}
	current, err := rt.ingressSettings.GetDashboardURL(ctx)
	if err != nil {
		return nil, fmt.Errorf("read dashboard url: %w", err)
	}
	if current == raw {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse dashboard url: %w", err)
	}
	routed, rival, err := rt.pointsAtDashboard(ctx, u.Hostname())
	if err != nil {
		return nil, fmt.Errorf("read dashboard routes: %w", err)
	}
	if rival != "" {
		return &dashboardURLDoubt{reason: u.Hostname() + " is served by " + rival + ", not by the dashboard"}, nil
	}
	host, public := tunnelCheckHostname(u.Hostname())
	if !public || (u.Port() != "" && u.Port() != "443") {
		return &dashboardURLDoubt{reason: raw + " is private or not on port 443, so this server cannot check it", confirmable: true}, nil
	}
	probe := probeDashboardHost(ctx, host)
	if !probe.here() {
		return &dashboardURLDoubt{
			reason:      fmt.Sprintf("%s does not reach this dashboard over https (check result: %s, status %d)", raw, probe.result, probe.status),
			confirmable: arrived || probe.result == tunnelCheckNotPublic,
		}, nil
	}
	if !routed {
		return &dashboardURLDoubt{reason: raw + " reaches this dashboard through something this server does not manage", confirmable: true}, nil
	}
	return nil, nil
}

// settleDashboardMove finishes a change of the dashboard domain once an admin is signed in over https at the
// new one: the saved URL follows and the old hosts stop answering. Any doubt keeps the old hosts.
func (rt *Router) settleDashboardMove(r *http.Request, abilities []string) {
	if rt.ingressSettings == nil || !hasAbility(abilities, AbilityRoot) || !requestIsHTTPS(r) {
		return
	}
	ctx := r.Context()
	if err := rt.finishDashboardMove(ctx, probedHost(r)); err != nil {
		rt.logger.WarnContext(ctx, "api: dashboard move not finished, the old address keeps working", slog.String("error", err.Error()))
	}
}

func (rt *Router) finishDashboardMove(ctx context.Context, arrivedAt string) error {
	previous, err := rt.ingressSettings.PreviousDashboardHosts(ctx)
	if err != nil || len(previous) == 0 {
		return err
	}
	settings, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return err
	}
	if arrivedAt == "" || arrivedAt != comparableHost(settings.PrimaryDomain) {
		return nil
	}
	saved, err := rt.ingressSettings.GetDashboardURL(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(previous, func(h string) bool { return comparableHost(h) == urlHost(saved) }) {
		next := httpsURL(settings.PrimaryDomain, settings.PublicLinkPort())
		// Passkeys work only at the saved address, so moving it needs the operator's own yes.
		warning, err := rt.passkeyURLWarning(ctx, next)
		if err != nil || warning != "" {
			return err
		}
		if err := rt.ingressSettings.SetDashboardURL(ctx, next); err != nil {
			return err
		}
	}
	if err := rt.ingressSettings.RetirePreviousDashboardHosts(ctx, settings.PrimaryDomain); err != nil {
		return err
	}
	rt.logger.InfoContext(ctx, "api: dashboard moved, the old address stops answering", slog.String("domain", settings.PrimaryDomain))
	rt.nudgeReconciler()
	return nil
}

// passkeyURLWarning says which passkeys saving u would strand, "" when none.
func (rt *Router) passkeyURLWarning(ctx context.Context, u string) (string, error) {
	if rt.mfaLib == nil || rt.mfaLib.mfa == nil {
		return "", nil
	}
	impact, err := rt.mfaLib.mfa.PasskeyImpact(ctx, u)
	if err != nil || impact.Passkeys == 0 {
		return "", err
	}
	next := "passkeys would be off with this dashboard URL"
	if impact.NewRPID != "" {
		next = "they must be added again on " + impact.NewRPID
	}
	return fmt.Sprintf("this change stops passkeys registered on %s from working (%d registered on this instance): %s. Make sure every account can sign in another way, such as a password",
		impact.CurrentRPID, impact.Passkeys, next), nil
}

// insecureLoginResponse is the 403 body for a refused plain-HTTP sign-in.
type insecureLoginResponse struct {
	Error     string `json:"error"`
	SecureURL string `json:"secure_url"`
}

var errDashboardURLInvalid = errors.New("dashboard_url must be an absolute http:// or https:// URL with a host and no path, query, or fragment")

// normalizeDashboardURL validates raw and returns it without a trailing slash; "" stays "".
func normalizeDashboardURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errDashboardURLInvalid
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", errDashboardURLInvalid
	}
	return u.Scheme + "://" + u.Host, nil
}

func (rt *Router) handleGetDashboardURL(w http.ResponseWriter, r *http.Request) {
	u, err := rt.ingressSettings.GetDashboardURL(r.Context())
	if err != nil {
		rt.internalError(w, "api: get dashboard url failed", err)
		return
	}
	writeJSON(w, http.StatusOK, dashboardURLResource{DashboardURL: u, EffectiveURL: rt.advertisedURL(r.Context())})
}

func (rt *Router) handleUpdateDashboardURL(w http.ResponseWriter, r *http.Request) {
	var req dashboardURLUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	u, err := normalizeDashboardURL(req.DashboardURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Saving an https URL from a plain-HTTP session would lock that operator
	// out on their next sign-in if the https URL doesn't actually work yet.
	if strings.HasPrefix(u, "https://") && !requestIsHTTPS(r) && !peerIsLoopback(r) && !rt.allowInsecureLogin {
		writeError(w, http.StatusConflict, "open the dashboard at "+u+" and save this setting from there, so sign-in over https is proven to work first")
		return
	}
	if !req.AcceptPasskeyReset {
		warning, err := rt.passkeyURLWarning(r.Context(), u)
		if err != nil {
			rt.internalError(w, "api: check passkeys for dashboard url failed", err)
			return
		}
		if warning != "" {
			writeCodedError(w, http.StatusConflict, errCodePasskeysWouldStop, warning+". Send accept_passkey_reset to save anyway")
			return
		}
	}
	doubt, err := rt.doubtDashboardURL(r.Context(), u, requestIsHTTPS(r) && probedHost(r) == comparableHost(urlHost(u)))
	if err != nil {
		rt.internalError(w, "api: verify dashboard url failed", err)
		return
	}
	if doubt != nil && !doubt.confirmable {
		writeError(w, http.StatusConflict, doubt.reason+". Nothing was saved")
		return
	}
	if doubt != nil && !req.AcceptUnverified {
		writeCodedError(w, http.StatusConflict, errCodeDashboardURLUnverified, doubt.reason+". Send accept_unverified to save anyway")
		return
	}
	if err := rt.ingressSettings.SetDashboardURL(r.Context(), u); err != nil {
		rt.internalError(w, "api: set dashboard url failed", err)
		return
	}
	rt.autoRegisterWebhooks(r.Context())
	writeJSON(w, http.StatusOK, dashboardURLResource{DashboardURL: u, EffectiveURL: rt.advertisedURL(r.Context())})
}

// refuseInsecureLogin writes a 403 and returns true when r is a plain-HTTP
// sign-in attempt on an instance whose dashboard URL is https. A settings
// read failure fails open so a broken row can never lock every operator out.
func (rt *Router) refuseInsecureLogin(w http.ResponseWriter, r *http.Request) bool {
	// A caller on the server itself never crosses the network, and is the way back in when https breaks.
	if rt.allowInsecureLogin || requestIsHTTPS(r) || requestIsFromThisHost(r) {
		return false
	}
	u, err := rt.ingressSettings.GetDashboardURL(r.Context())
	if err != nil {
		rt.logger.Warn("api: dashboard url lookup failed, allowing sign-in", slog.String("error", err.Error()))
		return false
	}
	if !strings.HasPrefix(u, "https://") {
		return false
	}
	rt.logInsecureLoginRefusal(r)
	writeJSON(w, http.StatusForbidden, insecureLoginResponse{
		Error:     "sign-in over plain HTTP is disabled on this instance; sign in at " + u,
		SecureURL: u,
	})
	return true
}
