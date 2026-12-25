package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/certflow"
	"github.com/glincker/levelrail/internal/domaindoctor"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/mailcert"
	"github.com/glincker/levelrail/internal/store"
)

const (
	errCodeMailCertPlanChanged = "plan_changed"
	errCodeMailCertBlocked     = "mail_cert_blocked"
	errCodeMailCertRunning     = "mail_cert_running"
	errCodeMailCertWait        = "mail_cert_wait"
	errCodeMailCertNeedsRoot   = "mail_cert_needs_admin"
	errCodeMailCertDemo        = "mail_cert_demo"

	mailCertObtainBodyLimit = 1 << 13
)

// Changes a plan can name; the values before and after travel with them.
const (
	mailCertChangeCertificate = "certificate"
	mailCertChangeAddress     = "web_address"
	mailCertChangePublic      = "public_certs"
	mailCertChangeStored      = "stored_certificate"
	mailCertChangeAutoRenew   = "auto_renew"
	mailCertChangeSystemMail  = "system_mail"
	mailCertChangeRestart     = "restart"
)

// Checks a plan adds to those every certificate order has.
const (
	mailCertCheckMailServer = "mail_server"
	mailCertCheckOwnFiles   = "own_files"
	mailCertCheckOtherApp   = "other_app"
	mailCertCheckUploaded   = "uploaded_domain_cert"
	mailCertCheckProxied    = "proxied"
	mailCertCheckOtherNode  = "other_server"
	mailCertCheckHostname   = "hostname"
	mailCertCheckWildcard   = "wildcard"
)

type mailCertObtainRequest struct {
	App string `json:"app,omitempty"`
	// DryRun returns the plan and changes nothing.
	DryRun bool `json:"dry_run,omitempty"`
	// PlanHash is the plan the caller saw; a changed plan is refused.
	PlanHash string `json:"plan_hash,omitempty"`
	// AutoRenew defaults to true. False switches a running renewal off, or gets a certificate once.
	AutoRenew   *bool        `json:"auto_renew,omitempty"`
	RestartNow  bool         `json:"restart_now,omitempty"`
	Email       string       `json:"email,omitempty"`
	Acknowledge []string     `json:"acknowledge,omitempty"`
	StepUp      *stepUpProof `json:"step_up,omitempty"`
}

type mailCertFacts struct {
	Source     string `json:"source,omitempty"`
	Issuer     string `json:"issuer,omitempty"`
	NotAfter   string `json:"not_after,omitempty"`
	DaysLeft   int    `json:"days_left"`
	SelfSigned bool   `json:"self_signed"`
	SHA256     string `json:"sha256,omitempty"`
}

type mailCertChange struct {
	Code   string `json:"code"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type mailCertObtainPlan struct {
	App      string `json:"app"`
	Hostname string `json:"hostname"`
	PlanHash string `json:"plan_hash"`
	// Ready is true when no check failed.
	Ready     bool           `json:"ready"`
	NeedsRoot bool           `json:"needs_admin"`
	AutoRenew bool           `json:"auto_renew"`
	Current   *mailCertFacts `json:"current,omitempty"`
	// Held is a trusted certificate for the mail host that is already here, so none is ordered.
	Held          *mailCertFacts   `json:"held,omitempty"`
	Changes       []mailCertChange `json:"changes"`
	Checks        []certflow.Item  `json:"checks"`
	RestartWindow string           `json:"restart_window"`
	InWindow      bool             `json:"in_window"`
	// Email is the contact the certificate authority gets; only an administrator, who can set it, sees it.
	Email string `json:"email,omitempty"`

	attach, public, replaceStored, off bool
	email                              string
}

type mailCertObtainResponse struct {
	App     string              `json:"app"`
	RunID   string              `json:"run_id"`
	Message string              `json:"message"`
	Renewal mailCertRenewalView `json:"renewal"`
}

// mailCertRenewalView is the stored state without who asked for it.
type mailCertRenewalView struct {
	// Supported is false on a server without a master key, which cannot keep the state.
	Supported     bool       `json:"supported"`
	AutoRenew     bool       `json:"auto_renew"`
	RunID         string     `json:"run_id,omitempty"`
	Phase         string     `json:"phase,omitempty"`
	Pending       bool       `json:"pending"`
	InstalledAt   *time.Time `json:"installed_at,omitempty"`
	NextRenewalAt *time.Time `json:"next_renewal_at,omitempty"`
	NextTryAt     *time.Time `json:"next_try_at,omitempty"`
	NextOrderAt   *time.Time `json:"next_order_at,omitempty"`
	FailureCode   string     `json:"failure_code,omitempty"`
	Failure       string     `json:"failure,omitempty"`
	FailureDetail string     `json:"failure_detail,omitempty"`
	FailureNext   string     `json:"failure_next,omitempty"`
	// LeftOn names what a run switched on and what stays after a failure or without renewal.
	LeftOn []mailCertLeft `json:"left_on,omitempty"`
}

// mailCertLeft is one change that stays in place, and how to take it back.
type mailCertLeft struct {
	Code    string `json:"code"`
	Name    string `json:"name,omitempty"`
	Detail  string `json:"detail"`
	Command string `json:"command"`
}

// mailCertLeftOn lists what runs for app added and what is still there. What cannot be read counts as still there.
func (rt *Router) mailCertLeftOn(ctx context.Context, app string, st mailCertRenewal) []mailCertLeft {
	// ref: fe09e452d9ca
	var out []mailCertLeft
	if st.AddedAddress {
		if owner, err := rt.attachDomainOwner(ctx, st.Host); err != nil || owner == app {
			out = append(out, mailCertLeft{Code: mailCertChangeAddress, Name: st.Host,
				Detail:  st.Host + " stays a web address of the mail app and opens webmail. To remove it, delete it under the domains of the mail app.",
				Command: attention.ClientCommand + " apps domains remove " + attention.ShellArg(app) + " " + attention.ShellArg(st.Host)})
		}
	}
	if st.SwitchedPublic {
		if s, err := rt.ingressSettings.GetIngressSettings(ctx); err != nil || s.EffectiveACMEEnabled() {
			out = append(out, mailCertLeft{Code: mailCertChangePublic,
				Detail:  "Free certificates stay on for every domain on this server. An administrator can switch them off in the settings for domains and HTTPS.",
				Command: attention.ClientCommand + " settings ingress set --acme-enabled=false"})
		}
	}
	return out
}

func mailCertLeftText(left []mailCertLeft) string {
	var b strings.Builder
	for _, l := range left {
		b.WriteString(" " + l.Detail + " Command: " + l.Command)
	}
	return b.String()
}

func (rt *Router) mailCertRenewalViewOf(ctx context.Context, app string, st mailCertRenewal, supported bool) mailCertRenewalView {
	at := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		return &t
	}
	v := mailCertRenewalView{Supported: supported, AutoRenew: st.AutoRenew, RunID: st.RunID, Phase: st.Phase, Pending: st.Pending,
		InstalledAt: at(st.InstalledAt), NextTryAt: at(st.NextTryAt), NextOrderAt: at(st.NextOrderAt),
		FailureCode: st.FailureCode, FailureDetail: st.FailureDetail}
	if st.AutoRenew {
		v.NextRenewalAt = at(st.RenewsAt)
	}
	if t, ok := mailCertFailTexts[st.FailureCode]; ok {
		v.Failure, v.FailureNext = t.what, t.next
	}
	if !st.Pending && (st.FailureCode != "" || !st.AutoRenew) {
		v.LeftOn = rt.mailCertLeftOn(ctx, app, st)
	}
	return v
}

func mailCertFactsOf(source string, info mailcert.Info, now time.Time) *mailCertFacts {
	return &mailCertFacts{Source: source, Issuer: info.Issuer, NotAfter: info.NotAfter.Format(time.RFC3339),
		DaysLeft: info.DaysLeft(now), SelfSigned: info.SelfSigned, SHA256: info.SHA256}
}

// hash covers what the person decides on, not the wording of the checks, which can change between two looks.
func (p mailCertObtainPlan) hash() string {
	b, _ := json.Marshal(struct {
		App, Host, Email string
		AutoRenew, Root  bool
		Current, Held    string
		Changes          []mailCertChange
	}{p.App, p.Hostname, p.email, p.AutoRenew, p.NeedsRoot, factsSHA(p.Current), factsSHA(p.Held), p.Changes})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func factsSHA(f *mailCertFacts) string {
	if f == nil {
		return ""
	}
	return f.SHA256
}

func (p mailCertObtainPlan) blocker(ack []string) *certflow.Item {
	return firstBlocker(certflow.Result{Items: p.Checks}, ack)
}

// planMailCert works out what a request would change and whether it can work. It changes nothing.
func (rt *Router) planMailCert(r *http.Request, svc store.DesiredService, cfg mailcert.Config, st mailCertRenewal, req mailCertObtainRequest) (mailCertObtainPlan, error) {
	ctx, now := r.Context(), time.Now()
	_, host := mailNames(svc.Env)
	p := mailCertObtainPlan{App: svc.Name, Hostname: host, AutoRenew: req.AutoRenew == nil || *req.AutoRenew,
		Changes: []mailCertChange{}, Checks: []certflow.Item{}, RestartWindow: cfg.Window.String(), InWindow: cfg.Window.Contains(now)}
	change := func(code, before, after string) {
		if before != after {
			p.Changes = append(p.Changes, mailCertChange{Code: code, Before: before, After: after})
		}
	}
	fail := func(code, detail, fix string) {
		p.Checks = append(p.Checks, certflow.Item{Code: code, State: certflow.StateFail, Detail: detail, Fix: fix})
	}
	finish := func() (mailCertObtainPlan, error) {
		p.Ready = p.blocker(nil) == nil
		p.PlanHash = p.hash()
		return p, nil
	}
	served, servedErr := rt.mailCertServed(ctx, svc, cfg)
	if servedErr == nil {
		source := mailCertSource(svc.Env)
		if source == mailCertSourceUpload && st.Source != "" {
			source = st.Source
		}
		p.Current = mailCertFactsOf(source, served, now)
	}
	if !p.AutoRenew && st.AutoRenew {
		// Switching off must work even when nothing else does.
		p.off = true
		change(mailCertChangeAutoRenew, onOff(true), onOff(false))
		return finish()
	}

	if host == "" {
		fail(mailCertCheckHostname, "The mail app has no host name.", "Set MAIL_HOSTNAME on the mail app.")
		return finish()
	}
	if mailCertOwnFiles(svc.Env) != "" {
		fail(mailCertCheckOwnFiles, mailCertFailTexts[mailCertFailOwnFiles].what, mailCertFailTexts[mailCertFailOwnFiles].next)
	}
	if servedErr != nil {
		fail(mailCertCheckMailServer, "The mail server does not answer.", "Start the mail app, then try again.")
	} else {
		p.Checks = append(p.Checks, certflow.Item{Code: mailCertCheckMailServer, State: certflow.StatePass, Detail: "The mail server answers."})
	}
	owner, err := rt.attachDomainOwner(ctx, host)
	if err != nil {
		return p, err
	}
	p.attach = owner == ""
	if owner != "" && owner != svc.Name {
		fail(mailCertCheckOtherApp, host+" is already the web address of something else on this server.", "Give the mail server a host name of its own, or free this one first.")
	}
	if rt.domainTLSCert != nil {
		_, found, err := rt.domainTLSCert.GetDomainTLSCert(ctx, host)
		if err != nil {
			return p, err
		}
		if found {
			fail(mailCertCheckUploaded, "A certificate was uploaded for the web address "+host+", so none is ordered for it.", "Remove that certificate, or upload the same one for the mail server.")
		}
	}

	_, _, held, found, err := rt.heldMailCert(ctx, host, now)
	if err != nil {
		return p, err
	}
	if found {
		p.Held = mailCertFactsOf(mailCertSourceAutomatic, held, now)
	} else if err := rt.planMailCertOrder(r, svc, host, req.Email, &p); err != nil {
		return p, err
	}

	before, after := "", "new"
	if p.Current != nil {
		before = p.Current.Issuer + ", " + p.Current.NotAfter
	}
	if p.Held != nil {
		after = p.Held.Issuer + ", " + p.Held.NotAfter
	}
	replaces := p.Held == nil || p.Current == nil || p.Current.SHA256 != p.Held.SHA256
	if replaces {
		p.Changes = append(p.Changes, mailCertChange{Code: mailCertChangeCertificate, Before: before, After: after})
	}
	if p.attach {
		change(mailCertChangeAddress, "", "https://"+host)
	}
	change(mailCertChangePublic, onOff(!p.public), onOff(true))
	if p.replaceStored {
		change(mailCertChangeStored, "untrusted", "trusted")
	}
	change(mailCertChangeAutoRenew, onOff(st.AutoRenew), onOff(p.AutoRenew))
	if replaces {
		if rt.mailCertServesSystemMail(ctx, svc.Name) {
			change(mailCertChangeSystemMail, "old", "new")
		}
		restart := "window"
		if req.RestartNow || p.InWindow {
			restart = "now"
		}
		change(mailCertChangeRestart, "", restart)
	}
	p.NeedsRoot = p.public || p.replaceStored
	return finish()
}

// planMailCertOrder checks what must be true before the certificate authority is asked.
func (rt *Router) planMailCertOrder(r *http.Request, svc store.DesiredService, host, email string, p *mailCertObtainPlan) error {
	ctx := r.Context()
	s, err := rt.ingressSettings.GetIngressSettings(ctx)
	if err != nil {
		return err
	}
	p.public = !s.EffectiveACMEEnabled() || isStagingDirectory(s.ACMEDirectoryURL)
	rows, err := rt.certTruthRows(ctx, time.Now())
	if err != nil {
		return err
	}
	stored := false
	for _, c := range rows {
		if !strings.EqualFold(c.Info.Domain, host) {
			continue
		}
		stored = true
		if wrongIssuerFor(c.Kind, false) {
			p.replaceStored = true
		}
	}
	if !stored || p.replaceStored {
		// The proxy orders no certificate for a name that a wildcard it manages covers already.
		wild, err := rt.statusWildcardCert(ctx, host)
		if err != nil {
			return err
		}
		if wild != nil && wild.Used {
			p.Checks = append(p.Checks, certflow.Item{Code: mailCertCheckWildcard, State: certflow.StateFail,
				Detail: "A wildcard certificate of this server covers " + host + " already, so no separate one can be ordered for it.",
				Fix:    "Upload a certificate for " + host + " instead."})
		}
	}
	facts := rt.doctorFacts(ctx, &svc, host, rt.heldBackDomains(ctx))
	publicCertDoctorFacts(s)(&facts)
	probes := domaindoctor.DefaultProbes()
	if rt.traffic != nil && rt.traffic.doctorProbes != nil {
		probes = *rt.traffic.doctorProbes
	}
	rep := domaindoctor.RunStream(ctx, facts, probes, domaindoctor.Options{
		Timeout:        envDuration(envDomainDoctorTimeout, defaultDomainDoctorTimeout),
		ProbeTimeout:   envDuration(envDomainDoctorProbeTimeout, defaultDomainDoctorProbe),
		ExpiryWarnDays: envInt(envTrafficCertExpiryDays, defaultTrafficCertDays),
	}, nil)
	res, status, msg := rt.certPreflightFromReport(r, host, email, false, s, rep)
	if status != 0 {
		return errors.New(msg)
	}
	p.email = res.Email
	root := rt.callerIsRoot(r)
	if root && p.public {
		p.Email = res.Email
	}
	for _, it := range res.Items {
		switch {
		case it.Code == certflow.CodeEmail && !p.public:
			// The contact is already set for the whole server.
			continue
		case it.Code == certflow.CodeEmail && !root && it.State == certflow.StatePass:
			it.Detail = "A contact address is set."
		case it.Code == certflow.CodePorts && !root && it.State == certflow.StateFail:
			// The full text can name another app that holds the port.
			it.Detail, it.Fix = "Port 80 of this server does not answer for "+host+".", "Ask an administrator to open port 80 of this server."
		}
		p.Checks = append(p.Checks, it)
	}
	for _, c := range rep.Checks {
		if c.ID == domaindoctor.IDDNSProxied && (c.State == domaindoctor.StateFail || c.State == domaindoctor.StateWarn) {
			p.Checks = append(p.Checks, certflow.Item{Code: mailCertCheckProxied, State: certflow.StateFail,
				Detail: host + " is behind a web proxy, and mail cannot pass one.", Fix: "Set the DNS record of " + host + " to DNS only."})
		}
	}
	if svc.NodeID != "" && !rt.usesDNS01(ctx, host) {
		p.Checks = append(p.Checks, certflow.Item{Code: mailCertCheckOtherNode, State: certflow.StateFail,
			Detail: "The mail app runs on another server, so the certificate authority cannot check " + host + " over port 80 of this one.",
			Fix:    "Connect the DNS provider of this domain and use DNS checks for certificates, or upload a certificate."})
	}
	return nil
}

func (rt *Router) refuseMailCertAgent(w http.ResponseWriter, r *http.Request) bool {
	agent := agentNameFrom(r.Context()) != ""
	if !agent {
		rec, err := rt.callerTokenRecord(r)
		if err != nil {
			rt.internalError(w, "api: mail cert obtain: resolve token", err)
			return true
		}
		agent = rec != nil && rec.AgentName != ""
	}
	if agent {
		writeError(w, http.StatusForbidden, "agent tokens cannot change the mail certificate, ask a person to do it")
	}
	return agent
}

// handleMailCertObtain plans or starts a free certificate for the mail server and its automatic renewal.
// The answer comes at once; GET /api/v1/mail/cert shows how the run with the returned run_id ends.
func (rt *Router) handleMailCertObtain(w http.ResponseWriter, r *http.Request) {
	cfg, err := mailcert.ConfigFromEnv(os.LookupEnv)
	if err != nil {
		rt.internalError(w, "api: mail cert obtain: read settings failed", err)
		return
	}
	var req mailCertObtainRequest
	if err := decodeJSONBodyLimit(r, &req, mailCertObtainBodyLimit); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if rt.refuseMailCertAgent(w, r) || !rt.authorizeMailApp(w, r, req.App) {
		return
	}
	if rt.mail.demo != nil {
		writeCodedError(w, http.StatusConflict, errCodeMailCertDemo, "this is demo data, so there is no mail server to get a certificate for")
		return
	}
	svc, found, err := rt.pickMailApp(r, req.App)
	if err != nil {
		rt.internalError(w, "api: mail cert obtain: list services failed", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "no mail app is installed, install the mail-mox template first")
		return
	}
	// Without a named app the best ranked one was picked, so it is checked by name too.
	if !rt.authorizeMailApp(w, r, svc.Name) {
		return
	}
	st, supported, err := rt.loadMailCertRenewal(r.Context(), svc.Name)
	if err != nil {
		rt.internalError(w, "api: mail cert obtain: load state failed", err, slog.String("name", svc.Name))
		return
	}
	if !supported {
		writeCodedError(w, http.StatusNotImplemented, errCodeMailCertNoKey, msgTLSCertNoMasterKey)
		return
	}
	if req.DryRun {
		plan, err := rt.planMailCert(r, svc, cfg, st, req)
		if err != nil {
			rt.internalError(w, "api: mail cert obtain: plan failed", err, slog.String("name", svc.Name))
			return
		}
		writeJSON(w, http.StatusOK, plan)
		return
	}
	if req.PlanHash == "" {
		writeError(w, http.StatusBadRequest, "plan_hash is required: ask with dry_run first and send back the plan_hash you were shown")
		return
	}
	if rt.refuseIfProtected(w, r, svc.Name) {
		return
	}
	reason, err := rt.protectedRestartReason(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: mail cert obtain: check pending changes failed", err, slog.String("name", svc.Name))
		return
	}
	if reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	byType, byID, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: mail cert obtain: resolve caller", err)
		return
	}
	if ok, err := rt.requesterMayStillDeploy(r.Context(), svc.Name, byType, byID, true, false); err != nil {
		rt.internalError(w, "api: mail cert obtain: check access failed", err)
		return
	} else if !ok {
		writeError(w, http.StatusForbidden, "you may not restart this mail app")
		return
	}
	if _, ok := rt.stepUpOwner(w, r, req.StepUp, mailCertStepUpApp+":"+svc.Name, "let this server renew the mail certificate", "renewing the mail certificate"); !ok {
		return
	}
	unlock, ok := rt.lockMailCert(svc.Name)
	if !ok {
		writeCodedError(w, http.StatusConflict, errCodeMailCertRunning, "the mail certificate is being checked or changed right now, try again in a minute")
		return
	}
	st, ok = rt.startMailCertRun(w, r, svc.Name, cfg, req, byType, byID)
	unlock()
	if !ok {
		return
	}
	msg, view := "Started. The certificate is installed as soon as it is there.", rt.mailCertRenewalViewOf(r.Context(), svc.Name, st, true)
	if !st.Pending {
		msg = "Automatic renewal is off. The current certificate stays in use until it ends." + mailCertLeftText(view.LeftOn)
	} else {
		rt.mail.queueMu.Lock()
		ctx := rt.mail.queueCtx
		rt.mail.queueMu.Unlock()
		if ctx != nil {
			go rt.followMailCert(ctx, svc.Name, st.RunID, cfg.PollInterval)
		}
	}
	writeJSON(w, http.StatusAccepted, mailCertObtainResponse{App: svc.Name, RunID: st.RunID, Message: msg, Renewal: view})
}

// startMailCertRun compares the plan with the one the person saw, then applies it. The caller holds the certificate lock.
func (rt *Router) startMailCertRun(w http.ResponseWriter, r *http.Request, app string, cfg mailcert.Config, req mailCertObtainRequest, byType, byID string) (mailCertRenewal, bool) {
	ctx, now := r.Context(), time.Now()
	fresh, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		rt.internalError(w, "api: mail cert obtain: load app failed", err, slog.String("name", app))
		return mailCertRenewal{}, false
	}
	svc := *fresh
	st, _, err := rt.loadMailCertRenewal(ctx, app)
	if err != nil {
		rt.internalError(w, "api: mail cert obtain: load state failed", err, slog.String("name", app))
		return st, false
	}
	plan, err := rt.planMailCert(r, svc, cfg, st, req)
	if err != nil {
		rt.internalError(w, "api: mail cert obtain: plan failed", err, slog.String("name", app))
		return st, false
	}
	if plan.PlanHash != req.PlanHash {
		writeCodedError(w, http.StatusConflict, errCodeMailCertPlanChanged, "something changed since you looked, check the plan again")
		return st, false
	}
	detail := map[string]any{"app": app, "host": plan.Hostname, "auto_renew": plan.AutoRenew}
	if plan.off {
		st.AutoRenew, st.Pending, st.RestartNow = false, false, false
		st.FailureCode, st.FailureDetail, st.NextTryAt, st.Failures = "", "", time.Time{}, 0
		if err := rt.saveMailCertRenewal(ctx, app, st); err != nil {
			rt.internalError(w, "api: mail cert obtain: save state failed", err, slog.String("name", app))
			return st, false
		}
		rt.auditMailCert(r, "mail.cert.auto_renew_off", detail)
		return st, true
	}
	if st.Pending && st.Phase != mailCertScheduled {
		writeCodedError(w, http.StatusConflict, errCodeMailCertRunning, "a certificate is already on its way for this mail server")
		return st, false
	}
	if b := plan.blocker(req.Acknowledge); b != nil {
		writeCodedError(w, http.StatusConflict, errCodeMailCertBlocked, strings.TrimSpace(b.Detail+" "+b.Fix))
		return st, false
	}
	if plan.Held == nil && rt.mailCertWaiting(ctx, st.NextOrderAt, now) {
		w.Header().Set("Retry-After", strconv.Itoa(int(st.NextOrderAt.Sub(now).Seconds())+1))
		writeCodedError(w, http.StatusTooManyRequests, errCodeMailCertWait,
			"the last order failed, so the next one may start at "+st.NextOrderAt.UTC().Format("15:04 on 2 January 2006")+" UTC")
		return st, false
	}
	if plan.NeedsRoot && !rt.callerIsRoot(r) {
		writeCodedError(w, http.StatusForbidden, errCodeMailCertNeedsRoot, "free certificates are switched off for this server, ask an administrator to start this")
		return st, false
	}
	if plan.attach && !rt.requireAppWrite(w, r, app) {
		return st, false
	}
	next := mailCertRenewal{
		RunID: rand.Text(), AutoRenew: plan.AutoRenew, Host: plan.Hostname, Phase: mailCertOrdering, Pending: true,
		ByType: byType, ByID: byID, RequestedAt: now.UTC(), RestartNow: req.RestartNow,
		Source: st.Source, InstalledSHA256: st.InstalledSHA256, InstalledAt: st.InstalledAt, RenewsAt: st.RenewsAt,
		OrderFailures: st.OrderFailures, NextOrderAt: st.NextOrderAt,
		AddedAddress: plan.attach || (st.AddedAddress && st.Host == plan.Hostname), SwitchedPublic: plan.public || st.SwitchedPublic,
	}
	// The run is stored and audited before anything changes, so a stop in between leaves a trace that names it.
	if err := rt.saveMailCertRenewal(ctx, app, next); err != nil {
		rt.internalError(w, "api: mail cert obtain: save state failed", err, slog.String("name", app))
		return st, false
	}
	detail["run_id"], detail["adds_web_address"], detail["switches_public_certs_on"] = next.RunID, plan.attach, plan.public
	rt.auditMailCert(r, "mail.cert.requested", detail)
	// From here on a closed browser must not leave the work half done.
	r = r.WithContext(context.WithoutCancel(ctx))
	code, msg := rt.applyMailCertPlan(r, app, plan, &next)
	if msg == "" {
		return next, true
	}
	left := rt.mailCertLeftOn(r.Context(), app, next)
	codes := make([]string, 0, len(left))
	for _, l := range left {
		codes = append(codes, l.Code)
	}
	if plan.attach && next.AddedAddress {
		// The state names the address that stays, so the host goes with it.
		st.Host, st.AddedAddress = next.Host, true
	}
	st.SwitchedPublic = slices.Contains(codes, mailCertChangePublic)
	if err := rt.saveMailCertRenewal(ctx, app, st); err != nil {
		rt.logger.Error("api: mail cert obtain: restore state failed", slog.String("name", app), slog.String("error", err.Error()))
	}
	detail["reason"], detail["left_on"] = msg, codes
	rt.auditMailCert(r, "mail.cert.request_failed", detail)
	writeError(w, code, msg+mailCertLeftText(left))
	return st, false
}

// applyMailCertPlan adds the web address and starts the order. When that fails it removes the address again and
// leaves in run only what is still switched on.
func (rt *Router) applyMailCertPlan(r *http.Request, app string, plan mailCertObtainPlan, run *mailCertRenewal) (status int, msg string) {
	ctx := r.Context()
	wasPublic := run.SwitchedPublic && !plan.public
	off := wwwPolicyOff
	// Only this one name changes: no DNS record, no www twin, no proxy route.
	edit := func(verb string) (int, string) {
		code, msg := rt.editAppDomainsInternal(r, app, map[string]any{verb: []string{plan.Hostname}, "dns": dnsModeOff,
			"automation": domainAutomationOverride{AutoDNS: ptrTo(false), AutoProxyRoute: ptrTo(false), WWWPolicy: &off,
				AttachWWWCounterpart: ptrTo(false), WildcardForBaseDomain: ptrTo(false)}})
		if code != http.StatusOK && msg == "" {
			msg = "the web address of the mail app could not be changed"
		}
		return code, msg
	}
	if plan.attach {
		if code, msg := edit("add"); code != http.StatusOK {
			run.AddedAddress, run.SwitchedPublic = false, wasPublic
			return code, msg
		}
	}
	if plan.Held != nil {
		return http.StatusOK, ""
	}
	err := rt.orderMailCert(ctx, plan)
	if err == nil {
		return http.StatusOK, ""
	}
	rt.logger.Error("api: mail cert obtain: order failed", slog.String("name", app), slog.String("error", err.Error()))
	if plan.attach {
		if code, msg := edit("remove"); code == http.StatusOK {
			run.AddedAddress = false
		} else {
			rt.logger.Error("api: mail cert obtain: remove the added web address failed", slog.String("name", app), slog.String("error", msg))
		}
	}
	return http.StatusInternalServerError, "The certificate could not be ordered. The mail server keeps the one it has."
}

// orderMailCert lets the ingress order the certificate once. An order that already runs is left alone.
func (rt *Router) orderMailCert(ctx context.Context, plan mailCertObtainPlan) error {
	if plan.public {
		return rt.applyPublicCert(ctx, plan.Hostname, plan.email, false)
	}
	if plan.replaceStored {
		if _, err := alerting.DeleteCertificateForDomain(ctx, rt.certs, rt.certs, plan.Hostname); err != nil {
			return err
		}
	} else if !plan.attach {
		cs, err := rt.domainCertStatus(ctx, plan.Hostname)
		if err != nil {
			return err
		}
		if cs.State == certFlowPending {
			return nil
		}
	}
	ingress.DefaultACMEFailures().Clear(plan.Hostname)
	rt.certLedger.MarkStarted(plan.Hostname, time.Now())
	rt.nudgeReconciler()
	return nil
}
