package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/store"
)

// Why an app that anyone could take over, or might, was not put behind the sign-in.
const (
	holdReasonNoPrimaryDomain = "no_primary_domain"
	holdReasonOptedOut        = "opted_out"
	holdReasonUnknownLogin    = "unknown_login"
)

// templateMailRequest connects a sending provider while a template installs.
type templateMailRequest struct {
	ProviderID string `json:"provider_id"`
	From       string `json:"from,omitempty"`
}

// templateSetupResult says what an install did about the first login and mail.
type templateSetupResult struct {
	// Service is the app that serves the login or setup page.
	Service string `json:"service,omitempty"`
	// Held is true while the app stays behind the built-in sign-in until its setup is done.
	Held bool `json:"held"`
	// HoldReason says why an app that should be held is not: no_primary_domain, opted_out or unknown_login.
	HoldReason string `json:"hold_reason,omitempty"`
	// MailServices are the apps that now send through the provider.
	MailServices []string `json:"mail_services,omitempty"`
}

// templateSetup carries the hold and the mail connection through one first deploy.
type templateSetup struct {
	access  *catalog.Access
	hold    bool
	mail    *catalog.Mail
	req     templateMailRequest
	mailDB  appEmailStore
	result  templateSetupResult
	notices []composeNoticeResult
	// wroteHold and loginSaved undo a hold whose app was never saved.
	wroteHold  bool
	loginSaved bool
}

// planTemplateSetup checks everything about the first login and mail before anything is
// saved. A nil hold holds a template whose first visitor becomes the administrator or whose
// first login is published. A template that records no login is reported as unknown_login.
func (rt *Router) planTemplateSetup(w http.ResponseWriter, r *http.Request, name string, access *catalog.Access, mail *catalog.Mail, hold *bool, req *templateMailRequest) (*templateSetup, bool) {
	// ref: aa70bd0d8aa0
	s := &templateSetup{access: access}
	if access != nil {
		s.result.Service = name + "-" + access.Service
	}
	needsHold := access != nil && (access.Kind == catalog.AccessFirstVisitor || access.Kind == catalog.AccessDefault)
	switch {
	case hold != nil && !*hold && rt.callerIsAgentOrLink(r):
		writeError(w, http.StatusForbidden, "a person has to decide to open the app before its setup is done; leave hold_setup out")
		return nil, false
	case hold != nil && *hold && access == nil:
		writeError(w, http.StatusBadRequest, "hold_setup is not available: this template does not say which service has the login page")
		return nil, false
	case hold != nil && *hold && !rt.loginGateAvailable(r.Context()):
		writeError(w, http.StatusBadRequest, "hold_setup needs the platform primary domain, the sign-in page is served from it")
		return nil, false
	case access == nil:
		s.result.HoldReason = holdReasonUnknownLogin
	case hold != nil:
		s.hold = *hold
		if !s.hold && needsHold {
			s.result.HoldReason = holdReasonOptedOut
		}
	case needsHold && rt.loginGateAvailable(r.Context()):
		s.hold = true
	case needsHold:
		s.result.HoldReason = holdReasonNoPrimaryDomain
	}
	if req != nil && !rt.planTemplateMail(w, r, s, mail, *req) {
		return nil, false
	}
	return s, true
}

// planTemplateMail asks for the same rights as attaching a provider to an app by hand.
func (rt *Router) planTemplateMail(w http.ResponseWriter, r *http.Request, s *templateSetup, mail *catalog.Mail, req templateMailRequest) bool {
	req.ProviderID, req.From = strings.TrimSpace(req.ProviderID), strings.TrimSpace(req.From)
	if !rt.callerIsRoot(r) {
		writeError(w, http.StatusForbidden, "sending mail through a provider needs a root account")
		return false
	}
	if req.ProviderID == "" {
		writeError(w, http.StatusBadRequest, "mail.provider_id is required")
		return false
	}
	if mail == nil {
		writeError(w, http.StatusBadRequest, "this template does not say which variables it reads for mail; attach a provider to the app after the install")
		return false
	}
	if req.From != "" {
		if err := email.ValidateAddress(req.From); err != nil {
			writeError(w, http.StatusBadRequest, "mail.from must be a valid email address")
			return false
		}
	}
	if !rt.allowInstanceEmail(w, r) {
		return false
	}
	db, ok := rt.apps.(appEmailStore)
	if !ok || rt.emailSecrets == nil || rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this server (APP_MASTER_KEY unset)")
		return false
	}
	if _, err := resolveAppSMTP(r.Context(), db, rt.emailSecrets, req.ProviderID, req.From); err != nil {
		rt.writeAppEmailError(w, "install template: check email provider", err)
		return false
	}
	s.mail, s.req, s.mailDB = mail, req, db
	return true
}

// holdTemplateSetup gates the login service before its row exists, so its first
// route is already closed. The caller holds the app name lock.
func (rt *Router) holdTemplateSetup(w http.ResponseWriter, r *http.Request, s *templateSetup, services, previous []store.DesiredService) bool {
	if s == nil {
		return true
	}
	// An edited compose file may rename or drop the login service, and then the record says nothing about it.
	if s.access != nil && !composeHadService(services, s.result.Service) {
		s.access, s.hold = nil, false
		s.result = templateSetupResult{HoldReason: holdReasonUnknownLogin}
	}
	var err error
	switch {
	case s.access == nil && len(previous) > 0:
		s.result.HoldReason = ""
		return true
	case composeHadService(previous, s.result.Service):
		// The first deploy decided, a redeploy only reports the state.
		s.hold, s.result.HoldReason = false, ""
		if rt.gate != nil {
			var g store.AppLoginGate
			g, _, err = rt.gate.GetAppLoginGate(r.Context(), s.result.Service)
			s.result.Held = g.Enabled && g.SetupHold
		}
	default:
		if s.hold {
			err = rt.writeSetupHold(r.Context(), s)
		}
		if msg := s.openWarning(); err == nil && msg != "" {
			s.notices = append(s.notices, composeNoticeResult{Level: string(compose.NoticeLevelWarning), Message: msg})
		}
	}
	if err != nil {
		rt.internalError(w, "api: install template: hold until setup is done failed", err, slog.String("service", s.result.Service))
		return false
	}
	return true
}

// writeSetupHold closes the login service; a gate that is already there wins.
func (rt *Router) writeSetupHold(ctx context.Context, s *templateSetup) error {
	wrote, err := rt.gate.HoldAppForSetup(ctx, s.result.Service)
	if err != nil {
		return err
	}
	s.wroteHold, s.result.Held = wrote, wrote
	if wrote {
		return nil
	}
	g, _, err := rt.gate.GetAppLoginGate(ctx, s.result.Service)
	s.result.Held = g.Enabled
	return err
}

// openWarning says why a new app that nobody chose to open is reachable by everyone, empty when there is nothing to say.
func (s *templateSetup) openWarning() string {
	svc := s.result.Service
	switch {
	case s.result.Held || s.result.HoldReason == holdReasonOptedOut:
		return ""
	case s.result.HoldReason == holdReasonUnknownLogin:
		return "It is not recorded how the first person signs in to this app, so it was not closed for setup. Check its login before you share the address."
	case s.hold:
		return svc + " was not closed for setup, because an earlier setting turned its sign-in off."
	case s.result.HoldReason == holdReasonNoPrimaryDomain && s.access.Kind == catalog.AccessDefault:
		return svc + " is open with a login that its project publishes, because this installation has no primary domain to serve the sign-in page from. Change that login now."
	case s.result.HoldReason == holdReasonNoPrimaryDomain:
		return "Whoever opens " + svc + " first becomes its administrator. It is not closed, because this installation has no primary domain to serve the sign-in page from."
	case s.access.Kind == catalog.AccessNone:
		return svc + " has no login of its own, so everyone who can reach its address can use it."
	}
	return ""
}

// serviceSaved records that the login service exists, so its hold stays whatever fails afterwards.
func (s *templateSetup) serviceSaved(name string) {
	if s != nil && name == s.result.Service {
		s.loginSaved = true
	}
}

// dropUnusedHold removes the hold of a login service that was never saved, so its name stays usable.
// The hold stays unless the service is known to be missing.
func (rt *Router) dropUnusedHold(ctx context.Context, s *templateSetup) {
	if s == nil || !s.wroteHold || s.loginSaved {
		return
	}
	if _, err := rt.apps.GetDesiredService(ctx, s.result.Service); !errors.Is(err, store.ErrServiceNotFound) {
		if err != nil {
			rt.logger.Error("api: install template: keep hold, service state unknown", slog.String("error", err.Error()), slog.String("service", s.result.Service))
		}
		return
	}
	if _, err := rt.gate.ReleaseSetupHold(ctx, s.result.Service); err != nil {
		rt.logger.Error("api: install template: remove unused hold failed", slog.String("error", err.Error()), slog.String("service", s.result.Service))
	}
}

// templateServiceSaved attaches the chosen provider right after svc is saved, before its first
// container. The app is already saved, so a failure is a notice and never undoes the install.
func (rt *Router) templateServiceSaved(r *http.Request, s *templateSetup, app string, svc store.DesiredService) {
	if s == nil || s.mail == nil || !slices.Contains(s.mail.Services, strings.TrimPrefix(svc.Name, app+"-")) {
		return
	}
	if _, err := rt.attachEmail(r.Context(), s.mailDB, &svc, attachAppEmailRequest{ProviderID: s.req.ProviderID, From: s.req.From}, s.mail.Env); err != nil {
		reason := "see the server log"
		var conflict appEmailConflict
		if errors.As(err, &conflict) {
			reason = conflict.Error()
		}
		rt.logger.Error("api: install template: connect mail failed", slog.String("error", err.Error()), slog.String("service", svc.Name))
		s.notices = append(s.notices, composeNoticeResult{Level: string(compose.NoticeLevelWarning), Message: "Mail is not connected for " + svc.Name + ": " + reason + "."})
		return
	}
	s.result.MailServices = append(s.result.MailServices, svc.Name)
	rt.recordAppEvent(r, store.AppEvent{AppName: svc.Name, Kind: store.AppEventSecretChange, Keys: catalog.MailEnvNames(s.mail.Env), Title: "email provider attached at install"})
}

// setupResult is nil for a deploy that is not from a template.
func (s *templateSetup) setupResult() *templateSetupResult {
	if s == nil {
		return nil
	}
	return &s.result
}

func (s *templateSetup) setupNotices() []composeNoticeResult {
	if s == nil {
		return nil
	}
	return s.notices
}

// templateMailEnv returns the mail map for a service of a built-in template, nil for the SMTP_* names.
func templateMailEnv(svc *store.DesiredService) map[string]string {
	if svc.TemplateID == "" {
		return nil
	}
	tpl, ok := catalog.TemplateByID(svc.TemplateID)
	if !ok {
		return nil
	}
	key, found := strings.CutPrefix(svc.Name, svc.AppID+"-")
	if m := catalog.MailFor(tpl); found && m != nil && slices.Contains(m.Services, key) {
		return m.Env
	}
	return nil
}

// callerIsAgentOrLink reports a labeled agent token or a session opened from a token link: neither
// proves that a person decided.
func (rt *Router) callerIsAgentOrLink(r *http.Request) bool {
	_, pinned := rt.currentPinnedSession(r)
	return pinned || rt.callerIsAgent(r)
}

// handleReleaseSetupHold opens an app its install held back. It never opens a gate an administrator set.
func (rt *Router) handleReleaseSetupHold(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.loginGateApp(w, r)
	if !ok {
		return
	}
	// Whoever opens the app next may become its administrator, so a person has to say that setup is done.
	if rt.callerIsAgentOrLink(r) {
		writeError(w, http.StatusForbidden, "a person has to confirm that the setup is done")
		return
	}
	ctx := r.Context()
	// Read first: once the hold is gone, a failed read must not hide the release.
	res, err := rt.appLoginGateState(ctx, svc)
	if err != nil {
		rt.internalError(w, "api: release setup hold: read login gate failed", err, slog.String("name", svc.Name))
		return
	}
	released, err := rt.gate.ReleaseSetupHold(ctx, svc.Name)
	if err != nil {
		rt.internalError(w, "api: release setup hold failed", err, slog.String("name", svc.Name))
		return
	}
	if !released {
		writeError(w, http.StatusConflict, "this app is not held for setup; an administrator controls its sign-in")
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: svc.Name, Kind: store.AppEventConfigChange, Title: "setup done, opened to visitors"})
	rt.applyAccessChange(ctx, res.Domains...)
	res.Enabled, res.SetupHold, res.UpdatedAt = false, false, nil
	writeJSON(w, http.StatusOK, res)
}
