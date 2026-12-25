package api

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cutoververify"
	"github.com/glincker/levelrail/internal/domaindoctor"
	"github.com/glincker/levelrail/internal/domainmove"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type moveSettings struct {
	groupSize, maxHosts int
	timeout, poll       time.Duration
}

func (rt *Router) moveRuntime() *runtimesettings.Service {
	// ref: 365f7e8cd51b
	if rt.runtimeSettings != nil {
		return rt.runtimeSettings
	}
	return runtimesettings.New(nil, func(string) (string, bool) { return "", false })
}

func (rt *Router) moveSettings(ctx context.Context) moveSettings {
	svc := rt.moveRuntime()
	return moveSettings{
		groupSize: max(1, svc.Int(ctx, runtimesettings.KeyDomainMovesGroupSize)),
		maxHosts:  max(1, svc.Int(ctx, runtimesettings.KeyDomainMovesMaxHosts)),
		timeout:   svc.Duration(ctx, runtimesettings.KeyDomainMovesServeTimeout),
		poll:      max(svc.Duration(ctx, runtimesettings.KeyDomainMovesPollInterval), 10*time.Millisecond),
	}
}

// Audit action names of the steps a move takes in one app.
const (
	auditMoveHostAdded   = "domain_move.host_added"
	auditMoveHostRemoved = "domain_move.host_removed"
	auditMoveRedirect    = "domain_move.redirect_set"
	auditMoveNoRedirect  = "domain_move.redirect_cleared"
	auditMoveVariables   = "domain_move.variables_changed"
	auditMoveRestored    = "domain_move.variables_restored"
	auditMoveRestart     = "domain_move.app_restarted"
)

// moveRun is one job: the record it writes and the signed-in request it acts as.
type moveRun struct {
	rt  *Router
	r   *http.Request
	st  domainMoveStore
	rec *domainmove.Record
	// actor is resolved once at the start, since a sign-in that ends mid run would empty it.
	actor accessActor
}

func (rt *Router) newMoveRun(r *http.Request, st domainMoveStore, rec *domainmove.Record) *moveRun {
	return &moveRun{rt: rt, r: r, st: st, rec: rec, actor: rt.accessActor(r)}
}

// moveStep is one change in one app, as the audit log names it.
type moveStep struct {
	action, method, app string
	// path is the app route the step stands for, below /api/v1/apps/{name}.
	path, domain string
	variables    []string
}

func (j *moveRun) save() {
	if err := j.rt.saveDomainMove(j.r.Context(), j.st, j.rec); err != nil {
		j.rt.logger.Error("api: save domain move failed", slog.String("move_id", j.rec.Move.ID), slog.String("error", err.Error()))
	}
}

// refused is why the caller may no longer change app, empty when they still may.
func (j *moveRun) refused(app string) string {
	ctx := j.r.Context()
	if _, _, _, err := j.rt.resolveCaller(ctx, j.r); err != nil {
		return domainmove.ReasonSignIn
	}
	for _, ability := range []string{AbilityWrite, AbilityDeploy} {
		ok, err := j.rt.moveMay(j.r, ability, app)
		if err != nil || !ok || !j.rt.stillAuthorized(ctx, j.r, ability, "app:"+app) {
			return domainmove.ReasonNoRights
		}
	}
	if j.rt.appLockError(ctx, app) != nil {
		return domainmove.ReasonLocked
	}
	return ""
}

// request is the caller's request as step's own route would see it.
func (j *moveRun) request(step moveStep) *http.Request {
	req := j.r.Clone(j.r.Context())
	req.Method = step.method
	req.URL.Path, req.URL.RawPath, req.URL.RawQuery = appReadBasePath+step.app+step.path, "", ""
	req.SetPathValue("name", step.app)
	req.SetPathValue("domain", step.domain)
	return req
}

func (j *moveRun) auditDetail(step moveStep, refused string) map[string]string {
	detail := map[string]string{"move": j.rec.Move.ID}
	for k, v := range map[string]string{"domain": step.domain, "variables": strings.Join(step.variables, ","), "refused": refused} {
		if v != "" {
			detail[k] = v
		}
	}
	return detail
}

// stop records that step was not taken.
func (j *moveRun) stop(step moveStep, reason string) {
	detail, _ := json.Marshal(j.auditDetail(step, reason))
	j.rt.recordAuditDetail(j.r.Context(), j.request(step), AbilityWrite, j.actor.kind, j.actor.id, j.actor.name, http.StatusForbidden, "", step.action, string(detail))
}

// stopped is refused for one step, with an audit row when it is.
func (j *moveRun) stopped(step moveStep) string {
	why := j.refused(step.app)
	if why != "" {
		j.stop(step, why)
	}
	return why
}

// call runs an existing handler as the caller, so its validation and locks stay in one place. The caller,
// the domain claim rules and the audit row, which the route middleware adds, are fresh for each step.
func (j *moveRun) call(h http.HandlerFunc, step moveStep, body any) (reason, detail string) {
	if why := j.stopped(step); why != "" {
		return why, ""
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return domainmove.ReasonRequest, err.Error()
	}
	req := j.request(step)
	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.ContentLength = int64(len(raw))
	buf := &overviewBufferedResponse{header: http.Header{}, status: http.StatusOK}
	j.rt.callAudited(buf, req, AbilityWrite, j.actor.kind, j.actor.id, j.actor.name, func(w http.ResponseWriter, r *http.Request) {
		if sr, ok := w.(*statusRecorder); ok {
			sr.auditAction = step.action
		}
		setAuditDetail(w, j.auditDetail(step, ""))
		j.rt.withDomainClaimCaller(h)(w, r)
	})
	if buf.status < http.StatusMultipleChoices {
		return "", ""
	}
	var out struct {
		Error any `json:"error"`
	}
	_ = json.Unmarshal(buf.body.Bytes(), &out)
	if out.Error != nil {
		detail = fmt.Sprint(out.Error)
	}
	return domainmove.ReasonRequest, detail
}

// loadWrite opens what the move wrote in app; found is false once the values are gone.
func (j *moveRun) loadWrite(app string) (w domainmove.Write, found bool, err error) {
	before, after, found, err := j.st.GetDomainMoveValues(j.r.Context(), j.rec.Move.ID, app)
	if err != nil || !found {
		return w, false, err
	}
	sealer := j.rt.moveSealer()
	if sealer == nil {
		return w, false, errors.New("no master key is loaded")
	}
	if err := secrets.AppNamespace(app); err != nil {
		return w, false, err
	}
	if w.Before, err = sealer.OpenEnvRevision(app, before); err != nil {
		return w, false, err
	}
	if w.After, err = sealer.OpenEnvRevision(app, after); err != nil {
		return w, false, err
	}
	return w, true, nil
}

func (j *moveRun) keepWrite(app string, w domainmove.Write) error {
	sealer := j.rt.moveSealer()
	if sealer == nil {
		return errors.New("no master key is loaded")
	}
	if err := secrets.AppNamespace(app); err != nil {
		return err
	}
	before, err := sealer.SealEnvRevision(app, w.Before)
	if err != nil {
		return err
	}
	after, err := sealer.SealEnvRevision(app, w.After)
	if err != nil {
		return err
	}
	if len(before) == 0 || len(after) == 0 {
		return errors.New("no master key is loaded")
	}
	if err := j.st.SaveDomainMoveValues(j.r.Context(), j.rec.Move.ID, app, before, after, time.Now()); err != nil {
		return err
	}
	j.rec.Wrote[app] = true
	j.save()
	return nil
}

func (j *moveRun) dropWrite(app string) {
	if err := j.st.DeleteDomainMoveValues(j.r.Context(), j.rec.Move.ID, app); err != nil {
		j.rt.logger.Error("api: domain move: drop kept values failed", slog.String("move_id", j.rec.Move.ID), slog.String("app", app), slog.String("error", err.Error()))
	}
	delete(j.rec.Wrote, app)
	j.save()
}

func (rt *Router) runDomainMove(r *http.Request, st domainMoveStore, rec *domainmove.Record) {
	j := rt.newMoveRun(r, st, rec)
	j.addHosts()
	j.moveVariables()
	j.redirectHosts()
	rec.Move.Status = domainmove.Finished(rec.Move)
	j.save()
}

func (j *moveRun) failHost(h *domainmove.HostState, state, reason, detail string) {
	h.State, h.Reason, h.Detail = state, reason, detail
	j.rt.logger.Warn("api: domain move host stopped", slog.String("move_id", j.rec.Move.ID), slog.String("app", h.App), slog.String("domain", h.New), slog.String("reason", reason))
}

// addHosts attaches new hosts a few at a time and waits for each group to serve.
func (j *moveRun) addHosts() {
	ctx := j.r.Context()
	var todo []int
	for i, h := range j.rec.Move.Hosts {
		if h.State == domainmove.StatePending || h.State == domainmove.StateWaiting || h.State == domainmove.StateFailed || h.State == domainmove.StateAdded {
			todo = append(todo, i)
		}
	}
	for group := range slices.Chunk(todo, j.rt.moveSettings(ctx).groupSize) {
		var waiting []*domainmove.HostState
		old := map[string]int{}
		for _, i := range group {
			h := &j.rec.Move.Hosts[i]
			// The old host still serves here, so this is the answer the new one is compared with.
			if rep, ok := j.rt.moveVerify(ctx, h.Old); ok {
				if status, _, served := moveServed(rep); served {
					old[h.Old] = status
				}
			}
			if j.addHost(h) {
				waiting = append(waiting, h)
			}
			j.save()
		}
		j.waitServing(waiting, old)
		j.save()
	}
}

func addHostStep(h *domainmove.HostState) moveStep {
	return moveStep{action: auditMoveHostAdded, method: http.MethodPatch, app: h.App, path: "/domains", domain: h.New}
}

// addHost attaches one new host with its protection and lets it be served only while that still holds.
func (j *moveRun) addHost(h *domainmove.HostState) bool {
	ctx := j.r.Context()
	if why := j.stopped(addHostStep(h)); why != "" {
		j.failHost(h, domainmove.StateFailed, why, "")
		return false
	}
	svc, err := j.rt.apps.GetDesiredService(ctx, h.App)
	if err != nil {
		j.failHost(h, domainmove.StateFailed, domainmove.ReasonRequest, "the app could not be read")
		return false
	}
	attached := slices.ContainsFunc(svc.Domains, func(d string) bool { return strings.EqualFold(d, h.New) })
	if !attached && !j.attachHost(h) {
		return false
	}
	reason, detail := domainmove.ReasonFirewallState, ""
	if err := j.rt.RefreshEdgeFirewallHosts(ctx); err != nil {
		j.rt.logger.Error("api: domain move: refresh firewall hosts failed", slog.String("domain", h.New), slog.String("error", err.Error()))
	} else {
		reason, detail = j.hostDrift(h)
	}
	if reason == "" {
		h.State, h.Reason, h.Detail = domainmove.StateAdded, "", ""
		return true
	}
	j.stop(addHostStep(h), reason)
	if h.Added {
		// The move's own name never passed the checks, so it does not stay attached with less protection.
		if left, _ := j.detachHost(h); left != "" {
			detail = strings.TrimSpace(detail + " " + h.New + " could not be removed again")
		}
	}
	j.failHost(h, domainmove.StateFailed, reason, detail)
	return false
}

// hostDrift is why the new host may no longer stand in for the old one: a safeguard began or their protection differs.
func (j *moveRun) hostDrift(h *domainmove.HostState) (reason, detail string) {
	rt, ctx := j.rt, j.r.Context()
	if rt.appLockError(ctx, h.App) != nil {
		return domainmove.ReasonLocked, ""
	}
	if frozen, _, err := rt.freezeCheck(ctx, h.App); err != nil || frozen {
		return domainmove.ReasonFrozen, ""
	}
	if why := rt.moveFirewallReason(ctx, h.Old); why != "" {
		return why, ""
	}
	protected, err := j.st.ActiveHubProtectedHosts(ctx)
	if err != nil {
		return domainmove.ReasonRequest, "the provider access rules could not be read"
	}
	if slices.ContainsFunc(protected, func(d string) bool { return strings.EqualFold(d, h.Old) }) {
		return domainmove.ReasonProviderAccess, ""
	}
	old, err := j.st.DomainSettings(ctx, h.Old)
	if err != nil {
		return domainmove.ReasonRequest, "the settings of " + h.Old + " could not be read"
	}
	next, err := j.st.DomainSettings(ctx, h.New)
	if err != nil {
		return domainmove.ReasonRequest, "the settings of " + h.New + " could not be read"
	}
	if !sameProtection(old, next, h.Reach) || (h.Added && slices.Contains(h.Copies, moveTableBasicAuth) && !rt.samePassword(ctx, h)) {
		return domainmove.ReasonNewDiffers, ""
	}
	return "", ""
}

// samePassword reports whether the copied password still is the one of the old host. Unreadable counts as different.
func (rt *Router) samePassword(ctx context.Context, h *domainmove.HostState) bool {
	if rt.secrets == nil {
		return false
	}
	old, err := rt.secrets.Resolve(ctx, store.DomainBasicAuthSecretsKey(h.Old), store.DomainBasicAuthPasswordEnvKey)
	if err != nil {
		return false
	}
	next, err := rt.secrets.Resolve(ctx, store.DomainBasicAuthSecretsKey(h.New), store.DomainBasicAuthPasswordEnvKey)
	return err == nil && subtle.ConstantTimeCompare([]byte(old), []byte(next)) == 1
}

// primeFirewall tells the running firewall about the new host first, so rules of the app cover its first request.
func (j *moveRun) primeFirewall(h *domainmove.HostState) error {
	fw := &j.rt.edgeFW
	byApp, err := fw.store.ListEdgeFirewallAppHosts(j.r.Context())
	if err != nil {
		return err
	}
	byApp[h.App] = append(byApp[h.App], h.New)
	fw.engine.SetAppHosts(byApp)
	return nil
}

// detachHost takes a host the move added off its app, with the password copy made for it.
func (j *moveRun) detachHost(h *domainmove.HostState) (reason, detail string) {
	rt := j.rt
	step := moveStep{action: auditMoveHostRemoved, method: http.MethodPatch, app: h.App, path: "/domains", domain: h.New}
	if reason, detail = j.call(rt.handleEditAppDomains, step, editDomainsRequest{Remove: []string{h.New}}); reason != "" {
		return reason, detail
	}
	if copier := rt.domainBasicAuthSecrets; copier != nil && slices.Contains(h.Copies, moveTableBasicAuth) {
		if err := copier.DeleteAll(j.r.Context(), store.DomainBasicAuthSecretsKey(h.New)); err != nil {
			rt.logger.Error("api: domain move: drop copied password failed", slog.String("domain", h.New), slog.String("error", err.Error()))
		}
	}
	h.Added = false
	return "", ""
}

// attachHost adds the new host to the app after checking that the confirmed plan still holds.
func (j *moveRun) attachHost(h *domainmove.HostState) bool {
	rt, ctx := j.rt, j.r.Context()
	plan, err := rt.planDomainMove(j.r, j.st, domainmove.PlanRequest{From: j.rec.Move.From, To: j.rec.Move.To, Apps: j.rec.Selected})
	if err != nil {
		j.failHost(h, domainmove.StateFailed, domainmove.ReasonRequest, "the app could not be checked again")
		return false
	}
	i := slices.IndexFunc(plan.Hosts, func(p domainmove.HostPlan) bool { return p.App == h.App && p.Old == h.Old })
	switch {
	case i < 0:
		j.failHost(h, domainmove.StateFailed, domainmove.ReasonChanged, "")
		return false
	case len(plan.Hosts[i].Blockers) > 0:
		j.stop(addHostStep(h), plan.Hosts[i].Blockers[0])
		j.failHost(h, domainmove.StateFailed, plan.Hosts[i].Blockers[0], "")
		return false
	case plan.Hosts[i].Fingerprint != h.Fingerprint:
		j.failHost(h, domainmove.StateFailed, domainmove.ReasonChanged, "the settings of "+h.Old+" changed")
		return false
	}
	if slices.Contains(h.Copies, moveTableBasicAuth) {
		copier, ok := rt.domainBasicAuthSecrets.(namespaceCopier)
		if !ok {
			j.failHost(h, domainmove.StateFailed, domainmove.ReasonSecretCopy, "")
			return false
		}
		if err := copier.CopyNamespace(ctx, store.DomainBasicAuthSecretsKey(h.Old), store.DomainBasicAuthSecretsKey(h.New)); err != nil {
			rt.logger.Error("api: domain move: copy password failed", slog.String("domain", h.New), slog.String("error", err.Error()))
			j.failHost(h, domainmove.StateFailed, domainmove.ReasonSecretCopy, "")
			return false
		}
	}
	if err := j.primeFirewall(h); err != nil {
		rt.logger.Error("api: domain move: prepare firewall failed", slog.String("domain", h.New), slog.String("error", err.Error()))
		j.failHost(h, domainmove.StateFailed, domainmove.ReasonFirewallState, "")
		return false
	}
	// Saved first, so an undo after a crash still knows this host is the move's.
	h.Added = true
	j.save()
	cp := store.DomainSettingsCopy{From: map[string]string{h.New: h.Old}, Reach: map[string]string{h.New: h.Reach}}
	saved := j.r
	j.r = j.r.WithContext(store.WithDomainSettingsCopy(ctx, cp))
	off, never := false, wwwPolicyOff
	reason, detail := j.call(rt.handleEditAppDomains, addHostStep(h), editDomainsRequest{
		Add: []string{h.New}, Automation: &domainAutomationOverride{AttachWWWCounterpart: &off, WWWPolicy: &never},
	})
	j.r = saved
	if reason != "" {
		h.Added = false
		j.failHost(h, domainmove.StateFailed, reason, detail)
		return false
	}
	return true
}

// moveVerify asks a name the same questions the cutover verifier does.
func (rt *Router) moveVerify(ctx context.Context, domain string) (cutoververify.Report, bool) {
	cv := rt.cutoverVerifySettings(ctx)
	server := rt.moveServerIPs(ctx)
	if len(server) == 0 {
		return cutoververify.Report{}, false
	}
	d := cutoververify.Deps{Resolver: rt.domainAuto.verify.resolver, Prober: rt.domainAuto.verify.prober, IsProxyIP: domaindoctor.IsCloudflareIP}
	if d.Resolver == nil {
		d.Resolver = hostResolver{lookup: rt.lookupHost}
	}
	if d.Prober == nil {
		port := defaultDoctorHTTPSPort
		if s, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil && s.PublicLinkPort() != 0 {
			port = s.PublicLinkPort()
		}
		d.Prober = cutoververify.NetProber{Timeout: cv.Timeout, HTTPSPort: port}
	}
	vctx, cancel := context.WithTimeout(ctx, cv.Timeout*4)
	defer cancel()
	return cutoververify.Verify(vctx, d, domain, server, cutoververify.Options{
		CertWarnDays: cv.CertWarnDays, CertFailDays: cv.CertFailDays, SlowTTFB: cv.SlowTTFB, HSTSMinAge: cv.HSTSMinAge,
	}), true
}

// moveServed reports the HTTPS status, whether DNS points straight here, and whether the name serves.
func moveServed(rep cutoververify.Report) (status int, dnsHere, served bool) {
	passed := 0
	for _, l := range rep.Lines {
		if l.ID == cutoververify.LineDNS {
			dnsHere = l.Verdict == cutoververify.Pass
		}
		if l.ID != cutoververify.LineCertificate && l.ID != cutoververify.LineResponse {
			continue
		}
		if l.Verdict == cutoververify.Fail || strings.HasPrefix(l.Detail, "not checked") {
			return 0, dnsHere, false
		}
		passed++
		if l.ID == cutoververify.LineResponse {
			_, _ = fmt.Sscanf(l.Detail, "status %d", &status)
		}
	}
	return status, dnsHere, passed == 2 && status > 0
}

// guardedAnswer reports a status an access rule may have given instead of the app.
func guardedAnswer(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status/100 == 3
}

// serves checks one new host once. strict also wants the same class of answer as the old host gave.
func (j *moveRun) serves(ctx context.Context, host string, oldStatus int, strict bool) (reason, detail string) {
	rep, ok := j.rt.moveVerify(ctx, host)
	if !ok {
		return domainmove.ReasonNotServing, "this server's public address is not known"
	}
	status, dnsHere, served := moveServed(rep)
	switch {
	case !served:
		return domainmove.ReasonNotServing, rep.Summary
	case !dnsHere && !j.rec.AllowProxied:
		return domainmove.ReasonProxied, rep.Summary
	case guardedAnswer(oldStatus) && status != oldStatus, strict && oldStatus > 0 && status/100 != oldStatus/100:
		return domainmove.ReasonAnswerDiffer, fmt.Sprintf("the new host answers %d, the old one %d", status, oldStatus)
	}
	return "", ""
}

func (j *moveRun) waitServing(hosts []*domainmove.HostState, old map[string]int) {
	if len(hosts) == 0 {
		return
	}
	s := j.rt.moveSettings(j.r.Context())
	ctx, cancel := context.WithTimeout(j.r.Context(), s.timeout)
	defer cancel()
	for {
		var left []*domainmove.HostState
		for _, h := range hosts {
			reason, detail := j.serves(ctx, h.New, old[h.Old], false)
			if reason == "" {
				h.State, h.Reason, h.Detail = domainmove.StateServed, "", ""
				continue
			}
			h.Reason, h.Detail = reason, detail
			left = append(left, h)
		}
		j.save()
		if hosts = left; len(hosts) == 0 {
			return
		}
		select {
		case <-ctx.Done():
			for _, h := range hosts {
				j.failHost(h, domainmove.StateWaiting, h.Reason, h.Detail)
			}
			return
		case <-time.After(s.poll):
		}
	}
}

func servingHost(state string) bool {
	return state == domainmove.StateServed || state == domainmove.StateKept || state == domainmove.StateDone
}

func (j *moveRun) pairs() []domainmove.Pair {
	var out []domainmove.Pair
	for _, h := range j.rec.Move.Hosts {
		if servingHost(h.State) {
			out = append(out, domainmove.Pair{Old: h.Old, New: h.New})
		}
	}
	return out
}

// moveVariables rewrites each app once every host it names serves on the new name.
func (j *moveRun) moveVariables() {
	for i := range j.rec.Move.Apps {
		a := &j.rec.Move.Apps[i]
		if a.State == domainmove.StateBlocked || a.State == domainmove.StateUnchanged || a.State == domainmove.StateDone {
			continue
		}
		notServing := slices.ContainsFunc(j.rec.Move.Hosts, func(h domainmove.HostState) bool {
			return slices.Contains(a.Refs, h.Old) && !servingHost(h.State)
		})
		if notServing {
			a.State, a.Reason, a.Detail = domainmove.StateWaiting, domainmove.ReasonNotServing, ""
		} else if reason, detail := j.moveApp(a); reason != "" {
			a.State, a.Reason, a.Detail = domainmove.StateFailed, reason, detail
			j.rt.logger.Warn("api: domain move app stopped", slog.String("move_id", j.rec.Move.ID), slog.String("app", a.App), slog.String("reason", reason))
		} else {
			a.State, a.Reason, a.Detail = domainmove.StateDone, "", ""
		}
		j.save()
	}
}

// pendingOf reads what a restart of app would release, and whether its newest container is the live one.
// Without a release record that is unknown, so an error.
func (j *moveRun) pendingOf(ctx context.Context, app string) (pending pendingChangesResource, live bool, err error) {
	svc, err := j.rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return pending, false, err
	}
	events := j.rt.appEvents()
	if events == nil {
		return pending, false, errors.New("no release record")
	}
	applied, err := events.GetAppliedConfig(ctx, app)
	if err != nil {
		return pending, false, err
	}
	if applied == nil {
		return pending, false, errors.New("no release record")
	}
	pending, err = j.rt.computePendingChanges(ctx, *svc)
	return pending, applied.Release == application.ContainerName(app, application.NameImage(*svc), svc.RestartNonce), err
}

// pendingOurs reports whether a key in ours waits for a restart.
func pendingOurs(p pendingChangesResource, ours map[string]string) bool {
	return slices.ContainsFunc(p.Changes, func(c pendingChange) bool {
		return c.Kind != pendingKindConfig && slices.ContainsFunc(c.Keys, func(k string) bool { _, ok := ours[k]; return ok })
	})
}

// pendingOthers reports whether a restart would release something outside ours.
func pendingOthers(p pendingChangesResource, ours map[string]string) bool {
	return slices.ContainsFunc(p.Changes, func(c pendingChange) bool {
		return c.Kind != pendingKindEnv || slices.ContainsFunc(c.Keys, func(k string) bool { _, ok := ours[k]; return !ok })
	})
}

func (j *moveRun) moveApp(a *domainmove.AppState) (reason, detail string) {
	rt, ctx := j.rt, j.r.Context()
	step := moveStep{action: auditMoveVariables, method: http.MethodPut, app: a.App, path: "/env", variables: a.Variables}
	if why := j.stopped(step); why != "" {
		return why, ""
	}
	// Checked before anything is saved: the restart would be refused and leave unapproved values behind.
	if rt.moveHeldEnvironment(ctx, a.App) {
		j.stop(step, domainmove.ReasonProtectedEnv)
		return domainmove.ReasonProtectedEnv, ""
	}
	svc, err := rt.apps.GetDesiredService(ctx, a.App)
	if err != nil {
		return domainmove.ReasonRequest, "the app could not be read"
	}
	write, kept, err := j.loadWrite(a.App)
	if err != nil {
		return domainmove.ReasonRequest, "the values kept for an undo could not be read"
	}
	resumed := kept
	for k, v := range write.After {
		resumed = resumed && svc.Env[k] == v
	}
	if !resumed {
		old := map[string]string{}
		set := map[string]string{}
		before := map[string]string{}
		for _, k := range a.Variables {
			v, ok := svc.Env[k]
			if ok {
				old[k] = v
			}
			if next, replaced, _ := domainmove.Rewrite(v, j.pairs()); len(replaced) > 0 {
				set[k], before[k] = next, v
			}
		}
		if domainmove.Digest(rt.moveKey(), old) != a.ValuesHash {
			return domainmove.ReasonChanged, "a variable changed since the plan was shown"
		}
		// Values put back by an earlier try may still wait for their restart; anything else is not ours.
		if p, _, err := j.pendingOf(ctx, a.App); err != nil || (p.Pending && (!kept || pendingOthers(p, write.After))) {
			return domainmove.ReasonPendingChanges, ""
		}
		write = domainmove.Write{Before: before, After: set}
		if err := j.keepWrite(a.App, write); err != nil {
			rt.logger.Error("api: domain move: keep old values failed", slog.String("move_id", j.rec.Move.ID), slog.String("app", a.App), slog.String("error", err.Error()))
			return domainmove.ReasonNoKey, ""
		}
		if reason, detail = j.call(rt.handlePutAppEnv, step, envMergeRequest{Set: set}); reason != "" {
			if !kept {
				j.dropWrite(a.App)
			}
			return reason, detail
		}
	}
	if reason, detail = j.apply(a.App, write.After); reason != "" {
		// Nothing healthy runs with the new values, so the old ones go back at once.
		left, _ := j.restore(a.App)
		if left == "" {
			left = "the old values were put back"
		}
		detail = strings.TrimPrefix(detail+"; "+left, "; ")
	}
	return reason, detail
}

// apply restarts app to release exactly the keys in ours and waits until the release is healthy.
func (j *moveRun) apply(app string, ours map[string]string) (reason, detail string) {
	rt, ctx := j.rt, j.r.Context()
	pending, live, err := j.pendingOf(ctx, app)
	if err != nil {
		return domainmove.ReasonRequest, "pending changes could not be read"
	}
	// A rollout that never got live may still carry the other values, so it is replaced as well.
	if live && !pendingOurs(pending, ours) {
		return "", ""
	}
	if pendingOthers(pending, ours) {
		return domainmove.ReasonPendingChanges, "somebody else saved a change that a restart would release"
	}
	step := moveStep{action: auditMoveRestart, method: http.MethodPost, app: app, path: "/apply-pending"}
	if reason, detail = j.call(rt.handleApplyPending, step, struct{}{}); reason != "" {
		return reason, detail
	}
	s := rt.moveSettings(ctx)
	wctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	for {
		// A release is recorded as applied only once it passed readiness.
		if p, live, err := j.pendingOf(wctx, app); err == nil && live && !pendingOurs(p, ours) {
			return "", ""
		}
		select {
		case <-wctx.Done():
			return domainmove.ReasonUnhealthy, ""
		case <-time.After(s.poll):
		}
	}
}

// restore saves the old values of the keys that still hold what the move wrote and restarts the app with them.
// left says what it could not do; saved means only the restart is missing. What was written is kept until both are done.
func (j *moveRun) restore(app string) (left string, saved bool) {
	rt, ctx := j.rt, j.r.Context()
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return "the app could not be read", false
	}
	write, kept, err := j.loadWrite(app)
	if err != nil {
		return "the values kept for an undo could not be read", false
	}
	if !kept {
		if slices.ContainsFunc(j.rec.Move.Hosts, func(h domainmove.HostState) bool { return domainmove.Names(svc.Env, h.New) }) {
			return "the old values are no longer kept, change the variables back yourself", false
		}
		j.dropWrite(app)
		return "", false
	}
	back, ours, names := map[string]string{}, map[string]string{}, []string{}
	for k, v := range write.After {
		switch svc.Env[k] {
		case v:
			back[k], ours[k] = write.Before[k], write.Before[k]
			names = append(names, k)
		case write.Before[k]:
			ours[k] = write.Before[k]
		}
	}
	if len(back) > 0 {
		slices.Sort(names)
		step := moveStep{action: auditMoveRestored, method: http.MethodPut, app: app, path: "/env", variables: names}
		if reason, detail := j.call(rt.handlePutAppEnv, step, envMergeRequest{Set: back}); reason != "" {
			return strings.TrimSuffix("the old values were not put back: "+reason+" "+detail, " "), false
		}
	}
	if reason, detail := j.apply(app, ours); reason != "" {
		return strings.TrimSuffix("the old values are saved, the app does not run with them yet: "+reason+" "+detail, " "), true
	}
	j.dropWrite(app)
	return "", false
}

// stillNamed reports whether any app, seen by the caller or not, still names host in a variable. Unknown counts as yes.
func (j *moveRun) stillNamed(host string) bool {
	services, err := j.st.ListDesiredServices(j.r.Context())
	return err != nil || slices.ContainsFunc(services, func(s store.DesiredService) bool { return domainmove.Names(s.Env, host) })
}

// redirectHosts sends each old host to its new name, unless an app that uses it did not move.
func (j *moveRun) redirectHosts() {
	rt, ctx := j.rt, j.r.Context()
	for i := range j.rec.Move.Hosts {
		h := &j.rec.Move.Hosts[i]
		if h.State != domainmove.StateServed && h.State != domainmove.StateKept {
			continue
		}
		if domainmove.HoldRedirect(*h, j.rec.Move.Apps) || j.stillNamed(h.Old) {
			h.State, h.Reason, h.Detail = domainmove.StateKept, domainmove.ReasonHeld, ""
			continue
		}
		step := moveStep{action: auditMoveRedirect, method: http.MethodPut, app: h.App, path: "/domains/" + h.Old + "/redirect", domain: h.Old}
		if why := j.stopped(step); why != "" {
			j.failHost(h, domainmove.StateKept, why, "")
			continue
		}
		if reason, detail := j.hostDrift(h); reason != "" {
			j.stop(step, reason)
			j.failHost(h, domainmove.StateKept, reason, detail)
			continue
		}
		oldStatus := 0
		if rep, ok := rt.moveVerify(ctx, h.Old); ok {
			oldStatus, _, _ = moveServed(rep)
		}
		if reason, detail := j.serves(ctx, h.New, oldStatus, true); reason != "" {
			j.failHost(h, domainmove.StateKept, reason, detail)
			continue
		}
		if reason, detail := j.call(rt.handleSetDomainRedirect, step, setDomainRedirectRequest{TargetURL: "https://" + h.New, StatusCode: http.StatusPermanentRedirect}); reason != "" {
			j.failHost(h, domainmove.StateKept, reason, detail)
			continue
		}
		h.State, h.Reason, h.Detail, h.Redirected = domainmove.StateDone, "", "", true
		rt.nudgeReconciler()
		j.save()
	}
}

// undoDomainMove clears redirects, restores variables, then takes off the hosts it added.
func (rt *Router) undoDomainMove(r *http.Request, st domainMoveStore, rec *domainmove.Record) {
	j := rt.newMoveRun(r, st, rec)
	ctx := r.Context()
	failed := false
	stop := func(h *domainmove.HostState, reason, detail string) {
		failed = true
		j.failHost(h, h.State, reason, detail)
	}
	for i := range rec.Move.Hosts {
		h := &rec.Move.Hosts[i]
		if !h.Redirected {
			continue
		}
		step := moveStep{action: auditMoveNoRedirect, method: http.MethodDelete, app: h.App, path: "/domains/" + h.Old + "/redirect", domain: h.Old}
		if why := j.stopped(step); why != "" {
			stop(h, why, "")
			continue
		}
		cur, found, err := rt.domainRedirect.GetDomainRedirect(ctx, h.Old)
		if err != nil {
			stop(h, domainmove.ReasonRequest, "the redirect could not be read")
			continue
		}
		// A redirect somebody changed since is theirs.
		if found && cur.TargetURL == "https://"+h.New {
			if reason, detail := j.call(rt.handleClearDomainRedirect, step, struct{}{}); reason != "" {
				stop(h, reason, detail)
				continue
			}
			rt.nudgeReconciler()
		}
		h.Redirected = false
		if !h.Added {
			h.State, h.Reason, h.Detail = domainmove.StateUndone, "", ""
		}
		j.save()
	}
	for i := range rec.Move.Apps {
		a := &rec.Move.Apps[i]
		if !rec.Wrote[a.App] {
			continue
		}
		// Checked before anything is saved: the restart would wait for approval and leave the app half put back.
		if rt.moveHeldEnvironment(ctx, a.App) {
			failed = true
			j.stop(moveStep{action: auditMoveRestored, method: http.MethodPut, app: a.App, path: "/env", variables: a.Variables}, domainmove.ReasonProtectedEnv)
			if a.State != domainmove.StateSaved {
				a.State = domainmove.StateFailed
			}
			a.Reason, a.Detail = domainmove.ReasonProtectedEnv, ""
			j.save()
			continue
		}
		left, saved := j.restore(a.App)
		switch {
		case saved:
			failed = true
			a.State, a.Reason, a.Detail = domainmove.StateSaved, domainmove.ReasonRequest, left
		case left != "":
			failed = true
			a.State, a.Reason, a.Detail = domainmove.StateFailed, domainmove.ReasonRequest, left
		default:
			a.State, a.Reason, a.Detail = domainmove.StateUndone, "", ""
		}
		j.save()
	}
	for i := range rec.Move.Hosts {
		h := &rec.Move.Hosts[i]
		if !h.Added || h.Redirected {
			continue
		}
		// An app that was not put back, or does not run with its old values yet, needs the new host to stay.
		if slices.ContainsFunc(rec.Move.Apps, func(a domainmove.AppState) bool {
			return rec.Wrote[a.App] && slices.Contains(a.Refs, h.Old)
		}) {
			stop(h, domainmove.ReasonHeld, "a variable still names the new host")
			continue
		}
		svc, err := rt.apps.GetDesiredService(ctx, h.App)
		if err != nil {
			stop(h, domainmove.ReasonRequest, "the app could not be read")
			continue
		}
		if !slices.ContainsFunc(svc.Domains, func(d string) bool { return strings.EqualFold(d, h.Old) }) {
			stop(h, domainmove.ReasonOldGone, "")
			continue
		}
		if reason, detail := j.detachHost(h); reason != "" {
			stop(h, reason, detail)
			continue
		}
		h.State, h.Reason, h.Detail = domainmove.StateUndone, "", ""
		j.save()
	}
	rec.Move.Status, rec.Move.Undoing = domainmove.StatusUndone, failed
	if failed {
		rec.Move.Status = domainmove.StatusAttention
	}
	j.save()
}
