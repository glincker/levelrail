package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/certflow"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/mailcert"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// Phases of the managed mail certificate.
const (
	mailCertOrdering   = "ordering"
	mailCertScheduled  = "scheduled"
	mailCertInstalling = "installing"
	mailCertInstalled  = "installed"
	mailCertFailed     = "failed"

	mailCertStateKey        = "renewal_state"
	mailCertSourceAutomatic = "automatic"
	mailCertWatchDelay      = 30 * time.Second
	mailCertWatchTick       = time.Minute
	mailCertOldNotSeen      = "The old certificate is back in place, but the mail server does not show it yet."
)

// Failure codes of an order or an installation.
const (
	mailCertFailOwnFiles   = "own_files"
	mailCertFailHost       = "host_changed"
	mailCertFailLocked     = "locked"
	mailCertFailProtected  = "protected"
	mailCertFailAddress    = "web_address_removed"
	mailCertFailAccess     = "access_lost"
	mailCertFailOrder      = "order_failed"
	mailCertFailMissing    = "certificate_missing"
	mailCertFailSilent     = "not_answering"
	mailCertFailVolume     = "volume"
	mailCertFailRolledBack = "rolled_back"
	mailCertFailRollback   = "rollback_failed"
	mailCertFailInstall    = "install_failed"
)

type mailCertFailText struct{ what, next string }

var mailCertFailTexts = map[string]mailCertFailText{
	mailCertFailOwnFiles:   {"The mail app reads certificate files you placed yourself, and those are never replaced.", "Clear MAIL_TLS_CERT_FILE and MAIL_TLS_KEY_FILE on the mail app, then start again."},
	mailCertFailHost:       {"The host name of the mail server changed, so the certificate no longer fits.", "Use a free certificate again for the new name."},
	mailCertFailLocked:     {"The mail app is locked against changes, so the certificate was not installed.", "Unlock the mail app."},
	mailCertFailProtected:  {"The mail app has saved changes that wait for approval, and the restart would release them.", "Have the saved changes of the mail app approved."},
	mailCertFailAddress:    {"The mail host name is no longer a web address of the mail app, so its certificate is no longer used here.", "Use a free certificate again, which adds the web address back."},
	mailCertFailAccess:     {"The person who asked for the certificate may no longer change the mail app.", "Have someone with access start it again."},
	mailCertFailOrder:      {"The certificate authority issued no certificate.", "Read the reason, fix it, then try again."},
	mailCertFailMissing:    {"The certificate for the mail host name is gone from the certificate store.", "Use a free certificate again."},
	mailCertFailSilent:     {"The mail server does not answer, so its certificate could not be checked or changed.", "Start the mail app."},
	mailCertFailVolume:     {"The server that runs the mail app cannot be reached or cannot store a private file.", "Check that server, then try again."},
	mailCertFailRolledBack: {"The mail server did not come back with the new certificate, so the old one is in place again.", "Read the log of the mail app. With automatic renewal on it is tried again by itself, otherwise start it again."},
	mailCertFailRollback:   {"The new certificate did not work and putting the old one back failed too.", "Check the mail app now. The next try restores the old certificate first."},
	mailCertFailInstall:    {"The certificate could not be written to the mail app. The old one is still used.", "Check free disk space and the mail app, then try again."},
}

// mailCertRenewal is the stored choice and progress for one mail app. It holds no key.
type mailCertRenewal struct {
	RunID     string `json:"run_id,omitempty"`
	AutoRenew bool   `json:"auto_renew"`
	Host      string `json:"host,omitempty"`
	Phase     string `json:"phase,omitempty"`
	// Pending is true until the run a person asked for has ended.
	Pending bool `json:"pending"`
	// ByType and ByID name who asked, so a worker can check that access still stands.
	ByType      string    `json:"by_type,omitempty"`
	ByID        string    `json:"by_id,omitempty"`
	RequestedAt time.Time `json:"requested_at,omitzero"`
	RestartNow  bool      `json:"restart_now,omitempty"`
	// ProvenRun is the last run whose certificate was seen served.
	ProvenRun       string    `json:"proven_run,omitempty"`
	Source          string    `json:"source,omitempty"`
	InstalledSHA256 string    `json:"installed_sha256,omitempty"`
	InstalledAt     time.Time `json:"installed_at,omitzero"`
	RenewsAt        time.Time `json:"renews_at,omitzero"`
	Failures        int       `json:"failures,omitempty"`
	FailureCode     string    `json:"failure_code,omitempty"`
	FailureDetail   string    `json:"failure_detail,omitempty"`
	NextTryAt       time.Time `json:"next_try_at,omitzero"`
	OrderFailures   int       `json:"order_failures,omitempty"`
	NextOrderAt     time.Time `json:"next_order_at,omitzero"`
	// AddedAddress and SwitchedPublic record what a run changed outside the mail app's certificate and what stays after it.
	AddedAddress   bool `json:"added_address,omitempty"`
	SwitchedPublic bool `json:"switched_public,omitempty"`
}

func (s mailCertRenewal) managed() bool { return s.AutoRenew || s.Pending }

// mailCertSeen is what the last check saw, for the attention list.
type mailCertSeen struct {
	info   mailcert.Info
	served bool
	public bool
	// stuckMail is the domain of system mail that does not trust the served certificate, or "".
	stuckMail string
	// follow is true while system mail still has to move to a new certificate.
	follow bool
	// wakeAt is when the next look is due before the regular check, zero when it can wait for that.
	wakeAt time.Time
	st     mailCertRenewal
}

// mailCertWatch keeps the last look at every mail app; the zero value is ready.
type mailCertWatch struct {
	mu   sync.Mutex
	seen map[string]mailCertSeen
	// probe and submission replace the network in tests.
	probe      func(ctx context.Context, svc store.DesiredService) (mailcert.Info, error)
	submission func(ctx context.Context, app string, port int) (addr, sha string, err error)
}

func (w *mailCertWatch) note(app string, s mailCertSeen) {
	// ref: 63585b629c2e
	// A slow start of the mail server must not raise or clear an item by itself.
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen == nil {
		w.seen = map[string]mailCertSeen{}
	}
	old := w.seen[app]
	if s.stuckMail == "" && s.follow {
		s.stuckMail = old.stuckMail
	}
	if !s.served {
		s.info, s.served, s.stuckMail = old.info, old.served, old.stuckMail
	}
	w.seen[app] = s
}

// followSoon asks for another look within a minute, because system mail could not follow yet.
func (w *mailCertWatch) followSoon(app string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen == nil {
		w.seen = map[string]mailCertSeen{}
	}
	s := w.seen[app]
	s.follow, s.wakeAt = true, time.Now()
	w.seen[app] = s
}

func (w *mailCertWatch) following(app string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.seen[app].follow
}

func (w *mailCertWatch) keep(apps map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for name := range w.seen {
		if !apps[name] {
			delete(w.seen, name)
		}
	}
}

// due reports whether an app needs a look before the regular check, so a short restart window is not missed.
func (w *mailCertWatch) due(now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, s := range w.seen {
		if !s.wakeAt.IsZero() && !now.Before(s.wakeAt) {
			return true
		}
	}
	return false
}

func (rt *Router) mailCertMinutes(ctx context.Context, key string) time.Duration {
	return time.Duration(rt.runtimeSettings.Limit(ctx, key)) * time.Minute
}

func (rt *Router) mailCertRetryWait(ctx context.Context, failures int) time.Duration {
	return mailcert.RetryWait(rt.mailCertMinutes(ctx, runtimesettings.KeyMailCertRetry), rt.mailCertMinutes(ctx, runtimesettings.KeyMailCertRetryMax), failures)
}

// mailCertWaiting reports whether a stored wait still runs.
func (rt *Router) mailCertWaiting(ctx context.Context, until, now time.Time) bool {
	return mailcert.Waiting(until, now, rt.mailCertMinutes(ctx, runtimesettings.KeyMailCertRetryMax))
}

// loadMailCertRenewal reads the stored state; supported is false without a master key.
func (rt *Router) loadMailCertRenewal(ctx context.Context, app string) (st mailCertRenewal, supported bool, err error) {
	res, ok := rt.domainTLSCertSecrets.(secretResolver)
	if !ok {
		return st, false, nil
	}
	raw, err := res.Resolve(ctx, mailCertSecretsKey(app), mailCertStateKey)
	if errors.Is(err, secrets.ErrValueNotFound) || (err == nil && raw == "") {
		return st, true, nil
	}
	if err != nil {
		return st, true, fmt.Errorf("read mail certificate state: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return st, true, fmt.Errorf("decode mail certificate state: %w", err)
	}
	return st, true, nil
}

func (rt *Router) saveMailCertRenewal(ctx context.Context, app string, st mailCertRenewal) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return rt.domainTLSCertSecrets.SetValue(context.WithoutCancel(ctx), mailCertSecretsKey(app), mailCertStateKey, string(b))
}

// heldMailCert returns the trusted certificate the ingress holds for host. The key goes to the installer only.
func (rt *Router) heldMailCert(ctx context.Context, host string, now time.Time) (certPEM, keyPEM []byte, info mailcert.Info, found bool, err error) {
	keys, err := rt.certs.ListCertStorageKeys(ctx, "certificates", true)
	if err != nil {
		return nil, nil, info, false, fmt.Errorf("list stored certificates: %w", err)
	}
	var stored []mailcert.Stored
	for _, k := range keys {
		if !mailcert.StoredFor(k, host) {
			continue
		}
		v, err := rt.certs.GetCertStorageValue(ctx, k)
		if errors.Is(err, store.ErrCertStorageKeyNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, info, false, fmt.Errorf("read stored certificate: %w", err)
		}
		stored = append(stored, mailcert.Stored{StorageKey: k, ChainPEM: v.Value})
	}
	pick, _, ok := mailcert.Choose(stored, host, now, func(name, org string) bool {
		k := certflow.Classify(name, org, "acme", "")
		return k.Trusted() && k.AutoRenewed()
	})
	if !ok {
		return nil, nil, info, false, nil
	}
	k, err := rt.certs.GetCertStorageValue(ctx, strings.TrimSuffix(pick.StorageKey, ".crt")+".key")
	if errors.Is(err, store.ErrCertStorageKeyNotFound) {
		// The ingress writes the two halves one after the other.
		return nil, nil, info, false, nil
	}
	if err != nil {
		return nil, nil, info, false, errors.New("read the stored key of the mail certificate failed")
	}
	info, err = mailcert.Validate(pick.ChainPEM, k.Value, host, now)
	if err != nil {
		// The halves of two renewals can meet for a moment; the next look sees a matching pair.
		rt.logger.Warn("api: mail cert: stored pair not usable", slog.String("host", host), slog.String("error", err.Error()))
		return nil, nil, mailcert.Info{}, false, nil
	}
	return pick.ChainPEM, k.Value, info, true, nil
}

// startMailCertWatch checks the certificates of the mail apps while the mail module is on.
func (rt *Router) startMailCertWatch(ctx context.Context) {
	// Runs outside this loop can ask for a look too, so it ticks often and mostly only compares times.
	var last time.Time
	footprint.After(ctx, mailCertWatchDelay, mailCertWatchTick, func(ctx context.Context) {
		now := time.Now()
		if !last.IsZero() && now.Sub(last) < rt.mailCertMinutes(ctx, runtimesettings.KeyMailCertCheck) && !rt.mail.cert.due(now) {
			return
		}
		last = now
		rt.checkMailCerts(ctx)
	})
}

// checkMailCerts compares what every mail server shows with what is stored, so a renewal missed while the
// control plane was off is caught up.
func (rt *Router) checkMailCerts(ctx context.Context) {
	if rt.mail.demo != nil || !experimental.Enabled(experimental.Mail) {
		return
	}
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.logger.Warn("api: mail cert check: list services failed", slog.String("error", err.Error()))
		return
	}
	apps := map[string]bool{}
	for _, svc := range svcs {
		if rt.isInstanceMailApp(ctx, svc) {
			apps[svc.Name] = true
			rt.stepMailCert(ctx, svc.Name)
		}
	}
	rt.mail.cert.keep(apps)
}

// followMailCert steps one requested run until it ends or waits for the restart window.
func (rt *Router) followMailCert(ctx context.Context, app, runID string, every time.Duration) {
	for {
		if !rt.stepMailCert(ctx, app) {
			return
		}
		st, ok, err := rt.loadMailCertRenewal(ctx, app)
		if err != nil || !ok || st.RunID != runID || !st.Pending || st.Phase == mailCertScheduled {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// stepMailCert moves one mail app one step on. A run already busy with the app keeps it.
// It returns false when there is nothing to follow: the app is suspended, gone or no longer the mail app.
func (rt *Router) stepMailCert(ctx context.Context, app string) bool {
	unlock, ok := rt.lockMailCert(app)
	if !ok {
		return true
	}
	defer unlock()
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil || !rt.isInstanceMailApp(ctx, *svc) {
		return false
	}
	cfg, err := mailcert.ConfigFromEnv(os.LookupEnv)
	if err != nil {
		rt.logger.Warn("api: mail cert check: settings not readable", slog.String("name", app), slog.String("error", err.Error()))
		return false
	}
	st, supported, err := rt.loadMailCertRenewal(ctx, app)
	if err != nil {
		rt.logger.Warn("api: mail cert check: state not readable", slog.String("name", app), slog.String("error", err.Error()))
		return false
	}
	served, perr := rt.mailCertServed(ctx, *svc, cfg)
	seen := mailCertSeen{info: served, served: perr == nil, public: mailPortsPublic(*svc)}
	before, held := st, false
	if supported && !svc.Suspended {
		// An install that was cut off is finished first: until then the mail server may not be able to start.
		if st, held = rt.recoverMailCertStep(ctx, *svc, cfg, st); !held && st.managed() {
			st = rt.advanceMailCert(ctx, *svc, cfg, st, served, perr)
		}
		if st != before {
			if err := rt.saveMailCertRenewal(ctx, app, st); err != nil {
				rt.logger.Error("api: mail cert: save state failed", slog.String("name", app), slog.String("error", err.Error()))
			}
		}
		if st != before {
			if now, err := rt.mailCertServed(ctx, *svc, cfg); err == nil {
				seen.info, seen.served = now, true
			}
		}
	}
	seen.follow = st.InstalledSHA256 != before.InstalledSHA256 || rt.mail.cert.following(app)
	if seen.served {
		stuck, done := rt.followSystemMail(ctx, app, st.InstalledSHA256)
		seen.stuckMail, seen.follow = stuck, !done
	}
	seen.st = st
	now := time.Now()
	switch {
	case svc.Suspended:
	case held && st.FailureCode != "" && rt.mailCertWaiting(ctx, st.NextTryAt, now):
		seen.wakeAt = st.NextTryAt
	case held, st.Pending && st.Phase != mailCertScheduled,
		seen.follow && now.Sub(st.InstalledAt) < rt.mailCertMinutes(ctx, runtimesettings.KeyMailCertCheck):
		seen.wakeAt = now
	case st.managed():
		seen.wakeAt = st.NextTryAt
	}
	rt.mail.cert.note(app, seen)
	return !svc.Suspended
}

// recoverMailCertStep finishes an install that was cut off, whoever started it. held is true while its journal
// keeps every other step waiting.
func (rt *Router) recoverMailCertStep(ctx context.Context, svc store.DesiredService, cfg mailcert.Config, st mailCertRenewal) (next mailCertRenewal, held bool) {
	vol, ok := rt.mailCertVolume(&overviewBufferedResponse{header: http.Header{}}, svc, cfg)
	if !ok {
		return st, false
	}
	j, found, err := mailcert.ReadJournal(ctx, vol)
	if err != nil {
		rt.logger.Warn("api: mail cert: read install journal failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return st, false
	}
	// Files a person set by hand since then are in use now, so putting the old setting back would undo their choice.
	if !found || mailCertOwnFiles(svc.Env) != "" {
		return st, false
	}
	now := time.Now()
	if !j.Stale(cfg, now) || (st.FailureCode == mailCertFailRollback && rt.mailCertWaiting(ctx, st.NextTryAt, now)) {
		return st, true
	}
	if code := rt.mailCertRestartObstacle(ctx, svc); code != "" {
		if st.FailureCode != code || !rt.mailCertWaiting(ctx, st.NextTryAt, now) {
			st = rt.failMailCert(ctx, svc.Name, st, code, "")
		}
		return st, true
	}
	detail := map[string]any{"app": svc.Name, "host": st.Host, "sha256": j.NewSHA256, "run_id": st.RunID}
	res, err := mailcert.Recover(ctx, cfg, vol, &mailCertSwitch{rt: rt, name: svc.Name, orig: j.Origin, cfg: cfg}, j)
	detail["outcome"] = res.Outcome
	if err != nil {
		rt.auditMailCertSystem(ctx, "mail.cert.rollback_failed", detail)
		rt.logger.Error("api: mail cert: recover interrupted install failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return rt.failMailCert(ctx, svc.Name, st, mailCertFailRollback, ""), true
	}
	rt.auditMailCertSystem(ctx, "mail.cert.recovered", detail)
	if st.Pending {
		// The restarted mail server gets the full wait again before the run counts as failed.
		st.RequestedAt = now.UTC()
	}
	switch {
	case res.Outcome == mailcert.OutcomeInstalled:
		st.InstalledSHA256, st.InstalledAt = res.Served.SHA256, now.UTC()
		if !st.managed() {
			st.Phase, st.Failures, st.FailureCode, st.FailureDetail, st.NextTryAt = mailCertInstalled, 0, "", "", time.Time{}
		}
	case st.FailureCode == mailCertFailRollback:
		st.FailureCode, st.FailureDetail = mailCertRolledBackCode(res)
	}
	return st, true
}

// mailCertRolledBackCode says the old certificate is back only when it was seen served.
func mailCertRolledBackCode(res mailcert.Result) (code, detail string) {
	if res.OldServed {
		return mailCertFailRolledBack, ""
	}
	return mailCertFailSilent, mailCertOldNotSeen
}

func mailPortsPublic(svc store.DesiredService) bool {
	for _, p := range mailPortsView(svc, nil) {
		if p.Published && p.Bind == "public" {
			return true
		}
	}
	return false
}

// advanceMailCert decides and does the next step. The certificate in use is only touched by install.
func (rt *Router) advanceMailCert(ctx context.Context, svc store.DesiredService, cfg mailcert.Config, st mailCertRenewal, served mailcert.Info, servedErr error) mailCertRenewal {
	now := time.Now()
	// Looking for a missing certificate costs nothing, so only an installation waits here.
	waiting := rt.mailCertWaiting(ctx, st.NextTryAt, now) && !st.Pending
	if waiting && st.FailureCode != mailCertFailOrder && st.FailureCode != mailCertFailMissing {
		return st
	}
	first := st.ProvenRun != st.RunID
	if code := rt.mailCertObstacle(ctx, svc, st, first); code != "" {
		return rt.failMailCert(ctx, svc.Name, st, code, "")
	}
	certPEM, keyPEM, info, found, err := rt.heldMailCert(ctx, st.Host, now)
	if err != nil {
		rt.logger.Warn("api: mail cert: read held certificate failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return st
	}
	if !found {
		if waiting {
			return st
		}
		if !first {
			return rt.failMailCert(ctx, svc.Name, st, mailCertFailMissing, "")
		}
		return rt.awaitMailCertOrder(ctx, svc.Name, st, now)
	}
	if servedErr == nil && served.SHA256 == info.SHA256 {
		return provenMailCert(st, info, now)
	}
	// A longer lasting certificate that is already served, such as a restored one, is not replaced by an older one.
	if servedErr == nil && !first && !served.SelfSigned && served.NotAfter.After(info.NotAfter) {
		return st
	}
	vol, ok := rt.mailCertVolume(&overviewBufferedResponse{header: http.Header{}}, svc, cfg)
	if !ok {
		return rt.failMailCert(ctx, svc.Name, st, mailCertFailVolume, "")
	}
	if servedErr != nil && !mailCertPairLost(ctx, svc, vol) {
		if st.Pending && now.Sub(st.RequestedAt) < rt.mailCertMinutes(ctx, runtimesettings.KeyMailCertOrderWait) {
			return st
		}
		return rt.failMailCert(ctx, svc.Name, st, mailCertFailSilent, "")
	}
	urgent := servedErr != nil || served.DaysLeft(now) < rt.runtimeSettings.Limit(ctx, runtimesettings.KeyMailCertUrgent)
	if !cfg.Window.Contains(now) && (!st.Pending || !st.RestartNow) && !urgent {
		st.Phase, st.NextTryAt = mailCertScheduled, cfg.Window.Next(now)
		return st
	}
	return rt.installMailCert(ctx, svc, cfg, vol, st, certPEM, keyPEM, info)
}

// mailCertObstacle says why the certificate may not be changed now, "" when it may.
func (rt *Router) mailCertObstacle(ctx context.Context, svc store.DesiredService, st mailCertRenewal, first bool) string {
	if mailCertOwnFiles(svc.Env) != "" {
		return mailCertFailOwnFiles
	}
	if _, host := mailNames(svc.Env); host != st.Host {
		return mailCertFailHost
	}
	if code := rt.mailCertRestartObstacle(ctx, svc); code != "" {
		return code
	}
	if owner, err := rt.attachDomainOwner(ctx, st.Host); err != nil || owner != svc.Name {
		return mailCertFailAddress
	}
	if first {
		abilities, err := rt.grantAbilities(ctx, st.ByType, st.ByID)
		if err != nil || !hasAbility(abilities, AbilityWriteSensitive) {
			return mailCertFailAccess
		}
		if ok, err := rt.requesterMayStillDeploy(ctx, svc.Name, st.ByType, st.ByID, true, false); err != nil || !ok {
			return mailCertFailAccess
		}
	}
	return ""
}

// mailCertRestartObstacle says why the mail app may not be restarted by itself, "" when it may.
func (rt *Router) mailCertRestartObstacle(ctx context.Context, svc store.DesiredService) string {
	if rt.appProtectedReason(ctx, svc.Name) != "" {
		return mailCertFailLocked
	}
	if reason, err := rt.protectedRestartReason(ctx, svc); err != nil || reason != "" {
		return mailCertFailProtected
	}
	return ""
}

// mailCertOwnFiles is the certificate path a person set by hand, or "".
func mailCertOwnFiles(env map[string]string) string {
	if f := mailEnvValue(env, "MAIL_TLS_CERT_FILE"); f != mailSelfSignedCert && f != mailcert.CertPath {
		return f
	}
	return ""
}

// mailCertPairLost is true when the app points at the managed pair and its key is gone, as after a restore.
func mailCertPairLost(ctx context.Context, svc store.DesiredService, vol mailcert.Volume) bool {
	if mailEnvValue(svc.Env, "MAIL_TLS_CERT_FILE") != mailcert.CertPath {
		return false
	}
	_, found, err := vol.Read(ctx, mailcert.KeyPath)
	return err == nil && !found
}

func provenMailCert(st mailCertRenewal, info mailcert.Info, now time.Time) mailCertRenewal {
	if st.InstalledSHA256 != info.SHA256 || st.InstalledAt.IsZero() {
		st.InstalledAt = now.UTC()
	}
	st.InstalledSHA256, st.Source, st.ProvenRun = info.SHA256, mailCertSourceAutomatic, st.RunID
	st.Phase, st.Pending, st.RestartNow = mailCertInstalled, false, false
	st.RenewsAt = renewalStart(info.NotBefore, info.NotAfter)
	st.Failures, st.FailureCode, st.FailureDetail, st.NextTryAt = 0, "", "", time.Time{}
	st.OrderFailures, st.NextOrderAt = 0, time.Time{}
	return st
}

// awaitMailCertOrder only watches the running order. The ingress owns the talk with the authority, so nothing here orders again.
func (rt *Router) awaitMailCertOrder(ctx context.Context, app string, st mailCertRenewal, now time.Time) mailCertRenewal {
	reason := ""
	cs, err := rt.domainCertStatus(ctx, st.Host)
	switch {
	case err != nil:
		rt.logger.Warn("api: mail cert: read order state failed", slog.String("name", app), slog.String("error", err.Error()))
	case cs.State == certFlowFailed:
		if reason = cs.Explanation; reason == "" {
			reason = cs.Error
		}
	}
	late := now.Sub(st.RequestedAt) >= rt.mailCertMinutes(ctx, runtimesettings.KeyMailCertOrderWait)
	if reason == "" && !late {
		return st
	}
	if st.Pending {
		st.OrderFailures++
		st.NextOrderAt = now.Add(rt.mailCertRetryWait(ctx, st.OrderFailures)).UTC()
	}
	return rt.failMailCert(ctx, app, st, mailCertFailOrder, reason)
}

// failMailCert ends the run and sets a wait that grows with every failure in a row.
func (rt *Router) failMailCert(ctx context.Context, app string, st mailCertRenewal, code, detail string) mailCertRenewal {
	st.Failures++
	st.Phase, st.Pending, st.RestartNow = mailCertFailed, false, false
	st.FailureCode, st.FailureDetail = code, detail
	st.NextTryAt = time.Now().Add(rt.mailCertRetryWait(ctx, st.Failures)).UTC()
	rt.logger.Warn("api: mail certificate not renewed", slog.String("name", app), slog.String("code", code), slog.Time("next_try", st.NextTryAt))
	return st
}

// installMailCert swaps the pair with the shared installer, which keeps the old one until the new one is served.
func (rt *Router) installMailCert(ctx context.Context, svc store.DesiredService, cfg mailcert.Config, vol *mailCertVolume, st mailCertRenewal, certPEM, keyPEM []byte, info mailcert.Info) mailCertRenewal {
	st.Phase = mailCertInstalling
	if err := rt.saveMailCertRenewal(ctx, svc.Name, st); err != nil {
		rt.logger.Error("api: mail cert: save state failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return rt.failMailCert(ctx, svc.Name, st, mailCertFailInstall, "")
	}
	// A stop of the control plane must not cut an install in half.
	ictx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*cfg.VerifyTimeout)
	defer cancel()
	detail := map[string]any{"app": svc.Name, "host": st.Host, "serial": info.Serial, "sha256": info.SHA256,
		"not_after": info.NotAfter.Format(time.RFC3339), "run_id": st.RunID, "enabled_by": st.ByType + ":" + st.ByID}
	orig := mailCertOrigin(svc.Env)
	res, err := mailcert.Install(ictx, cfg, vol, &mailCertSwitch{rt: rt, name: svc.Name, orig: orig, cfg: cfg}, certPEM, keyPEM, info, orig)
	detail["reason"] = res.Reason
	switch {
	case res.Outcome == mailcert.OutcomeInstalled:
		_ = vol.Remove(ictx, mailCertSelfSignedTag)
		rt.auditMailCertSystem(ctx, "mail.cert.delivered", detail)
		if ev := rt.appEvents(); ev != nil {
			_ = ev.AddAppEvent(ictx, store.AppEvent{AppName: svc.Name, Kind: store.AppEventConfigChange, Actor: appEventActorSystem,
				Title: "Mail certificate installed", Detail: "serial " + info.Serial})
		}
		return provenMailCert(st, info, time.Now())
	case errors.Is(err, mailcert.ErrInstallInProgress):
		return st
	}
	rt.logger.Error("api: mail cert install failed", slog.String("name", svc.Name), slog.String("outcome", res.Outcome), slog.String("reason", res.Reason), slog.String("error", errString(err)))
	switch res.Outcome {
	case mailcert.OutcomeRolledBack:
		rt.auditMailCertSystem(ctx, "mail.cert.rolled_back", detail)
		code, text := mailCertRolledBackCode(res)
		return rt.failMailCert(ctx, svc.Name, st, code, text)
	case mailcert.OutcomeRollbackFailed:
		rt.auditMailCertSystem(ctx, "mail.cert.rollback_failed", detail)
		return rt.failMailCert(ctx, svc.Name, st, mailCertFailRollback, "")
	}
	rt.auditMailCertSystem(ctx, "mail.cert.failed", detail)
	if errors.Is(err, mailcert.ErrKeyRemoveFailed) {
		return rt.failMailCert(ctx, svc.Name, st, mailCertFailInstall, mailcert.ErrKeyRemoveFailed.Error())
	}
	return rt.failMailCert(ctx, svc.Name, st, mailCertFailInstall, "")
}

// auditMailCertSystem records a step no person made in this moment; detail names who switched it on.
func (rt *Router) auditMailCertSystem(ctx context.Context, action string, detail map[string]any) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: mail cert audit id failed", slog.String("error", err.Error()))
		return
	}
	raw, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "mail-cert", ActorName: "Mail certificate renewal", Ability: AbilityWriteSensitive,
		Method: "EVENT", Path: "/api/v1/mail/cert", StatusCode: http.StatusOK, CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: "system", Action: action, Detail: string(raw),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), entry); err != nil {
		rt.logger.Warn("api: mail cert audit save failed", slog.String("action", action), slog.String("error", err.Error()))
	}
}

// noteUploadedMailCert stores that a person installed their own pair, which ends automatic renewal.
// It returns what the person has to know about that.
func (rt *Router) noteUploadedMailCert(ctx context.Context, app string, info mailcert.Info) string {
	note := ""
	st, supported, err := rt.loadMailCertRenewal(ctx, app)
	if err != nil {
		rt.logger.Warn("api: mail cert: state not readable", slog.String("name", app), slog.String("error", err.Error()))
	}
	if supported {
		next := mailCertRenewal{Phase: mailCertInstalled, Source: mailCertSourceUpload, InstalledSHA256: info.SHA256, InstalledAt: time.Now().UTC(),
			Host: st.Host, OrderFailures: st.OrderFailures, NextOrderAt: st.NextOrderAt, AddedAddress: st.AddedAddress, SwitchedPublic: st.SwitchedPublic}
		serr := rt.saveMailCertRenewal(ctx, app, next)
		switch {
		case serr != nil:
			rt.logger.Error("api: mail cert: save state failed", slog.String("name", app), slog.String("error", serr.Error()))
			if err != nil || st.managed() {
				note = " Automatic renewal could not be switched off, so it is still on and can replace the uploaded certificate. Switch it off with mail cert obtain --no-auto-renew."
			}
		case st.AutoRenew:
			note = " Automatic renewal is off now, so upload the next one before this one ends." + mailCertLeftText(rt.mailCertLeftOn(ctx, app, next))
		}
	}
	stuckMail, done := rt.followSystemMail(ctx, app, info.SHA256)
	if !done {
		rt.mail.cert.followSoon(app)
	}
	if stuckMail != "" {
		note += " System email does not trust it yet: run mail system-email enable " + stuckMail + " again."
	}
	return note
}
