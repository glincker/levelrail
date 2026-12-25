package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/domaindoctor"
	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/mailcert"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const mailRenewHost = "mail.example.dev"

type mailCertStateFake struct{ *mailCertSecretsFake }

func (f mailCertStateFake) Resolve(_ context.Context, svc, key string) (string, error) {
	if v, ok := f.sealed[svc+"/"+key]; ok {
		return v, nil
	}
	return "", secrets.ErrValueNotFound
}

// mailRenewRig is a mail app whose fake server shows the managed pair once it was installed.
type mailRenewRig struct {
	t      *testing.T
	rt     *Router
	db     *store.DB
	cookie *http.Cookie
	node   *mailCertNodeFake
	// down is a mail server that cannot start.
	down bool
	// stuck keeps the old certificate served, as a mail server that does not come back.
	stuck bool
	old   mailcert.Info
	out   bytes.Buffer
}

func newMailRenewRig(t *testing.T) *mailRenewRig {
	t.Helper()
	t.Setenv("APP_MAIL_CERT_VERIFY_SECONDS", "1")
	t.Setenv("APP_MAIL_CERT_POLL_SECONDS", "1")
	g := &mailRenewRig{t: t}
	g.rt, g.db = newTestRouterWithDomainTLSCertSecrets(t, mailCertStateFake{&mailCertSecretsFake{sealed: map[string]string{}}})
	g.rt.logger = slog.New(slog.NewTextHandler(&g.out, &slog.HandlerOptions{Level: slog.LevelDebug}))
	g.node = &mailCertNodeFake{fakeExecAppRuntime: &fakeExecAppRuntime{}, files: map[string][]byte{}, private: map[string]bool{}}
	g.rt.execRuntime = func(string) (docker.Runtime, error) { return g.node, nil }
	g.cookie = loginTestSession(t, g.rt, g.db)
	g.old = mailcert.Info{Issuer: "CN=self", NotAfter: time.Now().Add(300 * 24 * time.Hour), SelfSigned: true, SHA256: "old"}
	g.rt.mail.cert.probe = func(_ context.Context, svc store.DesiredService) (mailcert.Info, error) {
		if g.down {
			return mailcert.Info{}, errors.New("down")
		}
		if g.stuck || svc.Env["MAIL_TLS_CERT_FILE"] != mailcert.CertPath {
			return g.old, nil
		}
		return mailcert.Validate(g.node.files[mailcert.CertPath], g.node.files[mailcert.KeyPath], mailRenewHost, time.Now())
	}
	if err := g.db.SaveDesiredService(context.Background(), store.DesiredService{Name: "mail", Image: "i:1", Port: mailWebPort, TemplateID: mailTemplateID,
		Env:     map[string]string{"MAIL_HOSTNAME": mailRenewHost},
		Volumes: []store.ServiceVolume{{Name: "app-mail-mail_config", ContainerPath: "/mox/config"}}}); err != nil {
		t.Fatal(err)
	}
	return g
}

// hold stores a pair the way the ingress does and returns its certificate.
func (g *mailRenewRig) hold(issuer string, notAfter time.Time) string {
	g.t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		g.t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: mailRenewHost}, DNSNames: []string{mailRenewHost},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, tpl, &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: issuer}}, &k.PublicKey, k)
	if err != nil {
		g.t.Fatal(err)
	}
	kd, _ := x509.MarshalPKCS8PrivateKey(k)
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	base := "certificates/acme/" + mailRenewHost + "/" + mailRenewHost
	for ext, b := range map[string][]byte{".crt": cert, ".key": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd})} {
		if err := g.db.SaveCertStorageValue(context.Background(), base+ext, b); err != nil {
			g.t.Fatal(err)
		}
	}
	return string(cert)
}

func (g *mailRenewRig) call(method, path string, body map[string]any, stepUp bool, out any) (int, string) {
	g.t.Helper()
	raw := ""
	if body != nil {
		b, _ := json.Marshal(body)
		raw = string(b)
		if stepUp {
			raw = strings.TrimSuffix(raw, "}") + mailStepUp + "}"
		}
	}
	rec := httptest.NewRecorder()
	g.rt.Handler().ServeHTTP(rec, authedRequest(g.t, g.cookie, method, path, raw))
	g.out.WriteString(rec.Body.String())
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			g.t.Fatalf("decode %s: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, rec.Body.String()
}

func (g *mailRenewRig) start(req map[string]any) (int, string) {
	g.t.Helper()
	var plan mailCertObtainPlan
	req["dry_run"] = true
	if code, body := g.call(http.MethodPost, "/api/v1/mail/cert/obtain", req, false, &plan); code != http.StatusOK {
		g.t.Fatalf("plan = %d %s", code, body)
	}
	delete(req, "dry_run")
	req["plan_hash"] = plan.PlanHash
	return g.call(http.MethodPost, "/api/v1/mail/cert/obtain", req, true, nil)
}

func (g *mailRenewRig) state() mailCertRenewal {
	g.t.Helper()
	st, _, err := g.rt.loadMailCertRenewal(context.Background(), "mail")
	if err != nil {
		g.t.Fatal(err)
	}
	return st
}

// due makes the next step run now, as after the wait.
func (g *mailRenewRig) due() {
	st := g.state()
	st.NextTryAt = time.Time{}
	if err := g.rt.saveMailCertRenewal(context.Background(), "mail", st); err != nil {
		g.t.Fatal(err)
	}
}

func (g *mailRenewRig) noKeyLeft() {
	g.t.Helper()
	rows, err := g.db.ListAuditEntries(context.Background(), 500, nil, store.AuditEntryFilter{})
	if err != nil {
		g.t.Fatal(err)
	}
	raw, _ := json.Marshal(rows)
	state, _ := json.Marshal(g.state())
	if leaksKey(g.out.String() + string(raw) + string(state)) {
		g.t.Fatal("key material in an answer, a log line, an audit row or the state")
	}
}

func TestMailCertRenewsItselfAndKeepsTheOldOneOnFailure(t *testing.T) {
	g := newMailRenewRig(t)
	ctx := context.Background()
	first := g.hold("Real CA", time.Now().Add(60*24*time.Hour))

	var plan mailCertObtainPlan
	g.call(http.MethodPost, "/api/v1/mail/cert/obtain", map[string]any{"dry_run": true}, false, &plan)
	if !plan.Ready || plan.Held == nil || plan.Current == nil || plan.Current.SHA256 != "old" {
		t.Fatalf("plan = %+v", plan)
	}
	if code, _ := g.call(http.MethodPost, "/api/v1/mail/cert/obtain", map[string]any{"plan_hash": plan.PlanHash}, false, nil); code != http.StatusForbidden {
		t.Fatalf("without the password = %d, want 403", code)
	}
	if code, _ := g.call(http.MethodPost, "/api/v1/mail/cert/obtain", map[string]any{"plan_hash": "other"}, true, nil); code != http.StatusConflict {
		t.Fatalf("with another plan = %d, want 409", code)
	}
	if code, body := g.start(map[string]any{}); code != http.StatusAccepted {
		t.Fatalf("start = %d %s", code, body)
	}
	g.rt.stepMailCert(ctx, "mail")
	var st mailCertStatusResponse
	g.call(http.MethodGet, "/api/v1/mail/cert", nil, false, &st)
	if st.Source != mailCertSourceAutomatic || st.Renewal.Phase != mailCertInstalled || st.Renewal.Pending || st.Renewal.NextRenewalAt == nil || st.SelfSigned {
		t.Fatalf("after install = %+v", st)
	}
	if string(g.node.files[mailcert.CertPath]) != first || !g.node.private[mailcert.KeyPath] {
		t.Fatal("the pair is not installed with a private key file")
	}

	// A renewal nobody announced is found by the check; the mail server does not take it.
	g.old, _ = g.rt.mail.cert.probe(ctx, store.DesiredService{Env: map[string]string{"MAIL_TLS_CERT_FILE": mailcert.CertPath}})
	second := g.hold("Real CA", time.Now().Add(90*24*time.Hour))
	g.stuck = true
	g.rt.stepMailCert(ctx, "mail")
	bad := g.state()
	if bad.Phase != mailCertFailed || !bad.NextTryAt.After(time.Now()) || string(g.node.files[mailcert.CertPath]) != first {
		t.Fatalf("after a failed install = %+v", bad)
	}
	items := g.rt.mail.cert.seen["mail"]
	if it, ok := items.item("mail", time.Now(), 14, 5); !ok || it.Kind != attention.KindMailCertFailed || it.Command == "" {
		t.Fatalf("attention = %+v %v", it, ok)
	}
	g.stuck = false
	g.rt.stepMailCert(ctx, "mail")
	if string(g.node.files[mailcert.CertPath]) != first {
		t.Fatal("tried again before the wait was over")
	}
	g.due()
	g.rt.stepMailCert(ctx, "mail")
	if s := g.state(); s.Phase != mailCertInstalled || s.Failures != 0 || string(g.node.files[mailcert.CertPath]) != second {
		t.Fatalf("after the retry = %+v", s)
	}
	g.noKeyLeft()

	if code, body := g.start(map[string]any{"auto_renew": false}); code != http.StatusAccepted || g.state().AutoRenew {
		t.Fatalf("switch off = %d %s", code, body)
	}
}

func TestMailCertWaitsForTheWindowUnlessTheOldOneEnds(t *testing.T) {
	g := newMailRenewRig(t)
	ctx := context.Background()
	g.hold("Real CA", time.Now().Add(60*24*time.Hour))
	at := time.Now().UTC().Add(6 * time.Hour)
	t.Setenv("APP_MAIL_RESTART_WINDOW", at.Format("15:04")+"-"+at.Add(time.Hour).Format("15:04"))
	if code, body := g.start(map[string]any{}); code != http.StatusAccepted {
		t.Fatalf("start = %d %s", code, body)
	}
	g.rt.stepMailCert(ctx, "mail")
	if st := g.state(); st.Phase != mailCertScheduled || !st.NextTryAt.After(time.Now()) {
		t.Fatalf("outside the window = %+v", st)
	}
	g.old.NotAfter = time.Now().Add(24 * time.Hour)
	g.rt.stepMailCert(ctx, "mail")
	if st := g.state(); st.Phase != mailCertInstalled {
		t.Fatalf("near the end = %+v", st)
	}
}

func TestMailCertRefusesStagingAndOwnFiles(t *testing.T) {
	g := newMailRenewRig(t)
	g.hold("(STAGING) Fake CA", time.Now().Add(60*24*time.Hour))
	if _, _, _, found, err := g.rt.heldMailCert(context.Background(), mailRenewHost, time.Now()); err != nil || found {
		t.Fatalf("staging certificate chosen: %v %v", found, err)
	}
	g.hold("Real CA", time.Now().Add(60*24*time.Hour))
	svc, _ := g.db.GetDesiredService(context.Background(), "mail")
	svc.Env["MAIL_TLS_CERT_FILE"] = "certs/mine.pem"
	if err := g.db.SaveDesiredService(context.Background(), *svc); err != nil {
		t.Fatal(err)
	}
	if code, body := g.start(map[string]any{}); code != http.StatusConflict || !strings.Contains(body, errCodeMailCertBlocked) {
		t.Fatalf("own files = %d %s", code, body)
	}
	if len(g.node.files) != 0 {
		t.Fatal("own files were touched")
	}
}

func TestMailCertOrdersOnceAndWaitsAfterAFailure(t *testing.T) {
	g := newMailRenewRig(t)
	ctx := context.Background()
	g.rt.publicHost = certFlowServerIP
	g.rt.detectPublicIPs = func(context.Context) []string { return []string{certFlowServerIP} }
	var called atomic.Bool
	point := func(ip string) {
		g.rt.traffic.doctorProbes = &domaindoctor.Probes{DNS: doctorFakeDNS{ips: []string{ip}}, TLS: doctorFakeTLS{called: &called}, HTTP: doctorFakeTLS{called: &called}}
	}
	req := func() map[string]any {
		return map[string]any{"email": "me@shop.dev", "acknowledge": []string{acknowledgePorts}}
	}
	point("198.51.100.4")
	if code, body := g.start(req()); code != http.StatusConflict || !strings.Contains(body, errCodeMailCertBlocked) {
		t.Fatalf("name points elsewhere = %d %s", code, body)
	}
	point(certFlowServerIP)
	if code, body := g.start(req()); code != http.StatusAccepted {
		t.Fatalf("order = %d %s", code, body)
	}
	if owner, _ := g.rt.attachDomainOwner(ctx, mailRenewHost); owner != "mail" {
		t.Fatalf("web address owner = %q", owner)
	}
	g.rt.stepMailCert(ctx, "mail")
	if st := g.state(); st.Phase != mailCertOrdering || !st.Pending {
		t.Fatalf("while ordering = %+v", st)
	}
	if code, body := g.start(req()); code != http.StatusConflict || !strings.Contains(body, errCodeMailCertRunning) {
		t.Fatalf("second order = %d %s", code, body)
	}
	late := g.state()
	late.RequestedAt = time.Now().Add(-3 * time.Hour)
	if err := g.rt.saveMailCertRenewal(ctx, "mail", late); err != nil {
		t.Fatal(err)
	}
	g.rt.stepMailCert(ctx, "mail")
	if st := g.state(); st.FailureCode != mailCertFailOrder || st.Pending {
		t.Fatalf("after the wait = %+v", st)
	}
	if code, body := g.start(req()); code != http.StatusTooManyRequests {
		t.Fatalf("order right after a failure = %d %s", code, body)
	}
	// The certificate that comes later is still installed.
	g.hold("Real CA", time.Now().Add(60*24*time.Hour))
	g.rt.stepMailCert(ctx, "mail")
	if st := g.state(); st.Phase != mailCertInstalled {
		t.Fatalf("late certificate = %+v", st)
	}
}

func TestSystemMailFollowsOnlyAnInstalledCertificate(t *testing.T) {
	rt, db, sec := sysGuardRouter(t)
	ctx := context.Background()
	oldSHA, newSHA := strings.Repeat("a", 64), strings.Repeat("b", 64)
	const oldAddr, newAddr = "10.9.0.2:587", "10.9.0.3:587"
	if err := db.UpdateEmailSettings(ctx, store.EmailSettings{Backend: store.EmailBackendSMTP, SMTPHost: "10.9.0.2", SMTPPort: 587,
		SMTPUsername: "noreply@example.test", SMTPFrom: "noreply@example.test", FromAddress: "noreply@example.test", TLSMode: email.TLSStartTLS}); err != nil {
		t.Fatal(err)
	}
	if err := rt.saveSysEmailState(ctx, sysEmailState{Enabled: true, Domain: "example.test", Service: "mail-mox", Mailbox: "noreply@example.test", Addr: oldAddr, CertSHA256: oldSHA}); err != nil {
		t.Fatal(err)
	}
	sec.values[store.EmailSecretSMTPTLSPin] = email.FormatPin(oldAddr, oldSHA)
	shown, fail := newSHA, error(nil)
	rt.mail.cert.submission = func(context.Context, string, int) (string, string, error) { return newAddr, shown, fail }

	if stuck, _ := rt.followSystemMail(ctx, "mail-mox", ""); stuck != "example.test" || sec.values[store.EmailSecretSMTPTLSPin] != email.FormatPin(oldAddr, oldSHA) {
		t.Fatalf("an unknown certificate was trusted: %q", sec.values[store.EmailSecretSMTPTLSPin])
	}
	fail = errors.New("no answer")
	rt.followSystemMail(ctx, "mail-mox", newSHA)
	if sec.values[store.EmailSecretSMTPTLSPin] != email.FormatPin(oldAddr, oldSHA) {
		t.Fatal("the pin changed without looking at the server")
	}
	fail = nil
	if stuck, _ := rt.followSystemMail(ctx, "mail-mox", newSHA); stuck != "" {
		t.Fatalf("stuck = %q", stuck)
	}
	got, err := db.GetEmailSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := rt.loadSysEmailState(ctx)
	if sec.values[store.EmailSecretSMTPTLSPin] != email.FormatPin(newAddr, newSHA) || got.SMTPHost != "10.9.0.3" || st.Addr != newAddr || st.CertSHA256 != newSHA {
		t.Fatalf("pin and address did not move together: %+v %+v", got, st)
	}
	// The old certificate put back after a failed install is not the installed one, but the address may move with it.
	shown = oldSHA
	if stuck, _ := rt.followSystemMail(ctx, "mail-mox", oldSHA); stuck != "" || sec.values[store.EmailSecretSMTPTLSPin] != email.FormatPin(newAddr, oldSHA) {
		t.Fatalf("rollback = %q %q", stuck, sec.values[store.EmailSecretSMTPTLSPin])
	}
}

func TestMailCertFinishesAnInterruptedInstallWithTheServerDown(t *testing.T) {
	for _, autoRenew := range []bool{true, false} {
		g := newMailRenewRig(t)
		ctx := context.Background()
		g.hold("Real CA", time.Now().Add(60*24*time.Hour))
		if code, body := g.start(map[string]any{"auto_renew": autoRenew}); code != http.StatusAccepted {
			t.Fatalf("start = %d %s", code, body)
		}
		// The power went after the key was written, and the run is long past its order wait.
		st := g.state()
		st.Phase, st.RequestedAt = mailCertInstalling, time.Now().Add(-3*time.Hour)
		if err := g.rt.saveMailCertRenewal(ctx, "mail", st); err != nil {
			t.Fatal(err)
		}
		journal, _ := json.Marshal(mailcert.Journal{Phase: mailcert.PhaseSwapping, StartedAt: time.Now().Add(-time.Hour), NewSHA256: "new"})
		g.node.files[mailcert.JournalPath], g.node.files[mailcert.KeyPath] = journal, []byte("half")
		g.down = true
		g.rt.stepMailCert(ctx, "mail")
		if _, left := g.node.files[mailcert.JournalPath]; left || g.node.files[mailcert.KeyPath] != nil {
			t.Fatal("the interrupted install was not taken back")
		}
		if st := g.state(); !st.Pending || !g.rt.mail.cert.due(time.Now()) {
			t.Fatalf("the run has no next try: %+v", st)
		}
		g.down = false
		g.rt.stepMailCert(ctx, "mail")
		if st := g.state(); st.Phase != mailCertInstalled || st.AutoRenew != autoRenew {
			t.Fatalf("after the server is back = %+v", st)
		}
	}
}

func TestMailCertFollowerEndsWhenTheAppIsSuspended(t *testing.T) {
	g := newMailRenewRig(t)
	if !g.rt.stepMailCert(context.Background(), "mail") {
		t.Fatal("a running mail app must be followed")
	}
	if err := g.db.UpdateServiceSuspended(context.Background(), "mail", true); err != nil {
		t.Fatal(err)
	}
	if g.rt.stepMailCert(context.Background(), "mail") || g.rt.stepMailCert(context.Background(), "gone") {
		t.Fatal("a suspended or deleted app is still followed")
	}
}

type failingIngressUpdate struct{ IngressSettingsStore }

func (failingIngressUpdate) UpdateIngressSettings(context.Context, store.IngressSettings) error {
	return errors.New("injected")
}

func TestMailCertFailedStartTakesTheWebAddressBack(t *testing.T) {
	g := newMailRenewRig(t)
	ctx := context.Background()
	g.rt.publicHost = certFlowServerIP
	g.rt.detectPublicIPs = func(context.Context) []string { return []string{certFlowServerIP} }
	var called atomic.Bool
	g.rt.traffic.doctorProbes = &domaindoctor.Probes{DNS: doctorFakeDNS{ips: []string{certFlowServerIP}}, TLS: doctorFakeTLS{called: &called}, HTTP: doctorFakeTLS{called: &called}}
	g.rt.ingressSettings = failingIngressUpdate{g.rt.ingressSettings}
	if code, body := g.start(map[string]any{"email": "me@shop.dev", "acknowledge": []string{acknowledgePorts}}); code != http.StatusInternalServerError {
		t.Fatalf("start = %d %s", code, body)
	}
	if owner, err := g.rt.attachDomainOwner(ctx, mailRenewHost); err != nil || owner != "" {
		t.Fatalf("the added web address stays with %q, %v", owner, err)
	}
	if st := g.state(); st.managed() || st.AddedAddress || st.SwitchedPublic {
		t.Fatalf("state = %+v", st)
	}
}

func TestMailCertNamesWhatStaysOn(t *testing.T) {
	g := newMailRenewRig(t)
	ctx := context.Background()
	if _, _, err := g.db.EditServiceDomains(ctx, "mail", func([]string) ([]string, error) { return []string{mailRenewHost}, nil }); err != nil {
		t.Fatal(err)
	}
	if err := g.rt.saveMailCertRenewal(ctx, "mail", mailCertRenewal{AutoRenew: true, Host: mailRenewHost, AddedAddress: true}); err != nil {
		t.Fatal(err)
	}
	if code, body := g.start(map[string]any{"auto_renew": false}); code != http.StatusAccepted || !strings.Contains(body, `"left_on"`) || !strings.Contains(body, "apps domains remove") {
		t.Fatalf("switch off = %d %s", code, body)
	}
}

func TestSystemMailFinishesAHalfWrittenMove(t *testing.T) {
	const oldAddr, newAddr = "10.9.0.2:587", "10.9.0.3:587"
	oldSHA, newSHA := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for name, host := range map[string]string{"pin only": "10.9.0.2", "pin and settings": "10.9.0.3"} {
		t.Run(name, func(t *testing.T) {
			rt, db, sec := sysGuardRouter(t)
			ctx := context.Background()
			if err := db.UpdateEmailSettings(ctx, store.EmailSettings{Backend: store.EmailBackendSMTP, SMTPHost: host, SMTPPort: 587,
				SMTPUsername: "noreply@example.test", SMTPFrom: "noreply@example.test", FromAddress: "noreply@example.test", TLSMode: email.TLSStartTLS}); err != nil {
				t.Fatal(err)
			}
			if err := rt.saveSysEmailState(ctx, sysEmailState{Enabled: true, Domain: "example.test", Service: "mail-mox", Mailbox: "noreply@example.test", Addr: oldAddr, CertSHA256: oldSHA}); err != nil {
				t.Fatal(err)
			}
			sec.values[store.EmailSecretSMTPTLSPin] = email.FormatPin(newAddr, newSHA)
			fail := errors.New("no answer")
			rt.mail.cert.submission = func(context.Context, string, int) (string, string, error) { return newAddr, newSHA, fail }
			if stuck, done := rt.followSystemMail(ctx, "mail-mox", ""); stuck != "example.test" || done {
				t.Fatalf("not finished = %q %v", stuck, done)
			}
			fail = nil
			if stuck, done := rt.followSystemMail(ctx, "mail-mox", ""); stuck != "" || !done {
				t.Fatalf("finished = %q %v", stuck, done)
			}
			got, _ := db.GetEmailSettings(ctx)
			if st, _ := rt.loadSysEmailState(ctx); got.SMTPHost != "10.9.0.3" || st.Addr != newAddr || st.CertSHA256 != newSHA {
				t.Fatalf("still half done: %+v %+v", got, st)
			}
		})
	}
}
