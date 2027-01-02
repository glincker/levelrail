package api

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type codeLoginSettingsResource struct {
	Admins            bool `json:"admins"`
	Others            bool `json:"others"`
	Saved             bool `json:"saved"`
	NewDeviceApproval bool `json:"new_device_approval"`
}

type codeLoginSettingsRequest struct {
	Admins *bool `json:"admins"`
	Others *bool `json:"others"`
}

type loginOptionsResponse struct {
	CodeLogin         bool `json:"code_login"`
	TrustedDeviceDays int  `json:"trusted_device_days"`
	// RememberDays is how long Keep me signed in lasts; 0 hides the choice.
	RememberDays int `json:"remember_days"`
	// RememberIdle ends a kept session left unused; empty means never.
	RememberIdle string `json:"remember_idle"`
	// EmailConfigured is whether this server can send email at all, so the
	// sign-in page can say so instead of promising a code that cannot arrive.
	EmailConfigured bool `json:"email_configured"`
	// SSORoute is where "Continue with SSO" sends the typed email's domain, or
	// null: the same answer for an unknown domain, a malformed one and none.
	SSORoute *ssoRoute `json:"sso_route"`
	// SSOAutoRedirect is true only when the auth.sso_auto_redirect setting is on,
	// exactly one provider is enabled and the page was not opened with ?password=1.
	SSOAutoRedirect bool `json:"sso_auto_redirect"`
	// SSOProvider names that one provider when SSOAutoRedirect is true.
	SSOProvider string `json:"sso_provider,omitempty"`
	// Passkeys is true only when this server can run a passkey ceremony.
	Passkeys bool `json:"passkeys"`
	// PasskeyRPID is the host passkeys are bound to; the browser gets it in every ceremony anyway.
	PasskeyRPID string `json:"passkey_rp_id,omitempty"`
	// PasskeyOffReason is no_url, ip_address or invalid when Passkeys is false.
	PasskeyOffReason string `json:"passkey_off_reason,omitempty"`
	// LocalVM is true inside the Mac app's VM, where host recovery commands differ.
	LocalVM bool `json:"local_vm"`
	// InstallKind is host, container or synology, so first run shows a command that works.
	InstallKind string `json:"install_kind"`
}

// handleGetCodeLoginSettings handles GET /api/v1/settings/auth/code-login,
// the auth.code_login setting.
func (rt *Router) handleGetCodeLoginSettings(w http.ResponseWriter, r *http.Request) {
	_, saved, err := rt.loginCodes.GetCodeLoginSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: get code login settings failed", err)
		return
	}
	s, err := rt.codeLoginSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: get code login settings failed", err)
		return
	}
	writeJSON(w, http.StatusOK, codeLoginSettingsResource{Admins: s.Admins, Others: s.Others, Saved: saved, NewDeviceApproval: rt.newDeviceApproval})
}

// handlePutCodeLoginSettings handles PUT /api/v1/settings/auth/code-login.
// An omitted field keeps its current value.
func (rt *Router) handlePutCodeLoginSettings(w http.ResponseWriter, r *http.Request) {
	var req codeLoginSettingsRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, msgInvalidBody)
		return
	}
	s, err := rt.codeLoginSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: put code login settings failed", err)
		return
	}
	if req.Admins != nil {
		s.Admins = *req.Admins
	}
	if req.Others != nil {
		s.Others = *req.Others
	}
	s.UpdatedAt = time.Now()
	if err := rt.loginCodes.SaveCodeLoginSettings(r.Context(), s); err != nil {
		rt.internalError(w, "api: save code login settings failed", err)
		return
	}
	writeJSON(w, http.StatusOK, codeLoginSettingsResource{Admins: s.Admins, Others: s.Others, Saved: true, NewDeviceApproval: rt.newDeviceApproval})
}

// emailReady is whether this server can really send email now, not just
// whether a sender object was wired.
func (rt *Router) emailReady(ctx context.Context) bool {
	if rt.emailSender == nil {
		return false
	}
	if c, ok := rt.emailSender.(interface{ Configured(context.Context) bool }); ok {
		return c.Configured(ctx)
	}
	return true
}

// handleLoginOptions handles GET /api/v1/auth/login-options: public, so the
// sign-in page knows whether to offer codes at all. It says nothing about
// any one account.
func (rt *Router) handleLoginOptions(w http.ResponseWriter, r *http.Request) {
	s, err := rt.codeLoginSettings(r.Context())
	if err != nil {
		rt.internalError(w, "api: login options failed", err)
		return
	}
	out := loginOptionsResponse{CodeLogin: s.Admins || s.Others, EmailConfigured: rt.emailReady(r.Context())}
	if rt.mfaLib != nil && rt.mfaLib.mfa != nil {
		setup := rt.mfaLib.mfa.PasskeySetup(r.Context())
		out.Passkeys, out.PasskeyRPID, out.PasskeyOffReason = setup.RPID != "", setup.RPID, setup.OffReason
	}
	out.LocalVM = localVM()
	out.InstallKind = installKind()
	out.SSORoute = rt.routeSSODomain(r)
	out.SSOAutoRedirect, out.SSOProvider = rt.ssoAutoRedirect(r)
	if lim, err := rt.sessionLimits(r.Context()); err == nil && lim.remembers() {
		out.RememberDays, out.RememberIdle = lim.RememberDays, formatPolicyDuration(lim.RememberIdle)
	}
	if rt.newDeviceApproval {
		out.TrustedDeviceDays = max(1, int(rt.codeLogin.trustTTL.Hours()/24))
	}
	writeJSON(w, http.StatusOK, out)
}

// localVM also honors the forwarded app port, which the VM's unit or drop-in sets; a relayed container also has one but is no VM.
func localVM() bool {
	managed, _ := managedVM()
	return managed || (localmode.PublicHTTPPort(os.Getenv) > 0 && !localmode.Relayed(os.Getenv))
}

// signInAttentionItems is at most one item per kind for the session user:
// a flood of requests collapses into a count with the newest requester's
// context, never one item each, and never a code.
func (rt *Router) signInAttentionItems(r *http.Request, now time.Time) []attention.Item {
	userID, ok := rt.currentSessionUserID(r)
	if !ok || rt.loginCodes == nil {
		return nil
	}
	ctx := r.Context()
	var items []attention.Item
	if codes, err := rt.loginCodes.ListLiveLoginCodesForUser(ctx, userID, now); err == nil && len(codes) > 0 {
		c := codes[0]
		ip, ua := safeSignInIP(c.RequesterIP), safeSignInText(c.UserAgent)
		items = append(items, feedItem(attention.Warning, attention.KindLoginCode, "account",
			strconv.Itoa(len(codes))+" sign-in code request(s), newest from "+ip+" ("+ua+")", signInParams(ip, ua, len(codes), c.CreatedAt, c.ExpiresAt)))
	}
	if approvals, err := rt.loginCodes.ListPendingLoginApprovalsForUser(ctx, userID, now); err == nil && len(approvals) > 0 {
		a := approvals[0]
		ip, ua := safeSignInIP(a.RequesterIP), safeSignInText(a.UserAgent)
		items = append(items, feedItem(attention.Warning, attention.KindLoginApproval, "account",
			"a sign-in from a new browser at "+ip+" ("+ua+") waits for approval", signInParams(ip, ua, len(approvals), a.CreatedAt, a.ExpiresAt)))
	}
	return items
}

func signInParams(ip, ua string, count int, created, expires time.Time) map[string]string {
	return map[string]string{
		"ip": ip, "user_agent": ua, "count": strconv.Itoa(count),
		"at": created.UTC().Format(time.RFC3339), "expires_at": expires.UTC().Format(time.RFC3339),
	}
}

// ssoAutoRedirect decides the redirect hint. A settings read failure answers
// false so the password form stays reachable.
func (rt *Router) ssoAutoRedirect(r *http.Request) (bool, string) {
	if rt.runtimeSettings == nil || rt.oauthSettings == nil || r.URL.Query().Get("password") == "1" {
		return false, ""
	}
	if !rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyAuthSSOAutoRedirect) {
		return false, ""
	}
	settings, err := rt.oauthSettings.ListOAuthProviderSettings(r.Context())
	if err != nil {
		return false, ""
	}
	var only string
	enabled := 0
	for _, s := range settings {
		if s.Enabled {
			enabled++
			only = s.Provider
		}
	}
	if enabled != 1 {
		return false, ""
	}
	return true, only
}
