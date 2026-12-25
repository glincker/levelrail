package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type appEmailStore interface {
	appSMTPSource
	GetAppEmailAttachment(ctx context.Context, app string) (store.AppEmailAttachment, error)
	AddAppEmailAttachment(ctx context.Context, a store.AppEmailAttachment) error
	DeleteAppEmailAttachment(ctx context.Context, app string) error
}

// appEmailResource never carries a credential: it stays with the provider.
type appEmailResource struct {
	Attached     bool     `json:"attached"`
	ProviderID   string   `json:"provider_id,omitempty"`
	ProviderName string   `json:"provider_name,omitempty"`
	Backend      string   `json:"backend,omitempty"`
	From         string   `json:"from,omitempty"`
	EnvVars      []string `json:"env_vars"`
	// OverridesShared names the organization, project or environment variables the provider replaces.
	OverridesShared []string   `json:"overrides_shared,omitempty"`
	CreatedAt       *time.Time `json:"created_at,omitempty"`
}

type attachAppEmailRequest struct {
	ProviderID string `json:"provider_id"`
	From       string `json:"from,omitempty"`
}

type testAppEmailRequest struct {
	To string `json:"to,omitempty"`
}

type testAppEmailResponse struct {
	To string `json:"to"`
}

func (rt *Router) appEmailJSON(ctx context.Context, db appEmailStore, svc *store.DesiredService, a store.AppEmailAttachment) (appEmailResource, error) {
	// ref: 72fa16326546
	out := appEmailResource{
		Attached: true, ProviderID: a.ProviderID, From: a.From,
		EnvVars: attachedEnvNames(a.EnvMap), CreatedAt: timePtr(a.CreatedAt),
	}
	shared, err := rt.appEmailOverrides(ctx, svc, out.EnvVars)
	if err != nil {
		return appEmailResource{}, err
	}
	out.OverridesShared = shared
	p, err := db.GetEmailProvider(ctx, a.ProviderID)
	if errors.Is(err, store.ErrEmailProviderNotFound) {
		return out, nil
	}
	if err != nil {
		return appEmailResource{}, err
	}
	out.ProviderName, out.Backend = p.Name, p.Backend
	return out, nil
}

// appEmailOverrides lists which of names a shared scope also sets. An app level attachment wins over them.
func (rt *Router) appEmailOverrides(ctx context.Context, svc *store.DesiredService, names []string) ([]string, error) {
	if svc.ProjectID == "" || rt.projects == nil {
		return nil, nil
	}
	project, err := rt.projects.GetProject(ctx, svc.ProjectID)
	if errors.Is(err, store.ErrProjectNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load project: %w", err)
	}
	shared, err := rt.resolveEffectiveSharedEnv(ctx, project, store.Environment{ID: svc.EnvironmentID})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		if _, ok := shared[n]; ok {
			out = append(out, n)
		}
	}
	return out, nil
}

// appEmailReady writes 501 when this server cannot attach providers, then 404 for an unknown app.
func (rt *Router) appEmailReady(w http.ResponseWriter, r *http.Request, name string) (appEmailStore, *store.DesiredService, bool) {
	db, ok := rt.apps.(appEmailStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "email attachments are not available on this server")
		return nil, nil, false
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil, nil, false
	}
	if err != nil {
		rt.internalError(w, "api: app email: load app", err)
		return nil, nil, false
	}
	return db, svc, true
}

// allowInstanceEmail hides instance providers from callers outside the default team.
func (rt *Router) allowInstanceEmail(w http.ResponseWriter, r *http.Request) bool {
	member, err := rt.callerIsInstanceMember(r)
	if err != nil {
		rt.internalError(w, "api: app email: authz", err)
		return false
	}
	if !member {
		writeError(w, http.StatusNotFound, "email provider not found")
	}
	return member
}

// handleGetAppEmail shows the sending provider attached to an app.
func (rt *Router) handleGetAppEmail(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	db, svc, ok := rt.appEmailReady(w, r, name)
	if !ok {
		return
	}
	a, err := db.GetAppEmailAttachment(r.Context(), name)
	if errors.Is(err, store.ErrAppEmailNotFound) {
		writeJSON(w, http.StatusOK, appEmailResource{EnvVars: []string{}})
		return
	}
	if err != nil {
		rt.internalError(w, "api: get app email", err)
		return
	}
	out, err := rt.appEmailJSON(r.Context(), db, svc, a)
	if err != nil {
		rt.internalError(w, "api: get app email", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAttachAppEmail attaches a sending provider so the app receives its mail settings as env vars.
func (rt *Router) handleAttachAppEmail(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if refuseReservedApp(w, name) {
		return
	}
	var req attachAppEmailRequest
	if !decodeReq(w, r, &req) {
		return
	}
	req.ProviderID, req.From = strings.TrimSpace(req.ProviderID), strings.TrimSpace(req.From)
	if req.ProviderID == "" {
		writeError(w, http.StatusBadRequest, "provider_id is required")
		return
	}
	if req.From != "" {
		if err := email.ValidateAddress(req.From); err != nil {
			writeError(w, http.StatusBadRequest, "from must be a valid email address")
			return
		}
	}
	if !rt.allowInstanceEmail(w, r) {
		return
	}
	if rt.emailSecrets == nil || rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this server (APP_MASTER_KEY unset)")
		return
	}
	unlock := lockAppName(name)
	defer unlock()
	db, svc, ok := rt.appEmailReady(w, r, name)
	if !ok {
		return
	}
	a, err := rt.attachEmail(r.Context(), db, svc, req, templateMailEnv(svc))
	if err != nil {
		rt.writeAppEmailError(w, "attach email provider", err)
		return
	}
	out, err := rt.appEmailJSON(r.Context(), db, svc, a)
	if err != nil {
		rt.internalError(w, "api: attach email provider", err)
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventSecretChange, Keys: out.EnvVars, Title: "email provider " + out.ProviderName + " attached"})
	rt.nudgeReconciler()
	writeJSON(w, http.StatusCreated, out)
}

// appEmailConflict is a reason not to attach a provider that the caller can fix.
type appEmailConflict string

func (e appEmailConflict) Error() string { return string(e) }

// attachEmail checks and saves an attachment; an empty envMap means the SMTP_* names.
// The caller holds the app name lock.
func (rt *Router) attachEmail(ctx context.Context, db appEmailStore, svc *store.DesiredService, req attachAppEmailRequest, envMap map[string]string) (store.AppEmailAttachment, error) {
	none := store.AppEmailAttachment{}
	// Held through the insert so the provider cannot be deleted or broken in between.
	rt.emailAttachMu.Lock()
	defer rt.emailAttachMu.Unlock()
	if _, err := resolveAppSMTP(ctx, db, rt.emailSecrets, req.ProviderID, req.From); err != nil {
		return none, err
	}
	names := attachedEnvNames(envMap)
	taken, err := rt.appEmailTaken(ctx, svc, names)
	if err != nil {
		return none, fmt.Errorf("check env names: %w", err)
	}
	if taken != "" {
		return none, appEmailConflict("env var " + taken + " is already set on this app; remove it first")
	}
	// A provider wins over shared scopes, so say so instead of replacing their values quietly.
	shared, err := rt.appEmailOverrides(ctx, svc, names)
	if err != nil {
		return none, fmt.Errorf("check shared env: %w", err)
	}
	if len(shared) > 0 {
		return none, appEmailConflict("the organization, project or environment already sets " + strings.Join(shared, ", ") + "; remove it there first")
	}
	a := store.AppEmailAttachment{AppName: svc.Name, ProviderID: req.ProviderID, From: req.From, EnvMap: envMap, CreatedAt: time.Now().UTC()}
	if err := db.AddAppEmailAttachment(ctx, a); err != nil {
		if errors.Is(err, store.ErrAppEmailExists) {
			return none, appEmailConflict("an email provider is already attached to this app; detach it first")
		}
		return none, fmt.Errorf("save: %w", err)
	}
	return a, nil
}

// appEmailTaken returns the first of names the app already sets, or "".
func (rt *Router) appEmailTaken(ctx context.Context, svc *store.DesiredService, names []string) (string, error) {
	if err := secrets.AppNamespace(svc.Name); err != nil {
		return "", err
	}
	used := existingServiceEnvKeys(svc)
	keys, err := rt.secrets.ListKeys(ctx, svc.Name)
	if err != nil {
		return "", err
	}
	for _, k := range keys {
		used[k.Key] = true
	}
	for _, n := range names {
		if used[n] {
			return n, nil
		}
	}
	return "", nil
}

// handleDetachAppEmail removes the provider; no credential was copied to the app.
func (rt *Router) handleDetachAppEmail(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	unlock := lockAppName(name)
	defer unlock()
	db, _, ok := rt.appEmailReady(w, r, name)
	if !ok {
		return
	}
	a, err := db.GetAppEmailAttachment(r.Context(), name)
	if err == nil {
		err = db.DeleteAppEmailAttachment(r.Context(), name)
	}
	if err != nil {
		if errors.Is(err, store.ErrAppEmailNotFound) {
			writeError(w, http.StatusNotFound, "no email provider is attached to this app")
			return
		}
		rt.internalError(w, "api: detach email provider", err)
		return
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventSecretChange, Keys: attachedEnvNames(a.EnvMap), Title: "email provider detached"})
	rt.nudgeReconciler()
	w.WriteHeader(http.StatusNoContent)
}

// handleTestAppEmail sends one message over the same SMTP connection the app receives.
func (rt *Router) handleTestAppEmail(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req testAppEmailRequest
	if !decodeReq(w, r, &req) {
		return
	}
	to := strings.TrimSpace(req.To)
	if to == "" {
		to = rt.signedInUserEmail(r)
	}
	if err := email.ValidateAddress(to); err != nil {
		writeError(w, http.StatusBadRequest, "to must be a valid email address")
		return
	}
	if !rt.allowInstanceEmail(w, r) {
		return
	}
	if rt.emailSecrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this server (APP_MASTER_KEY unset)")
		return
	}
	db, _, ok := rt.appEmailReady(w, r, name)
	if !ok {
		return
	}
	a, err := db.GetAppEmailAttachment(r.Context(), name)
	if errors.Is(err, store.ErrAppEmailNotFound) {
		writeError(w, http.StatusNotFound, "no email provider is attached to this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: test app email", err)
		return
	}
	_, actorID, _, _ := rt.currentActor(r)
	if allowed, retry := rt.appEmailTestLimiter().allow(actorID); !allowed {
		writeRateLimited(w, retry)
		return
	}
	if err := rt.sendAppTestEmail(r.Context(), db, a, to); err != nil {
		var se *appSendError
		if errors.As(err, &se) {
			writeCodedError(w, http.StatusBadGateway, string(se.kind), se.msg)
			return
		}
		rt.writeAppEmailError(w, "test app email", err)
		return
	}
	writeJSON(w, http.StatusOK, testAppEmailResponse{To: to})
}

func (rt *Router) appEmailTestLimiter() *apiRateLimiter {
	rt.appEmailTestOnce.Do(func() {
		l := newWindowRateLimiter(runtimesettings.ClampLimit(runtimesettings.KeyEmailAppTestPerHour, 0), time.Hour)
		if rt.runtimeSettings != nil {
			rt.limitSource(l, runtimesettings.KeyEmailAppTestPerHour)
		}
		rt.appEmailTestLimit = l
	})
	return rt.appEmailTestLimit
}

// appSendError is a delivery failure with the credential already scrubbed.
type appSendError struct {
	kind email.FailureKind
	msg  string
}

func (e *appSendError) Error() string { return e.msg }

func (rt *Router) sendAppTestEmail(ctx context.Context, db appEmailStore, a store.AppEmailAttachment, to string) error {
	conn, err := resolveAppSMTP(ctx, db, rt.emailSecrets, a.ProviderID, a.From)
	if err != nil {
		return err
	}
	p, err := db.GetEmailProvider(ctx, a.ProviderID)
	if err != nil {
		return err
	}
	sender, err := email.NewSender(email.Config{Backend: email.BackendSMTP, SMTP: &email.SMTPConfig{
		Addr: conn.addr(), Host: conn.Host, Username: conn.Username, Password: conn.Password,
		From: conn.From, TLSMode: p.TLSMode, SkipVerify: p.TLSSkipVerify,
	}})
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, emailTestTimeout)
		defer cancel()
		err = sender.Send(ctx, to, "Test email for "+a.AppName,
			"This is a test message sent over the SMTP settings of the app "+a.AppName+".")
	}
	if err == nil {
		return nil
	}
	msg := err.Error()
	if conn.Password != "" {
		msg = strings.ReplaceAll(msg, conn.Password, "***")
	}
	return &appSendError{kind: email.Classify(err), msg: msg}
}

func (rt *Router) writeAppEmailError(w http.ResponseWriter, op string, err error) {
	var conflict appEmailConflict
	switch {
	case errors.As(err, &conflict):
		writeError(w, http.StatusConflict, conflict.Error())
	case errors.Is(err, store.ErrEmailProviderNotFound):
		writeError(w, http.StatusNotFound, "email provider not found")
	case errors.Is(err, errAppSMTPUnsupported), errors.Is(err, errAppSMTPIncomplete):
		writeError(w, http.StatusConflict, err.Error())
	default:
		rt.internalError(w, "api: "+op, err)
	}
}
