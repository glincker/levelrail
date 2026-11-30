package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/domainconnect"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Domain Connect one-click DNS (ADR 091). The install holds no signing key and
// never marks DNS as done from a redirect: success is the DNS check passing.

const (
	auditDomainConnectStart    = "domainconnect.start"
	auditDomainConnectReturn   = "domainconnect.return"
	auditDomainConnectVerified = "domainconnect.verified"

	domainConnectKeyPurpose = "domainconnect-state-v1"
	domainConnectReturnPath = "/api/v1/domains/dns/connect/return"
	domainConnectPageBase   = "/settings/platform/ingress"
	dcProbeLabel            = "lr-dc-check"
	dcErrorMax              = 200
)

type domainConnectDiscoverer interface {
	Discover(ctx context.Context, domain string) (*domainconnect.Discovery, error)
}

// dcExisting is what public DNS says about the target name before a flow starts.
type dcExisting struct {
	Addrs []string
	CNAME string
}

type domainConnectResult struct {
	Domain   string    `json:"domain"`
	At       time.Time `json:"at"`
	Error    string    `json:"error,omitempty"`
	verified bool
}

type domainConnectState struct {
	mu       sync.Mutex
	disc     domainConnectDiscoverer // nil builds one from the settings; tests stub it
	discCfg  domainconnect.Config
	built    domainConnectDiscoverer
	lookup   func(ctx context.Context, name string) (dcExisting, error) // nil uses public DNS; tests stub it
	now      func() time.Time
	starts   map[string][]time.Time
	usedNonc map[string]time.Time
	last     map[string]*domainConnectResult
}

func (s *domainConnectState) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// domainConnectActive is true only when the flag is on and the signer and provider id are set.
func (rt *Router) domainConnectActive(ctx context.Context) bool {
	rs := rt.runtimeSettings
	return rs != nil && rs.Bool(ctx, runtimesettings.KeyDomainConnectEnabled) &&
		rs.String(ctx, runtimesettings.KeyDomainConnectSignerURL) != "" &&
		rs.String(ctx, runtimesettings.KeyDomainConnectProviderID) != ""
}

func (rt *Router) domainConnectDiscoverer(ctx context.Context) (domainConnectDiscoverer, error) {
	st := &rt.dcState
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.disc != nil {
		return st.disc, nil
	}
	rs := rt.runtimeSettings
	cfg := domainconnect.Config{
		DiscoveryTimeout: rs.Duration(ctx, runtimesettings.KeyDomainConnectDiscoveryWait),
		CacheTTL:         rs.Duration(ctx, runtimesettings.KeyDomainConnectCacheTTL),
		MaxResponseBytes: int64(rs.Int(ctx, runtimesettings.KeyDomainConnectMaxResponse)),
	}
	if st.built != nil && st.discCfg == cfg {
		return st.built, nil
	}
	d, err := domainconnect.NewDiscoverer(cfg)
	if err != nil {
		return nil, err
	}
	st.built, st.discCfg = d, cfg
	return d, nil
}

func (rt *Router) domainConnectKey() []byte {
	d, ok := rt.secrets.(interface{ DeriveKey(string) []byte })
	if !ok {
		return nil
	}
	return d.DeriveKey(domainConnectKeyPurpose)
}

// domainConnectOrigin is the dashboard origin the provider returns the browser to.
func (rt *Router) domainConnectOrigin(r *http.Request) (string, error) {
	raw := rt.dashboardURL()
	if raw == "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		raw = scheme + "://" + r.Host
	}
	_, origin, err := domainconnect.ParseReturnURL(raw)
	return origin, err
}

// domainConnectServerIP picks the address the record must point at, IPv4 first.
func (rt *Router) domainConnectServerIP(ctx context.Context) string {
	var v6 string
	for _, raw := range rt.detectedPublicIPs(ctx) {
		ip, err := netip.ParseAddr(raw)
		if err != nil {
			continue
		}
		if ip.Is4() {
			return ip.String()
		}
		if v6 == "" {
			v6 = ip.String()
		}
	}
	if v6 != "" {
		return v6
	}
	if ip, err := netip.ParseAddr(rt.publicHost); err == nil {
		return ip.String()
	}
	return ""
}

func (rt *Router) domainConnectLookup(ctx context.Context, name string) (dcExisting, error) {
	if f := rt.dcState.lookup; f != nil {
		return f(ctx, name)
	}
	ctx, cancel := context.WithTimeout(ctx, rt.runtimeSettings.Duration(ctx, runtimesettings.KeyDomainConnectDiscoveryWait))
	defer cancel()
	var out dcExisting
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, name)
	var dnsErr *net.DNSError
	if err != nil && (!errors.As(err, &dnsErr) || !dnsErr.IsNotFound) {
		return out, err
	}
	for _, a := range addrs {
		out.Addrs = append(out.Addrs, a.IP.String())
	}
	if cname, cerr := net.DefaultResolver.LookupCNAME(ctx, name); cerr == nil {
		if c := strings.TrimSuffix(strings.ToLower(cname), "."); c != name {
			out.CNAME = c
		}
	}
	return out, nil
}

type domainConnectConflict struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// dcConflicts lists records that the template would replace: a CNAME always
// conflicts, A and AAAA replace each other, an identical address is no change.
func dcConflicts(name, ip string, ex dcExisting) []domainConnectConflict {
	var out []domainConnectConflict
	if ex.CNAME != "" {
		out = append(out, domainConnectConflict{Type: "CNAME", Name: name, Value: ex.CNAME})
		return out
	}
	for _, a := range ex.Addrs {
		if a == ip {
			continue
		}
		t := "A"
		if p, err := netip.ParseAddr(a); err == nil && p.Is6() {
			t = "AAAA"
		}
		out = append(out, domainConnectConflict{Type: t, Name: name, Value: a})
	}
	return out
}

func (rt *Router) domainConnectAllowStart(actor string) bool {
	st := &rt.dcState
	limit := rt.runtimeSettings.Int(context.Background(), runtimesettings.KeyDomainConnectStartRate)
	now := st.clock()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.starts == nil {
		st.starts = map[string][]time.Time{}
	}
	kept := st.starts[actor][:0]
	for _, t := range st.starts[actor] {
		if now.Sub(t) < time.Hour {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		st.starts[actor] = kept
		return false
	}
	st.starts[actor] = append(kept, now)
	return true
}

type domainConnectStartRequest struct {
	Kind    string `json:"kind"`
	Confirm bool   `json:"confirm"`
}

type domainConnectStartResponse struct {
	URL          string                  `json:"url,omitempty"`
	ProviderName string                  `json:"provider_name,omitempty"`
	Zone         string                  `json:"zone,omitempty"`
	Host         string                  `json:"host,omitempty"`
	Kind         string                  `json:"kind"`
	IP           string                  `json:"ip,omitempty"`
	NeedsConfirm bool                    `json:"needs_confirm,omitempty"`
	Conflicts    []domainConnectConflict `json:"conflicts,omitempty"`
}

// handleDomainConnectStart handles POST /api/v1/domains/{domain}/dns/connect/start (root).
func (rt *Router) handleDomainConnectStart(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !rt.domainConnectActive(ctx) {
		writeError(w, http.StatusNotFound, "Domain Connect is not enabled")
		return
	}
	var req domainConnectStartRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Kind == "" {
		req.Kind = domainconnect.KindApp
	}
	if req.Kind != domainconnect.KindApp && req.Kind != domainconnect.KindPreview {
		writeError(w, http.StatusBadRequest, "kind must be app or preview")
		return
	}
	domain, err := domainconnect.NormalizeDomain(r.PathValue("domain"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid domain")
		return
	}
	actor := rt.accessActor(r)
	if !rt.domainConnectAllowStart(actor.id) {
		writeError(w, http.StatusTooManyRequests, "too many Domain Connect starts, try again later")
		return
	}
	key := rt.domainConnectKey()
	if key == nil {
		writeError(w, http.StatusServiceUnavailable, "no master key is loaded, Domain Connect cannot sign its flow")
		return
	}
	disc, derr := rt.domainConnectDiscoverer(ctx)
	if derr != nil {
		writeError(w, http.StatusInternalServerError, "Domain Connect is misconfigured")
		return
	}
	found, derr := disc.Discover(ctx, domain)
	if derr != nil || found == nil || !found.SyncAvailable {
		writeError(w, http.StatusUnprocessableEntity, "this domain's DNS provider does not offer Domain Connect, use an API token or add the records by hand")
		return
	}
	ip := rt.domainConnectServerIP(ctx)
	if ip == "" {
		writeError(w, http.StatusUnprocessableEntity, "the server's public address is not known yet")
		return
	}
	target := domain
	if req.Kind == domainconnect.KindPreview {
		target = dcProbeLabel + "." + domain
	}
	ex, lerr := rt.domainConnectLookup(ctx, target)
	if lerr != nil {
		rt.logger.Warn("api: domain connect existing record lookup failed", slog.String("error", lerr.Error()))
		writeError(w, http.StatusBadGateway, "could not read the current DNS records for this name")
		return
	}
	out := domainConnectStartResponse{Kind: req.Kind, ProviderName: found.ProviderName, Zone: found.Zone, Host: found.Host, IP: ip}
	if cs := dcConflicts(domain, ip, ex); len(cs) > 0 && !req.Confirm {
		out.NeedsConfirm, out.Conflicts = true, cs
		writeJSON(w, http.StatusConflict, out)
		return
	}
	origin, oerr := rt.domainConnectOrigin(r)
	if oerr != nil {
		writeError(w, http.StatusUnprocessableEntity, "the dashboard address is not an https URL, set the dashboard URL first")
		return
	}
	nonce, nerr := domainconnect.NewNonce()
	if nerr != nil {
		writeError(w, http.StatusInternalServerError, "could not start the flow")
		return
	}
	ttl := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyDomainConnectFlowTTL)
	state, serr := domainconnect.SignState(key, origin, domain, nonce, ttl, rt.dcState.clock())
	if serr != nil {
		writeError(w, http.StatusInternalServerError, "could not start the flow")
		return
	}
	u, uerr := domainconnect.BuildSignerURL(domainconnect.SignerRequest{
		SignerURL: rt.runtimeSettings.String(ctx, runtimesettings.KeyDomainConnectSignerURL),
		Domain:    found.Zone, Host: found.Host, Kind: req.Kind, IP: ip,
		ReturnURL: origin + domainConnectReturnPath, State: state,
	})
	if uerr != nil {
		writeError(w, http.StatusInternalServerError, "could not build the connection link")
		return
	}
	out.URL = u
	rt.dcRecordStart(domain)
	rt.auditDomainConnect(r, auditDomainConnectStart, domain, http.StatusOK, fmt.Sprintf(`{"kind":%q,"provider":%q}`, req.Kind, found.ProviderName))
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) dcRecordStart(domain string) {
	st := &rt.dcState
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.last == nil {
		st.last = map[string]*domainConnectResult{}
	}
	st.last[domain] = &domainConnectResult{Domain: domain}
}

// handleDomainConnectReturn handles GET /api/v1/domains/dns/connect/return (root).
// The result is a hint only: it is recorded and the browser goes back to the
// dashboard, which then runs the DNS check.
func (rt *Router) handleDomainConnectReturn(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !rt.domainConnectActive(ctx) {
		writeError(w, http.StatusNotFound, "Domain Connect is not enabled")
		return
	}
	key := rt.domainConnectKey()
	origin, oerr := rt.domainConnectOrigin(r)
	if key == nil || oerr != nil {
		writeError(w, http.StatusBadRequest, "the connection result is not valid")
		return
	}
	claims, err := domainconnect.VerifyState(key, r.URL.Query().Get("state"), origin, rt.dcState.clock())
	if err != nil || !rt.dcUseNonce(claims) {
		writeError(w, http.StatusBadRequest, "the connection result is not valid or has expired")
		return
	}
	msg := strings.TrimSpace(r.URL.Query().Get("error"))
	if len(msg) > dcErrorMax {
		msg = msg[:dcErrorMax]
	}
	rt.dcSetResult(claims.Domain, msg)
	result := "returned"
	if msg != "" {
		result = "error"
	}
	rt.auditDomainConnect(r, auditDomainConnectReturn, claims.Domain, http.StatusOK, fmt.Sprintf(`{"result":%q,"error":%q}`, result, msg))
	q := url.Values{"domain_connect": {result}, "domain": {claims.Domain}}
	http.Redirect(w, r, origin+domainConnectPageBase+"?"+q.Encode(), http.StatusSeeOther)
}

// dcUseNonce makes a flow token single use until it would expire anyway.
func (rt *Router) dcUseNonce(c domainconnect.Claims) bool {
	st := &rt.dcState
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.usedNonc == nil {
		st.usedNonc = map[string]time.Time{}
	}
	now := st.clock()
	for n, exp := range st.usedNonc {
		if now.After(exp) {
			delete(st.usedNonc, n)
		}
	}
	if _, dup := st.usedNonc[c.Nonce]; dup {
		return false
	}
	st.usedNonc[c.Nonce] = time.Unix(c.Expiry, 0)
	return true
}

func (rt *Router) dcSetResult(domain, msg string) {
	st := &rt.dcState
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.last == nil {
		st.last = map[string]*domainConnectResult{}
	}
	st.last[domain] = &domainConnectResult{Domain: domain, At: st.clock(), Error: msg}
}

type domainConnectStatusResponse struct {
	Enabled      bool                 `json:"enabled"`
	Available    bool                 `json:"available"`
	ProviderName string               `json:"provider_name,omitempty"`
	Zone         string               `json:"zone,omitempty"`
	Last         *domainConnectResult `json:"last_result,omitempty"`
	DNSStatus    string               `json:"dns_status,omitempty"`
	DNSOK        bool                 `json:"dns_ok"`
}

// handleDomainConnectStatus handles GET /api/v1/domains/{domain}/dns/connect/status (root).
func (rt *Router) handleDomainConnectStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := domainConnectStatusResponse{}
	if !rt.domainConnectActive(ctx) {
		writeJSON(w, http.StatusOK, out)
		return
	}
	out.Enabled = true
	domain, err := domainconnect.NormalizeDomain(r.PathValue("domain"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid domain")
		return
	}
	if disc, derr := rt.domainConnectDiscoverer(ctx); derr == nil {
		if found, ferr := disc.Discover(ctx, domain); ferr == nil && found != nil && found.SyncAvailable {
			out.Available, out.ProviderName, out.Zone = true, found.ProviderName, found.Zone
		}
	}
	st := &rt.dcState
	st.mu.Lock()
	last := st.last[domain]
	if last != nil {
		cp := *last
		out.Last = &cp
	}
	st.mu.Unlock()
	if last == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	checkName := domain
	if r.URL.Query().Get("kind") == domainconnect.KindPreview {
		checkName = dcProbeLabel + "." + domain
	}
	chk := rt.runDomainCheck(ctx, checkName, rt.domainConnectServerIP(ctx), false)
	out.DNSStatus = chk.Status
	out.DNSOK = chk.Status == domainCheckStatusConnected
	if out.DNSOK && rt.dcMarkVerified(domain) {
		rt.auditDomainConnect(r, auditDomainConnectVerified, domain, http.StatusOK, "")
	}
	writeJSON(w, http.StatusOK, out)
}

// dcMarkVerified is true once per flow, so polling writes one audit row.
func (rt *Router) dcMarkVerified(domain string) bool {
	st := &rt.dcState
	st.mu.Lock()
	defer st.mu.Unlock()
	l := st.last[domain]
	if l == nil || l.verified {
		return false
	}
	l.verified = true
	return true
}

// auditDomainConnect writes a named audit row for a Domain Connect step.
func (rt *Router) auditDomainConnect(r *http.Request, action, domain string, status int, detail string) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: domain connect audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, Path: "/api/v1/domains/dns/connect#" + domain, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: action, Detail: detail,
	}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil && !errors.Is(err, context.Canceled) {
		rt.logger.Warn("api: domain connect audit save failed", slog.String("error", err.Error()))
	}
}
