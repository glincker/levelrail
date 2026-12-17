package api

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/domaindoctor"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reachability"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/store"
)

// Finding severities.
const (
	httpsOK    = "ok"
	httpsWarn  = "warn"
	httpsError = "error"
)

// Fix ids the dashboard runs in place.
const (
	httpsFixRetry      = "retry_issuance"
	httpsFixOwnCert    = "use_own_certificate"
	httpsFixProxyMode  = "switch_proxy_mode_hint"
	httpsFixCAA        = "add_caa_record_hint"
	httpsFixDNS        = "fix_dns_record_hint"
	httpsProxyModeText = "Cloudflare, SSL/TLS, Overview: set the encryption mode to Full (strict)"
)

type httpsFix struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	CLI   string `json:"cli,omitempty"`
	// API is the existing request that applies the fix, when there is one.
	API string `json:"api,omitempty"`
	// Record is the exact DNS record or setting to enter by hand.
	Record string `json:"record,omitempty"`
}

type httpsFinding struct {
	ID       string    `json:"id"`
	Severity string    `json:"severity"`
	Title    string    `json:"title"`
	Message  string    `json:"message"`
	Fix      *httpsFix `json:"fix,omitempty"`
}

type httpsCheckResponse struct {
	Domain    string         `json:"domain"`
	App       string         `json:"app,omitempty"`
	CheckedAt time.Time      `json:"checked_at"`
	Status    string         `json:"status"`
	Findings  []httpsFinding `json:"findings"`
}

func (rt *Router) registerDomainHTTPSFixRoutes(mux *http.ServeMux) {
	// ref: bdce8b4f6a8b
	mux.HandleFunc("GET /api/v1/domains/{domain}/https-check", rt.requireAbility(AbilityRead, rt.handleDomainHTTPSCheck))
}

// recordingTLS keeps the handshake result so chain findings need no second dial.
type recordingTLS struct {
	inner  domaindoctor.TLSProbe
	called bool
	cert   domaindoctor.PeerCert
	err    error
}

func (p *recordingTLS) Handshake(ctx context.Context, addr, sni string) (domaindoctor.PeerCert, error) {
	p.cert, p.err = p.inner.Handshake(ctx, addr, sni)
	p.called = true
	return p.cert, p.err
}

// httpsCheckRun is the state shared by the finding builders.
type httpsCheckRun struct {
	domain, app, cli  string
	facts             domaindoctor.Facts
	probes            domaindoctor.Probes
	report            domaindoctor.Report
	tls               recordingTLS
	internal, ownCert bool
	external          map[string]string
	findings          []httpsFinding
}

func (c *httpsCheckRun) add(id, severity, title, message string, fix *httpsFix) {
	c.findings = append(c.findings, httpsFinding{ID: id, Severity: severity, Title: title, Message: message, Fix: fix})
}

func (c *httpsCheckRun) check(id string) (domaindoctor.Check, bool) {
	for _, ch := range c.report.Checks {
		if ch.ID == id {
			return ch, true
		}
	}
	return domaindoctor.Check{}, false
}

// handleDomainHTTPSCheck runs every common cause of broken HTTPS for one
// domain and returns findings, each with a fix the caller can apply.
func (rt *Router) handleDomainHTTPSCheck(w http.ResponseWriter, r *http.Request) {
	app, domain := rt.diagnoseOwner(w, r)
	if app == "" {
		return
	}
	ctx := r.Context()
	svc, target, err := rt.doctorSubject(ctx, app, domain)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: https check: load app", err)
		return
	}

	c := &httpsCheckRun{domain: domain, app: app, cli: rt.cliName()}
	c.facts = rt.doctorFacts(ctx, svc, domain, rt.heldBackDomains(ctx))
	c.facts.Target = target
	c.probes = domaindoctor.DefaultProbes()
	if rt.traffic != nil && rt.traffic.doctorProbes != nil {
		c.probes = *rt.traffic.doctorProbes
	}
	probes := c.probes
	if probes.TLS != nil {
		c.tls.inner = probes.TLS
		probes.TLS = &c.tls
	}
	c.report = domaindoctor.Run(ctx, c.facts, probes, domaindoctor.Options{
		Timeout:        envDuration(envDomainDoctorTimeout, defaultDomainDoctorTimeout),
		ProbeTimeout:   envDuration(envDomainDoctorProbeTimeout, defaultDomainDoctorProbe),
		ExpiryWarnDays: envInt(envTrafficCertExpiryDays, defaultTrafficCertDays),
	})
	c.internal = !ingress.ACMEIssuable(domain, rt.internalSuffixes(ctx)...)
	ownSource, err := rt.httpsOwnCert(ctx, domain)
	if err != nil {
		rt.internalError(w, "api: https check: own certificates", err)
		return
	}
	c.ownCert = ownSource != ""
	c.external = rt.httpsExternalPorts(ctx)

	c.dnsFindings()
	c.proxyFindings()
	c.portFindings()
	c.policyFindings(ownSource)
	rt.httpsCAAFinding(ctx, c)
	if err := rt.httpsIssuanceFindings(ctx, c); err != nil {
		rt.internalError(w, "api: https check: certificate status", err)
		return
	}
	c.servedFindings()
	c.platformFindings()

	writeJSON(w, http.StatusOK, c.response())
}

func (c *httpsCheckRun) response() httpsCheckResponse {
	rank := map[string]int{httpsError: 0, httpsWarn: 1, httpsOK: 2}
	slices.SortStableFunc(c.findings, func(a, b httpsFinding) int { return rank[a.Severity] - rank[b.Severity] })
	status := httpsOK
	if len(c.findings) > 0 {
		status = c.findings[0].Severity
	}
	return httpsCheckResponse{Domain: c.domain, App: c.facts.App, CheckedAt: c.report.CheckedAt, Status: status, Findings: c.findings}
}

// httpsOwnCert names what already covers domain: "upload", "library" or "".
func (rt *Router) httpsOwnCert(ctx context.Context, domain string) (string, error) {
	if rt.domainTLSCert == nil {
		return "", nil
	}
	if _, found, err := rt.domainTLSCert.GetDomainTLSCert(ctx, domain); err != nil || found {
		if err != nil {
			return "", err
		}
		return "upload", nil
	}
	s, ok := rt.domainTLSCert.(tlsLibraryStore)
	if !ok {
		return "", nil
	}
	lib, err := rt.tlsLibraryMatchable(ctx, s)
	if err != nil {
		return "", err
	}
	if _, ok := ingress.SelectLibraryCert(tlsLibraryHostName(domain), false, lib); ok {
		return "library", nil
	}
	return "", nil
}

// httpsExternalPorts asks the dial-back service, when configured, about ports 80 and 443.
func (rt *Router) httpsExternalPorts(ctx context.Context) map[string]string {
	if url, _ := rt.reachabilitySettings(ctx); url == "" {
		return nil
	}
	out := map[string]string{}
	for _, p := range rt.buildReachability(ctx, reachabilityDeps{dialer: &net.Dialer{}}).Ports {
		out[p.Name] = p.External
	}
	return out
}

func httpsSeverity(s domaindoctor.State) string {
	switch s {
	case domaindoctor.StateFail:
		return httpsError
	case domaindoctor.StateWarn:
		return httpsWarn
	}
	return httpsOK
}

func httpsMessage(ch domaindoctor.Check) string {
	msg := ch.Detail
	if ch.Fix != nil && ch.Fix.Summary != "" && ch.State != domaindoctor.StatePass {
		msg = strings.TrimPrefix(msg+". "+ch.Fix.Summary, ". ")
	}
	if msg == "" {
		msg = ch.Title
	}
	return msg
}

func (c *httpsCheckRun) dnsFindings() {
	for _, id := range []string{domaindoctor.IDDNSResolves, domaindoctor.IDDNSPointsHere, domaindoctor.IDDNSAAAA} {
		ch, ok := c.check(id)
		if !ok || ch.State == domaindoctor.StateSkipped {
			continue
		}
		var fix *httpsFix
		if ch.State == domaindoctor.StateFail && len(c.report.Records) > 0 {
			rec := c.report.Records[0]
			fix = &httpsFix{ID: httpsFixDNS, Label: "Set the DNS record", Record: rec.Name + " " + rec.Type + " " + rec.Value,
				CLI: c.cli + " domains diagnose " + c.domain + " --fix"}
		}
		c.add(id, httpsSeverity(ch.State), ch.Title, httpsMessage(ch), fix)
	}
}

func (c *httpsCheckRun) proxyFindings() {
	ch, ok := c.check(domaindoctor.IDDNSProxied)
	switch {
	case ok && ch.State == domaindoctor.StateWarn:
		c.add("proxy", httpsWarn, ch.Title, httpsMessage(ch),
			&httpsFix{ID: httpsFixProxyMode, Label: "Set Full (strict) in Cloudflare", Record: httpsProxyModeText})
	case c.facts.TLSTerminatedUpstream:
		c.add("proxy", httpsOK, "Your own proxy terminates TLS", "certificates are issued and renewed by the proxy in front of this server", nil)
	}
}

func (c *httpsCheckRun) portFindings() {
	ch80, has80 := c.check(domaindoctor.IDPort80)
	local80 := domaindoctor.StateSkipped
	if has80 {
		local80 = ch80.State
	}
	local443 := domaindoctor.StateSkipped
	switch {
	case c.tls.called && c.tls.err == nil:
		local443 = domaindoctor.StatePass
	case c.tls.called:
		if ch, ok := c.check(domaindoctor.IDTLS); ok {
			local443 = ch.State
		}
	}
	c.portFinding("port80", "80", c.external["http"], local80, ch80.Detail)
	var detail string
	if c.tls.err != nil {
		detail = c.tls.err.Error()
	}
	c.portFinding("port443", "443", c.external["https"], local443, detail)
}

func (c *httpsCheckRun) portFinding(id, port, external string, local domaindoctor.State, detail string) {
	title := "Port " + port
	switch {
	case external == reachability.ExternalReachable:
		c.add(id, httpsOK, title+" is reachable", "port "+port+" answers from the internet", nil)
	case external == reachability.ExternalUnreachable:
		c.add(id, httpsError, title+" is blocked", "port "+port+" is not reachable from the internet; open it in the server and cloud firewall", nil)
	case local == domaindoctor.StateFail:
		c.add(id, httpsError, title+" does not answer", detail+"; open port "+port+" and check nothing else owns it", nil)
	case local == domaindoctor.StatePass:
		c.add(id, httpsOK, title+" answers", "answers when probed from this server; reachability from the internet is unknown", nil)
	default:
		if detail == "" {
			detail = c.report.ProbeNote
		}
		c.add(id, httpsWarn, title+" reachability is unknown", strings.TrimSuffix("could not check port "+port+": "+detail, ": "), nil)
	}
}

func (c *httpsCheckRun) ownCertFix() *httpsFix {
	return &httpsFix{ID: httpsFixOwnCert, Label: "Use your own certificate",
		CLI: c.cli + " certs library add --name NAME --cert-file cert.pem --key-file key.pem --chain-file chain.pem",
		API: "POST /api/v1/tls/library"}
}

// retryFix is nil when there is no app route to renew, or an own certificate blocks renewal.
func (c *httpsCheckRun) retryFix() *httpsFix {
	if c.facts.App == "" || c.app == standalone.Scope || c.ownCert {
		return nil
	}
	return &httpsFix{ID: httpsFixRetry, Label: "Retry issuance",
		CLI: c.cli + " domains tls-cert renew " + c.app + " " + c.domain,
		API: "POST /api/v1/apps/" + c.app + "/domains/" + c.domain + "/cert/renew"}
}

func (c *httpsCheckRun) policyFindings(ownSource string) {
	if c.internal {
		c.add("internal_name", httpsOK, "Internal name", c.domain+" is an internal name: the internal issuer signs it and no public certificate is ordered. Visiting machines must trust that root.", nil)
	}
	switch ownSource {
	case "upload":
		c.add("coverage", httpsOK, "Own certificate uploaded for this domain", "the uploaded certificate is served; it does not renew automatically", nil)
	case "library":
		c.add("coverage", httpsOK, "Covered by an own certificate", "a certificate in the own certificates library serves this domain", nil)
	}
}

// acmeIssuer is the CAA identity of the configured certificate authority.
func acmeIssuer(directoryURL string) (name string, caaDomains []string) {
	if strings.Contains(strings.ToLower(directoryURL), "zerossl") {
		return "ZeroSSL", []string{"sectigo.com", "comodoca.com"}
	}
	return "Let's Encrypt", []string{"letsencrypt.org"}
}

// httpsCAAFinding replaces the doctor's CAA check, which only knows Let's Encrypt.
func (rt *Router) httpsCAAFinding(ctx context.Context, c *httpsCheckRun) {
	if c.internal || c.ownCert || c.facts.TLSTerminatedUpstream || !c.facts.ACMEEnabled || c.probes.DNS == nil {
		return
	}
	var directory string
	if s, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil {
		directory = s.ACMEDirectoryURL
	}
	name, issuers := acmeIssuer(directory)
	pctx, cancel := context.WithTimeout(ctx, envDuration(envDomainDoctorProbeTimeout, defaultDomainDoctorProbe))
	defer cancel()
	recs, err := c.probes.DNS.CAA(pctx, c.domain)
	if err != nil {
		c.add("caa", httpsWarn, "CAA records could not be checked", "the CAA lookup failed, try again", nil)
		return
	}
	tag := "issue"
	if strings.HasPrefix(c.domain, "*.") && slices.ContainsFunc(recs, func(r domaindoctor.CAARecord) bool { return r.Tag == "issuewild" }) {
		tag = "issuewild"
	}
	present, allowed := false, false
	for _, r := range recs {
		if r.Tag != tag {
			continue
		}
		present = true
		value, _, _ := strings.Cut(r.Value, ";")
		allowed = allowed || slices.Contains(issuers, strings.ToLower(strings.TrimSpace(value)))
	}
	if !present || allowed {
		c.add("caa", httpsOK, "CAA allows "+name, "CAA records do not block the configured issuer", nil)
		return
	}
	record := recs[0].Name + " CAA 0 " + tag + " \"" + issuers[0] + "\""
	c.add("caa", httpsError, "CAA records block "+name, "CAA at "+recs[0].Name+" does not allow "+issuers[0]+"; add the record, then retry issuance",
		&httpsFix{ID: httpsFixCAA, Label: "Add the CAA record", Record: record})
}

// httpsIssuanceFindings reports the CA's last error, rate limits and stalled renewals.
func (rt *Router) httpsIssuanceFindings(ctx context.Context, c *httpsCheckRun) error {
	if c.internal || c.facts.TLSTerminatedUpstream {
		return nil
	}
	st, err := rt.domainCertStatus(ctx, c.domain)
	if err != nil {
		return err
	}
	errText := st.Explanation
	if errText == "" {
		errText = st.Error
	}
	if errText == "" && c.facts.ACMEFailure != nil {
		errText = domaindoctor.ExplainACME(c.facts.ACMEFailure.Error)
	}
	switch {
	case c.ownCert:
		return nil
	case st.NextSafeAt != nil:
		c.add("rate_limit", httpsError, "Certificate authority rate limit",
			strings.TrimSpace("wait until "+st.NextSafeAt.UTC().Format(time.RFC3339)+" before retrying. "+errText), c.ownCertFix())
	case errText != "":
		c.add("acme", httpsError, "Certificate issuance is failing", errText, c.retryFix())
	default:
		ch, ok := c.check(domaindoctor.IDStoredCert)
		if ok && (ch.State == domaindoctor.StateFail || ch.State == domaindoctor.StateWarn) {
			c.add("renewal", httpsSeverity(ch.State), ch.Title, httpsMessage(ch), c.retryFix())
		}
	}
	return nil
}

// servedFindings judges the chain this server presented for the domain.
func (c *httpsCheckRun) servedFindings() {
	ch, ok := c.check(domaindoctor.IDTLS)
	if !c.tls.called || c.tls.err != nil || !ok {
		c.add("served_chain", httpsWarn, "Served certificate not checked", "no TLS handshake completed, so the chain, expiry and names are unknown", nil)
		return
	}
	severity, message := httpsSeverity(ch.State), httpsMessage(ch)
	var fix *httpsFix
	if severity != httpsOK {
		fix = c.retryFix()
		if c.ownCert || fix == nil {
			fix = c.ownCertFix()
		}
	}
	if severity == httpsError && !c.tls.cert.Verified && (c.internal || c.ownCert) && c.validLeaf() {
		severity, fix = httpsWarn, nil
		message = "the chain is signed by a private authority this server does not trust; visiting machines must trust its root. " + c.tls.cert.VerifyError
	}
	if severity == httpsOK {
		message = "complete chain, not expired, names match. " + ch.Detail
	}
	c.add("served_chain", severity, ch.Title, strings.TrimSpace(message), fix)
}

func (c *httpsCheckRun) validLeaf() bool {
	leaf := &x509.Certificate{DNSNames: c.tls.cert.DNSNames}
	return c.tls.cert.NotAfter.After(c.report.CheckedAt) && leaf.VerifyHostname(wildcardProbeHost(c.domain)) == nil
}

func (c *httpsCheckRun) platformFindings() {
	for _, id := range []string{domaindoctor.IDAppRunning, domaindoctor.IDHeldBack, domaindoctor.IDProxyPorts, domaindoctor.IDRedirects} {
		if ch, ok := c.check(id); ok && (ch.State == domaindoctor.StateFail || ch.State == domaindoctor.StateWarn) {
			c.add(id, httpsSeverity(ch.State), ch.Title, httpsMessage(ch), nil)
		}
	}
}
