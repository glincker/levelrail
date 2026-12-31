package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudflareCertIDPrefix   = "cfoc_"
	cloudflareCertBodyLimit  = 1 << 14
	cloudflareCertMaxHosts   = 10
	cloudflareCertDefaultTTL = 365
	// cloudflareCertInUseSkew absorbs the rounding between a certificate expiry and the stored row.
	cloudflareCertInUseSkew = 2 * time.Second
	// cloudflareCertMaxZones bounds the per-zone Cloudflare calls one list makes.
	cloudflareCertMaxZones = 100
)

var cloudflareCertHostRE = lazyre.New(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,63}$`)

// cloudflareOriginCertStore is the catalog surface for issued origin certificates; *store.DB satisfies it.
type cloudflareOriginCertStore interface {
	CreateCloudflareOriginCert(ctx context.Context, c store.CloudflareOriginCert) error
	GetCloudflareOriginCert(ctx context.Context, orgID, id string) (store.CloudflareOriginCert, error)
	ListCloudflareOriginCerts(ctx context.Context, orgID, zoneID string) ([]store.CloudflareOriginCert, error)
	DeleteCloudflareOriginCert(ctx context.Context, orgID, id string) error
}

func (rt *Router) cloudflareCertStore() (cloudflareOriginCertStore, bool) {
	// ref: 1d335ccb6d7b
	s, ok := rt.cloudflareInventory.(cloudflareOriginCertStore)
	return s, ok
}

func (rt *Router) cloudflareCertStoreOr501(w http.ResponseWriter) (cloudflareOriginCertStore, bool) {
	s, ok := rt.cloudflareCertStore()
	if !ok {
		writeCloudflareError(w, http.StatusNotImplemented, "not_available", "origin certificates are not available on this control plane")
	}
	return s, ok
}

// cloudflareCertsListScope is the account, or the zone when the list is narrowed to one.
func cloudflareCertsListScope(r *http.Request) store.CloudflareScope {
	if z := r.URL.Query().Get("zone"); z != "" {
		return store.CloudflareScope{Zone: z, Area: "edge"}
	}
	return store.CloudflareScope{}
}

// cloudflareCertsIssueScope reads the zone from the body without consuming it.
func cloudflareCertsIssueScope(r *http.Request) store.CloudflareScope {
	if r.Body == nil {
		return store.CloudflareScope{Area: "edge"}
	}
	head, _ := io.ReadAll(io.LimitReader(r.Body, cloudflareCertBodyLimit+1))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
	var peek struct {
		ZoneID string `json:"zone_id"`
	}
	_ = json.Unmarshal(head, &peek)
	return store.CloudflareScope{Zone: peek.ZoneID, Area: "edge"}
}

// cloudflareCertsRevokeScope follows the certificate to its zone so a zone grant covers its own certs only.
func (rt *Router) cloudflareCertsRevokeScope(r *http.Request) store.CloudflareScope {
	if s, ok := rt.cloudflareCertStore(); ok {
		if c, err := s.GetCloudflareOriginCert(r.Context(), store.DefaultTeamID, r.PathValue("id")); err == nil {
			return store.CloudflareScope{Zone: c.ZoneID, Area: "edge"}
		}
	}
	return store.CloudflareScope{Area: "edge"}
}

func cloudflareSSLModeScope(r *http.Request) store.CloudflareScope {
	return store.CloudflareScope{Zone: r.PathValue("zone_id"), Area: "edge"}
}

// certsConsole returns the hub client for ssl features, or the source state naming why it is absent.
func (rt *Router) certsConsole(ctx context.Context) (*cloudflarehub.Console, string) {
	if rt.cloudflareHub == nil {
		return nil, "not_connected"
	}
	tok, err := rt.cloudflareHub.TokenFor(ctx, cloudflarehub.FeatureSSL)
	if err != nil {
		return nil, "unavailable"
	}
	if tok == "" {
		return nil, "not_connected"
	}
	c := cloudflarehub.NewConsole(tok)
	if cloudflareConsoleBase != "" {
		c = c.WithBase(cloudflareConsoleBase)
	}
	return c, "ok"
}

// certSourceState maps a Cloudflare error to the source state the list reports.
func certSourceState(err error) string {
	var forbidden *cloudflarehub.ForbiddenError
	if errors.As(err, &forbidden) {
		return "forbidden"
	}
	return "unavailable"
}

type cloudflareCertInstall struct {
	App    string `json:"app"`
	Domain string `json:"domain"`
}

type cloudflareOriginCertView struct {
	ID               string                  `json:"id"`
	Hosts            []string                `json:"hosts"`
	KeyType          string                  `json:"key_type"`
	ExpiresAt        string                  `json:"expires_at"`
	Installed        []cloudflareCertInstall `json:"installed"`
	LevelrailManaged bool                    `json:"levelrail_managed"`
}

type cloudflareCertZone struct {
	ZoneID  string                     `json:"zone_id"`
	Zone    string                     `json:"zone"`
	SSLMode string                     `json:"ssl_mode"`
	Edge    []cloudflarehub.EdgeCert   `json:"edge"`
	Origin  []cloudflareOriginCertView `json:"origin"`
	// Source says which side the group's rows come from; managed_by marks a connected Cloudflare zone.
	Source    string `json:"source"`
	ManagedBy string `json:"managed_by"`
}

type cloudflareCertList struct {
	Zones   []cloudflareCertZone `json:"zones"`
	Sources map[string]string    `json:"sources"`
}

func fmtCertTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// certInstalled returns where a catalog certificate is still the one served; a replaced or cleared install does not count.
func (rt *Router) certInstalled(ctx context.Context, c store.CloudflareOriginCert) []cloudflareCertInstall {
	if c.InstallDomain == "" {
		return []cloudflareCertInstall{}
	}
	cur, found, err := rt.domainTLSCert.GetDomainTLSCert(ctx, c.InstallDomain)
	if err != nil || !found || cur.ExpiresAt.Sub(c.ExpiresAt).Abs() > cloudflareCertInUseSkew {
		return []cloudflareCertInstall{}
	}
	return []cloudflareCertInstall{{App: c.InstallApp, Domain: c.InstallDomain}}
}

func (rt *Router) handleListCloudflareCertificates(w http.ResponseWriter, r *http.Request) {
	source, ok := readSource(w, r)
	if !ok {
		return
	}
	zoneFilter := r.URL.Query().Get("zone")
	if zoneFilter != "" && !cloudflareZoneIDRE.MatchString(zoneFilter) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_zone_id", "the zone must be given as its 32 character id")
		return
	}
	cs, ok := rt.cloudflareCertStoreOr501(w)
	if !ok {
		return
	}
	managed, err := cs.ListCloudflareOriginCerts(r.Context(), store.DefaultTeamID, zoneFilter)
	if err != nil {
		rt.internalError(w, "api: list cloudflare origin certs", err)
		return
	}
	out := cloudflareCertList{Zones: []cloudflareCertZone{}, Sources: map[string]string{}}
	byZone := map[string]*cloudflareCertZone{}
	zoneOf := func(id, name string) *cloudflareCertZone {
		z := byZone[id]
		if z == nil {
			z = &cloudflareCertZone{ZoneID: id, Zone: name, Edge: []cloudflarehub.EdgeCert{}, Origin: []cloudflareOriginCertView{}}
			byZone[id] = z
		} else if z.Zone == "" {
			z.Zone = name
		}
		return z
	}
	c, state := rt.certsConsole(r.Context())
	out.Sources["cloudflare"] = state
	seen := map[string]bool{}
	if c != nil {
		rt.fillLiveCerts(r.Context(), c, zoneFilter, managed, zoneOf, seen, out.Sources)
	}
	for _, m := range managed {
		if seen[m.CFID] {
			continue
		}
		z := zoneOf(m.ZoneID, m.Zone)
		z.Origin = append(z.Origin, rt.managedCertView(r.Context(), m))
	}
	hidden, ok := rt.cloudflareZoneDenied(w, r, AbilityRead, "edge")
	if !ok {
		return
	}
	for id, z := range byZone {
		if hidden(id) {
			continue
		}
		// Edge certificates are Cloudflare's rows, the origin catalog is Levelrail's.
		switch source {
		case sourceCloudflare:
			z.Origin = []cloudflareOriginCertView{}
		case sourceLevelrail:
			z.Edge = []cloudflarehub.EdgeCert{}
		}
		if source != sourceAll && len(z.Edge)+len(z.Origin) == 0 {
			continue
		}
		z.Source, z.ManagedBy = sourceCloudflare, sourceCloudflare
		if source == sourceLevelrail {
			z.Source = sourceLevelrail
		}
		out.Zones = append(out.Zones, *z)
	}
	sort.Slice(out.Zones, func(i, j int) bool {
		return out.Zones[i].Zone+out.Zones[i].ZoneID < out.Zones[j].Zone+out.Zones[j].ZoneID
	})
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) managedCertView(ctx context.Context, m store.CloudflareOriginCert) cloudflareOriginCertView {
	return cloudflareOriginCertView{ID: m.ID, Hosts: m.Hosts, KeyType: m.KeyType, ExpiresAt: fmtCertTime(m.ExpiresAt), Installed: rt.certInstalled(ctx, m), LevelrailManaged: true}
}

// fillLiveCerts adds what Cloudflare reports per zone and downgrades the source state on the first failure.
func (rt *Router) fillLiveCerts(ctx context.Context, c *cloudflarehub.Console, zoneFilter string, managed []store.CloudflareOriginCert, zoneOf func(id, name string) *cloudflareCertZone, seen map[string]bool, sources map[string]string) {
	var zones []cloudflarehub.Zone
	if zoneFilter != "" {
		ref, err := c.ResolveZoneRef(ctx, zoneFilter)
		if err != nil {
			sources["cloudflare"] = certSourceState(err)
			return
		}
		zones = []cloudflarehub.Zone{{ID: ref.ID, Name: ref.Name}}
	} else {
		all, err := c.Zones(ctx)
		if err != nil {
			sources["cloudflare"] = certSourceState(err)
			return
		}
		zones = all[:min(len(all), cloudflareCertMaxZones)]
	}
	byCF := map[string]store.CloudflareOriginCert{}
	for _, m := range managed {
		byCF[m.CFID] = m
	}
	// Zones are read in parallel up to the fan-out cap; results merge in zone order afterwards.
	type zoneRead struct {
		ssl    string
		edge   []cloudflarehub.EdgeCert
		origin []cloudflarehub.OriginCert
		errs   []error
		oerr   error
	}
	reads := make([]zoneRead, len(zones))
	cloudflarehub.ForEachLimited(ctx, len(zones), func(ctx context.Context, i int) {
		rd := &reads[i]
		if s, err := c.ZoneSettings(ctx, zones[i].ID); err == nil {
			rd.ssl = s.SSL
		} else {
			rd.errs = append(rd.errs, err)
		}
		if edge, err := c.EdgeCerts(ctx, zones[i].ID); err == nil {
			rd.edge = edge
		} else {
			rd.errs = append(rd.errs, err)
		}
		rd.origin, rd.oerr = c.OriginCerts(ctx, zones[i].ID)
	})
	for i, zn := range zones {
		z, rd := zoneOf(zn.ID, zn.Name), reads[i]
		z.SSLMode = rd.ssl
		if rd.edge != nil {
			z.Edge = rd.edge
		}
		for _, err := range rd.errs {
			sources["cloudflare"] = certSourceState(err)
		}
		if rd.oerr != nil {
			sources["cloudflare"] = certSourceState(rd.oerr)
			continue
		}
		for _, o := range rd.origin {
			if m, ok := byCF[o.ID]; ok {
				seen[o.ID] = true
				z.Origin = append(z.Origin, rt.managedCertView(ctx, m))
				continue
			}
			z.Origin = append(z.Origin, cloudflareOriginCertView{ID: o.ID, Hosts: o.Hosts, KeyType: o.KeyType, ExpiresAt: fmtCertTime(o.ExpiresAt), Installed: []cloudflareCertInstall{}})
		}
	}
}

type cloudflareIssueOriginRequest struct {
	ZoneID       string                 `json:"zone_id"`
	Hosts        []string               `json:"hosts"`
	KeyType      string                 `json:"key_type"`
	ValidityDays int                    `json:"validity_days"`
	Install      *cloudflareCertInstall `json:"install"`
	DryRun       bool                   `json:"dry_run"`
}

type cloudflareIssuePlan struct {
	Issue   map[string]any `json:"issue"`
	Install map[string]any `json:"install"`
}

type cloudflareIssueDryRun struct {
	Plan     cloudflareIssuePlan  `json:"plan"`
	Critical bool                 `json:"critical"`
	StepUp   *cloudflareDNSStepUp `json:"step_up,omitempty"`
}

type cloudflareIssuedCert struct {
	ID        string   `json:"id"`
	Hosts     []string `json:"hosts"`
	ExpiresAt string   `json:"expires_at"`
}

type cloudflareIssueResponse struct {
	Certificate cloudflareIssuedCert   `json:"certificate"`
	Installed   *cloudflareCertInstall `json:"installed"`
}

const cloudflareCertReplaceReason = "replaces the certificate a domain serves today"

// validateIssueRequest normalizes the request in place and returns a coded problem, or "" when valid.
func validateIssueRequest(req *cloudflareIssueOriginRequest) (code, msg string) {
	if !cloudflareZoneIDRE.MatchString(req.ZoneID) {
		return "invalid_zone_id", "the zone must be given as its 32 character id"
	}
	if len(req.Hosts) == 0 || len(req.Hosts) > cloudflareCertMaxHosts {
		return "invalid_request", "give between 1 and 10 hostnames"
	}
	for i, h := range req.Hosts {
		req.Hosts[i] = strings.ToLower(strings.TrimSpace(h))
		if !cloudflareCertHostRE.MatchString(req.Hosts[i]) {
			return "invalid_request", "a hostname is not valid: use names like app.example.com or *.example.com"
		}
	}
	if req.KeyType == "" {
		req.KeyType = "ecc"
	}
	if req.KeyType != "ecc" && req.KeyType != "rsa" {
		return "invalid_request", "key_type must be ecc or rsa"
	}
	if req.ValidityDays == 0 {
		req.ValidityDays = cloudflareCertDefaultTTL
	}
	if !slices.Contains(cloudflarehub.OriginValidityDays, req.ValidityDays) {
		return "invalid_request", "validity_days must be one of 7, 30, 90, 365, 730, 1095 or 5475"
	}
	if req.Install == nil || req.Install.App == "" || req.Install.Domain == "" {
		return "install_required", "name the app and domain to install on: the private key is only kept in the domain certificate store"
	}
	req.Install.Domain = strings.ToLower(strings.TrimSpace(req.Install.Domain))
	if !slices.ContainsFunc(req.Hosts, func(p string) bool { return cloudflarehub.CoversHost(p, req.Install.Domain) }) {
		return "invalid_request", "none of the hostnames covers the install domain"
	}
	return "", ""
}

func (rt *Router) handleIssueCloudflareOriginCert(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[cloudflareIssueOriginRequest](w, r, cloudflareCertBodyLimit)
	if !ok {
		return
	}
	if code, msg := validateIssueRequest(&req); code != "" {
		writeCloudflareError(w, http.StatusBadRequest, code, msg)
		return
	}
	cs, ok := rt.cloudflareCertStoreOr501(w)
	if !ok {
		return
	}
	if !rt.requireDomainCertAuthority(w, r, req.Install.App) {
		return
	}
	if rt.domainTLSCertSecrets == nil {
		writeCloudflareError(w, http.StatusNotImplemented, errCodeTLSCertNoMasterKey, msgTLSCertNoMasterKey)
		return
	}
	owns, err := rt.appOwnsDomain(r.Context(), req.Install.App, req.Install.Domain)
	if errors.Is(err, store.ErrServiceNotFound) || (err == nil && !owns) {
		writeCloudflareError(w, http.StatusNotFound, "not_found", "that domain is not one of the app's domains")
		return
	}
	if err != nil {
		rt.internalError(w, "api: cloudflare origin cert: check domain", err)
		return
	}
	c, ok := rt.cloudflareConsoleFor(w, r, cloudflarehub.FeatureSSL, req.Hosts[0])
	if !ok {
		return
	}
	ref, err := c.ResolveZoneRef(r.Context(), req.ZoneID)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: cloudflare origin cert: resolve zone", err)
		return
	}
	for _, h := range req.Hosts {
		if base := strings.TrimPrefix(h, "*."); base != ref.Name && !strings.HasSuffix(base, "."+ref.Name) {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "every hostname must belong to the zone "+ref.Name)
			return
		}
	}
	_, replaces, err := rt.domainTLSCert.GetDomainTLSCert(r.Context(), req.Install.Domain)
	if err != nil {
		rt.internalError(w, "api: cloudflare origin cert: read current cert", err)
		return
	}
	if wantsDryRun(r, req.DryRun) {
		out := cloudflareIssueDryRun{Critical: replaces, Plan: cloudflareIssuePlan{
			Issue:   map[string]any{"hosts": req.Hosts, "validity_days": req.ValidityDays, "key_type": req.KeyType},
			Install: map[string]any{"app": req.Install.App, "domain": req.Install.Domain, "replaces": replaces},
		}}
		if replaces {
			out.StepUp = &cloudflareDNSStepUp{Required: true, Reason: cloudflareCertReplaceReason}
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, replaces, cloudflareCertReplaceReason) {
		return
	}
	keyPEM, csrPEM, err := newOriginKeyAndCSR(req.KeyType, req.Hosts)
	if err != nil {
		rt.internalError(w, "api: cloudflare origin cert: make key", err)
		return
	}
	issued, err := c.CreateOriginCert(r.Context(), req.Hosts, req.KeyType, req.ValidityDays, csrPEM)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: cloudflare origin cert: issue", err)
		return
	}
	leaf, err := validateCertKeyPair(issued.CertificatePEM, keyPEM)
	if err == nil {
		var code, msg string
		if code, msg, err = rt.saveDomainTLSCert(r.Context(), req.Install.Domain, issued.CertificatePEM, keyPEM, leaf); err != nil {
			rt.revokeIssuedOriginCert(c, issued.ID)
			rt.logger.Error("api: cloudflare origin cert: install failed", slog.String("error", err.Error()), slog.String("domain", req.Install.Domain))
			writeCloudflareError(w, http.StatusInternalServerError, code, msg)
			return
		}
	}
	if err != nil {
		rt.revokeIssuedOriginCert(c, issued.ID)
		writeCloudflareError(w, http.StatusBadGateway, "invalid_certificate", "Cloudflare returned a certificate that does not match the key, nothing was installed")
		return
	}
	id, err := newCloudID(cloudflareCertIDPrefix)
	if err == nil {
		_, pid, _, _ := rt.callerPrincipal(r)
		err = cs.CreateCloudflareOriginCert(r.Context(), store.CloudflareOriginCert{ID: id, OrgID: store.DefaultTeamID, ZoneID: ref.ID, Zone: ref.Name, CFID: issued.ID, Hosts: req.Hosts,
			KeyType: req.KeyType, ExpiresAt: leaf.NotAfter, InstallApp: req.Install.App, InstallDomain: req.Install.Domain, CreatedBy: pid, CreatedAt: time.Now().UTC()})
	}
	if err != nil {
		rt.internalError(w, "api: cloudflare origin cert: record", err)
		return
	}
	rt.nudgeReconciler()
	rt.auditCloud(r, "cloudflare.cert.issue", map[string]any{"cert": id, "zone": ref.ID, "hosts": req.Hosts, "app": req.Install.App, "domain": req.Install.Domain})
	writeJSON(w, http.StatusCreated, cloudflareIssueResponse{
		Certificate: cloudflareIssuedCert{ID: id, Hosts: req.Hosts, ExpiresAt: fmtCertTime(leaf.NotAfter)},
		Installed:   req.Install,
	})
}

// revokeIssuedOriginCert undoes a signing whose install failed so no unusable certificate lingers at Cloudflare.
func (rt *Router) revokeIssuedOriginCert(c *cloudflarehub.Console, cfID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.RevokeOriginCert(ctx, cfID); err != nil {
		rt.logger.Error("api: cloudflare origin cert: revoke after failed install", slog.String("error", err.Error()))
	}
}

// newOriginKeyAndCSR makes a fresh key and the CSR Cloudflare signs; the key is returned as PKCS8 PEM for the cert store only.
func newOriginKeyAndCSR(keyType string, hosts []string) (keyPEM, csrPEM string, err error) {
	var signer any
	switch keyType {
	case "rsa":
		k, kerr := rsa.GenerateKey(rand.Reader, 2048)
		if kerr != nil {
			return "", "", kerr
		}
		signer = k
	default:
		k, kerr := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if kerr != nil {
			return "", "", kerr
		}
		signer = k
	}
	der, err := x509.MarshalPKCS8PrivateKey(signer)
	if err != nil {
		return "", "", err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: hosts[0]}, DNSNames: hosts}, signer)
	if err != nil {
		return "", "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr})), nil
}

// requireDomainCertAuthority holds installing or removing a domain certificate to what the tls-cert
// routes need (root on the app), so edge.write cannot reach a domain certificate through the hub.
func (rt *Router) requireDomainCertAuthority(w http.ResponseWriter, r *http.Request, app string) bool {
	ptype, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: cloudflare origin cert: resolve caller", err)
		return false
	}
	policies, err := rt.principalPolicies(r.Context(), ptype, pid)
	if err != nil {
		rt.internalError(w, "api: cloudflare origin cert: policy lookup", err)
		return false
	}
	allowed, hidden, err := rt.authorizeResourceInEnvironment(r.Context(), ptype, pid, abilities, policies, AbilityRoot, resourcePrefixApp+app)
	if err != nil {
		rt.internalError(w, "api: cloudflare origin cert: authorize", err)
		return false
	}
	if !allowed || hidden {
		writeCloudflareError(w, http.StatusForbidden, "domain_cert_root_required", "installing or removing a domain certificate needs root on the app")
		return false
	}
	return true
}

type cloudflareRevokeDryRun struct {
	Plan     map[string]any       `json:"plan"`
	Critical bool                 `json:"critical"`
	StepUp   *cloudflareDNSStepUp `json:"step_up,omitempty"`
}

const cloudflareCertRevokeReason = "revokes an origin certificate"

func (rt *Router) handleRevokeCloudflareOriginCert(w http.ResponseWriter, r *http.Request) {
	cs, ok := rt.cloudflareCertStoreOr501(w)
	if !ok {
		return
	}
	cert, err := cs.GetCloudflareOriginCert(r.Context(), store.DefaultTeamID, r.PathValue("id"))
	if errors.Is(err, store.ErrCloudflareOriginCertNotFound) {
		writeCloudflareError(w, http.StatusNotFound, "not_found", "no origin certificate issued by Levelrail has that id")
		return
	}
	if err != nil {
		rt.internalError(w, "api: cloudflare origin cert: load", err)
		return
	}
	force := r.URL.Query().Get("force") == "true"
	installed := rt.certInstalled(r.Context(), cert)
	if len(installed) > 0 && !force {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "cert_in_use", "message": "the certificate is installed on a domain; remove it there first or force the revoke", "installed": installed})
		return
	}
	if force && len(installed) > 0 {
		// Uninstalling deletes a domain certificate, which the tls-cert routes reserve for root on the app.
		for _, in := range installed {
			if !rt.requireDomainCertAuthority(w, r, in.App) {
				return
			}
		}
	}
	if wantsDryRun(r, false) {
		writeJSON(w, http.StatusOK, cloudflareRevokeDryRun{Critical: true, StepUp: &cloudflareDNSStepUp{Required: true, Reason: cloudflareCertRevokeReason},
			Plan: map[string]any{"revoke": map[string]any{"id": cert.ID, "hosts": cert.Hosts}, "uninstall": installed}})
		return
	}
	if len(installed) > 0 && rt.domainTLSCertSecrets == nil {
		writeCloudflareError(w, http.StatusNotImplemented, errCodeTLSCertNoMasterKey, msgTLSCertNoMasterKey)
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareCertRevokeReason) {
		return
	}
	c, ok := rt.cloudflareConsoleFor(w, r, cloudflarehub.FeatureSSL, certZoneHost(cert.Hosts))
	if !ok {
		return
	}
	if err := c.RevokeOriginCert(r.Context(), cert.CFID); err != nil && !errors.Is(err, cloudflarehub.ErrNotFound) {
		rt.cloudflareConsoleError(w, "api: cloudflare origin cert: revoke", err)
		return
	}
	for _, in := range installed {
		if err := rt.domainTLSCert.DeleteDomainTLSCert(r.Context(), in.Domain); err != nil {
			rt.internalError(w, "api: cloudflare origin cert: uninstall", err, slog.String("domain", in.Domain))
			return
		}
		if err := rt.domainTLSCertSecrets.DeleteAll(r.Context(), store.DomainTLSCertSecretsKey(in.Domain)); err != nil {
			rt.logger.Error("api: cloudflare origin cert: erase stored key failed", slog.String("error", err.Error()), slog.String("domain", in.Domain))
		}
	}
	if err := cs.DeleteCloudflareOriginCert(r.Context(), store.DefaultTeamID, cert.ID); err != nil {
		rt.internalError(w, "api: cloudflare origin cert: forget", err)
		return
	}
	rt.nudgeReconciler()
	rt.auditCloud(r, "cloudflare.cert.revoke", map[string]any{"cert": cert.ID, "zone": cert.ZoneID, "hosts": cert.Hosts, "uninstalled": len(installed)})
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": cert.ID, "uninstalled": installed})
}

type cloudflareSSLModeRequest struct {
	Mode   string `json:"mode"`
	DryRun bool   `json:"dry_run"`
	Force  bool   `json:"force"`
}

type cloudflareSSLModeResult struct {
	ZoneID   string               `json:"zone_id"`
	From     string               `json:"from"`
	Mode     string               `json:"mode"`
	Missing  []string             `json:"missing"`
	Critical bool                 `json:"critical"`
	StepUp   *cloudflareDNSStepUp `json:"step_up,omitempty"`
	DryRun   bool                 `json:"dry_run"`
}

const cloudflareSSLModeReason = "changes how Cloudflare encrypts traffic to the origin"

const cloudflareOriginNotReady = "some proxied hostnames have no valid origin certificate; issue one first or force the change"

func writeOriginNotReady(w http.ResponseWriter, missing []string) {
	writeJSON(w, http.StatusConflict, map[string]any{"error": "origin_not_ready", "message": cloudflareOriginNotReady, "missing": missing})
}

// proxiedHostsWithoutOrigin lists the zone's proxied hostnames, and those covered neither by an
// unexpired origin certificate nor by a public certificate this server holds.
func (rt *Router) proxiedHostsWithoutOrigin(ctx context.Context, c *cloudflarehub.Console, zoneID string, now time.Time) (proxied, missing []string, err error) {
	recs, err := c.ListDNSRecords(ctx, zoneID)
	if err != nil {
		return nil, nil, err
	}
	certs, err := c.OriginCerts(ctx, zoneID)
	if err != nil {
		return nil, nil, err
	}
	held := rt.publicCertSet(ctx)
	missing = []string{}
	for _, rec := range recs {
		if !rec.Proxied || (rec.Type != "A" && rec.Type != "AAAA" && rec.Type != "CNAME") || slices.Contains(proxied, rec.Name) {
			continue
		}
		proxied = append(proxied, rec.Name)
		covered := slices.ContainsFunc(certs, func(oc cloudflarehub.OriginCert) bool {
			return oc.ExpiresAt.After(now) && slices.ContainsFunc(oc.Hosts, func(p string) bool { return cloudflarehub.CoversHost(p, rec.Name) })
		})
		for p := range held {
			covered = covered || cloudflarehub.CoversHost(p, rec.Name)
		}
		if !covered {
			if covered, err = rt.operatorCertTrustedByEdge(ctx, rec.Name, now); err != nil {
				return nil, nil, err
			}
		}
		if !covered {
			missing = append(missing, rec.Name)
		}
	}
	sort.Strings(proxied)
	sort.Strings(missing)
	return proxied, missing, nil
}

// originTrustRoots overrides the system roots in tests.
var originTrustRoots *x509.CertPool

// operatorCertTrustedByEdge reports whether the uploaded or library certificate served for host
// would pass Full (strict): matching name, in date, and from a public CA or the Cloudflare Origin CA.
func (rt *Router) operatorCertTrustedByEdge(ctx context.Context, host string, now time.Time) (bool, error) {
	if rt.domainTLSCert == nil {
		return false, nil
	}
	_, uploaded, err := rt.domainTLSCert.GetDomainTLSCert(ctx, host)
	if err != nil {
		return false, err
	}
	ref := store.DomainTLSCertSecretsKey(host)
	if !uploaded {
		s, ok := rt.domainTLSCert.(tlsLibraryStore)
		if !ok {
			return false, nil
		}
		lib, err := rt.tlsLibraryMatchable(ctx, s)
		if err != nil {
			return false, err
		}
		match, ok := ingress.SelectLibraryCert(tlsLibraryHostName(host), false, lib)
		if !ok {
			return false, nil
		}
		c, found, err := s.GetTLSLibraryCert(ctx, match.ID)
		if err != nil || !found {
			return false, err
		}
		ref = c.Active.SecretRef
	}
	return edgeTrustsChain(rt.tlsLibraryChain(ctx, ref), host, now), nil
}

func edgeTrustsChain(chainPEM, host string, now time.Time) bool {
	var certs []*x509.Certificate
	for block, rest := pem.Decode([]byte(chainPEM)); block != nil; block, rest = pem.Decode(rest) {
		if c, err := x509.ParseCertificate(block.Bytes); err == nil {
			certs = append(certs, c)
		}
	}
	if len(certs) == 0 {
		return false
	}
	leaf := certs[0]
	if leaf.VerifyHostname(host) != nil || now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return false
	}
	// Origin CA roots are in no system pool, so that issuer is recognised by name.
	if strings.Contains(strings.ToLower(leaf.Issuer.String()), "cloudflare origin") {
		return true
	}
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	_, err := leaf.Verify(x509.VerifyOptions{Roots: originTrustRoots, Intermediates: inter, CurrentTime: now})
	return err == nil
}

func (rt *Router) handlePutCloudflareSSLMode(w http.ResponseWriter, r *http.Request) {
	zoneID := r.PathValue("zone_id")
	if !cloudflareZoneIDRE.MatchString(zoneID) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_zone_id", "the zone must be given as its 32 character id")
		return
	}
	req, ok := decodeJSON[cloudflareSSLModeRequest](w, r, cloudflareCertBodyLimit)
	if !ok {
		return
	}
	if !slices.Contains(cloudflarehub.SSLModes, req.Mode) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "mode must be off, flexible, full or strict")
		return
	}
	c, ok := rt.cloudflareConsole(w, r, cloudflarehub.FeatureSSL)
	if !ok {
		return
	}
	cur, err := c.ZoneSettings(r.Context(), zoneID)
	if err != nil {
		rt.cloudflareConsoleError(w, "api: cloudflare ssl mode: read", err)
		return
	}
	res := cloudflareSSLModeResult{ZoneID: zoneID, From: cur.SSL, Mode: req.Mode, Missing: []string{}, Critical: true}
	if req.Mode == "strict" {
		if _, res.Missing, err = rt.proxiedHostsWithoutOrigin(r.Context(), c, zoneID, time.Now().UTC()); err != nil {
			rt.cloudflareConsoleError(w, "api: cloudflare ssl mode: check origin certificates", err)
			return
		}
	}
	dry := wantsDryRun(r, req.DryRun)
	if dry {
		res.DryRun = true
		res.StepUp = &cloudflareDNSStepUp{Required: true, Reason: cloudflareSSLModeReason}
		writeJSON(w, http.StatusOK, res)
		return
	}
	if len(res.Missing) > 0 && !req.Force {
		writeOriginNotReady(w, res.Missing)
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareSSLModeReason) {
		return
	}
	if err := c.SetSSLMode(r.Context(), zoneID, req.Mode); err != nil {
		rt.cloudflareConsoleError(w, "api: cloudflare ssl mode: set", err)
		return
	}
	rt.auditCloud(r, "cloudflare.ssl_mode.set", map[string]any{"zone": zoneID, "from": cur.SSL, "mode": req.Mode, "forced": req.Force})
	writeJSON(w, http.StatusOK, res)
}
