package api

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Served certificate check statuses.
const (
	tlsServedOK         = "ok"
	tlsServedMismatch   = "mismatch"
	tlsServedExpiring   = "expiring"
	tlsServedError      = "handshake_error"
	tlsServedNotCovered = "not_covered"
)

const (
	tlsServedConcurrency = 4
	tlsServedStartDelay  = 10 * time.Minute
	tlsServedIdleWait    = time.Minute
	tlsServedRunCooldown = time.Minute
)

type tlsServedHost struct {
	Host        string    `json:"host"`
	Expected    string    `json:"expected"`
	CertName    string    `json:"cert_name,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	Issuer      string    `json:"issuer,omitempty"`
	NotAfter    time.Time `json:"not_after,omitzero"`
	SANs        []string  `json:"sans,omitempty"`
	Status      string    `json:"status"`
	Detail      string    `json:"detail,omitempty"`
}

type tlsServedResponse struct {
	CheckedAt       *time.Time      `json:"checked_at,omitempty"`
	IntervalMinutes int             `json:"interval_minutes"`
	Skipped         int             `json:"skipped"`
	Hosts           []tlsServedHost `json:"hosts"`
}

// tlsServedDial returns the certificate chain addr serves for sni, leaf first.
type tlsServedDial func(ctx context.Context, addr, sni string) ([]*x509.Certificate, error)

type tlsServedState struct {
	run     sync.Mutex // one cycle at a time
	mu      sync.Mutex // guards last and lastRun
	last    tlsServedResponse
	lastRun time.Time
	dial    tlsServedDial
	health  *alerting.CertServedHealth
}

// tlsServedStates holds each router's last cycle, restored from the store at start.
var tlsServedStates sync.Map

func (rt *Router) tlsServed() *tlsServedState {
	// ref: 1804879b9950
	s, _ := tlsServedStates.LoadOrStore(rt, &tlsServedState{dial: dialServedChain, health: alerting.DefaultCertServedHealth()})
	return s.(*tlsServedState)
}

func (rt *Router) registerTLSServedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/tls/served", rt.requireAbility(AbilityRead, rt.handleGetTLSServed))
	mux.HandleFunc("POST /api/v1/tls/served/check", rt.requireAbility(AbilityRoot, rt.handleRunTLSServed))
}

func dialServedChain(ctx context.Context, addr, sni string) ([]*x509.Certificate, error) {
	d := probeDialer(addr)
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = raw.Close() }()
	conn := tls.Client(raw, &tls.Config{ServerName: sni, MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}) //nolint:gosec // reads the served certificate, it is compared below
	if err := conn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	chain := conn.ConnectionState().PeerCertificates
	if len(chain) == 0 {
		return nil, errors.New("no certificate was served")
	}
	return chain, nil
}

func certFingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.Raw)
	return hex.EncodeToString(sum[:])
}

// uploadedLeafFingerprint reads the stored app upload's certificate; the private key is never read.
func (rt *Router) uploadedLeafFingerprint(ctx context.Context, domain string) (string, error) {
	res, ok := rt.domainTLSCertSecrets.(secretResolver)
	if !ok {
		return "", errors.New("the stored certificate cannot be read")
	}
	chain, err := res.Resolve(ctx, store.DomainTLSCertSecretsKey(domain), store.DomainTLSCertCertificateEnvKey)
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode([]byte(chain))
	if block == nil {
		return "", errors.New("the stored certificate is not PEM")
	}
	sum := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(sum[:]), nil
}

type tlsServedPlan struct {
	row         tlsLibraryCoverageRow
	fingerprint string // wanted leaf, empty for automatic
	planErr     string
}

func (rt *Router) tlsServedPlans(ctx context.Context) ([]tlsServedPlan, error) {
	s, ok := rt.domainTLSCert.(tlsLibraryStore)
	if !ok {
		return nil, errors.New("this store does not support the served certificate check")
	}
	rows, _, err := rt.tlsLibraryCoverage(ctx, s)
	if err != nil {
		return nil, err
	}
	uploads, err := rt.domainTLSCert.ListDomainTLSCerts(ctx)
	if err != nil {
		return nil, err
	}
	stored := map[string]string{}
	for _, u := range uploads {
		stored[tlsLibraryHostName(u.Domain)] = u.Domain
	}
	plans := make([]tlsServedPlan, 0, len(rows))
	for _, row := range rows {
		p := tlsServedPlan{row: row}
		switch row.Source {
		case tlsSourceLibrary:
			c, found, err := s.GetTLSLibraryCert(ctx, row.CertID)
			if err != nil || !found {
				p.planErr = "the library certificate could not be read"
				break
			}
			p.fingerprint = c.Active.Fingerprint
		case tlsSourceAppUpload:
			if p.fingerprint, err = rt.uploadedLeafFingerprint(ctx, stored[row.Host]); err != nil {
				rt.logger.Warn("api: served certificate check: read upload failed", slog.String("host", row.Host), slog.String("error", err.Error()))
				p.planErr = "the uploaded certificate could not be read"
			}
		}
		plans = append(plans, p)
	}
	return plans, nil
}

func (rt *Router) checkServedHost(ctx context.Context, p tlsServedPlan, addr string, timeout, warn time.Duration, suffixes []string) tlsServedHost {
	out := tlsServedHost{Host: p.row.Host, Expected: p.row.Source, CertName: p.row.CertName, Status: tlsServedOK}
	// A wildcard route is probed with one concrete label under it.
	sni := strings.Replace(p.row.Host, "*.", "served-check.", 1)
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	chain, err := rt.tlsServed().dial(dctx, addr, sni)
	if err != nil {
		out.Status, out.Detail = tlsServedError, err.Error()
		return out
	}
	leaf := chain[0]
	out.Fingerprint, out.NotAfter, out.SANs = certFingerprint(leaf), leaf.NotAfter.UTC(), leaf.DNSNames
	out.Issuer = leaf.Issuer.CommonName
	now := time.Now()
	internal := strings.Contains(leaf.Issuer.CommonName, "Local Authority") || leaf.Issuer.String() == leaf.Subject.String()
	if p.row.Source == tlsSourceAutomatic {
		// Short lived automatic certificates renew late, so warn only in the last quarter of their life.
		warn = min(warn, leaf.NotAfter.Sub(leaf.NotBefore)/4)
	}
	switch {
	case leaf.VerifyHostname(sni) != nil:
		out.Status, out.Detail = tlsServedNotCovered, "the served certificate does not cover this host"
	case p.planErr != "":
		out.Status, out.Detail = tlsServedMismatch, p.planErr
	case p.fingerprint != "" && !strings.EqualFold(p.fingerprint, out.Fingerprint):
		out.Status, out.Detail = tlsServedMismatch, "a different certificate than the stored one is served"
	case p.row.Source == tlsSourceAutomatic && internal && ingress.ACMEIssuable(p.row.Host, suffixes...):
		out.Status, out.Detail = tlsServedMismatch, "a public name is served an internal or self-signed certificate"
	case now.Before(leaf.NotBefore):
		out.Status, out.Detail = tlsServedMismatch, "the served certificate is not valid yet"
	case leaf.NotAfter.Sub(now) < warn:
		out.Status, out.Detail = tlsServedExpiring, fmt.Sprintf("expires %s", leaf.NotAfter.UTC().Format(time.RFC3339))
		if !leaf.NotAfter.After(now) {
			out.Detail = "expired " + leaf.NotAfter.UTC().Format(time.RFC3339)
		}
	}
	return out
}

// CheckTLSServed runs one cycle over every routed host and records the result.
func (rt *Router) CheckTLSServed(ctx context.Context) (tlsServedResponse, error) { //nolint:revive // called inside the package and its tests; the response type is an API body
	st := rt.tlsServed()
	st.run.Lock()
	defer st.run.Unlock()
	plans, err := rt.tlsServedPlans(ctx)
	if err != nil {
		return tlsServedResponse{}, err
	}
	skipped := 0
	if limit := rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSServedCheckMaxHosts); limit > 0 && len(plans) > limit {
		skipped, plans = len(plans)-limit, plans[:limit]
	}
	port := rt.linkHTTPSPort()
	if port == 0 {
		port = defaultDoctorHTTPSPort
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	timeout := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSServedCheckTimeoutSeconds)) * time.Second
	warn := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSLibraryExpiryWarnDays)) * 24 * time.Hour
	suffixes := rt.internalSuffixes(ctx)

	hosts := make([]tlsServedHost, len(plans))
	sem := make(chan struct{}, tlsServedConcurrency)
	var wg sync.WaitGroup
	for i, p := range plans {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			hosts[i] = rt.checkServedHost(ctx, p, addr, timeout, warn, suffixes)
		}()
	}
	wg.Wait()
	// A cancelled cycle would report every host as failed.
	if err := ctx.Err(); err != nil {
		return tlsServedResponse{}, err
	}

	var findings []alerting.CertServedFinding
	for _, h := range hosts {
		if h.Status != tlsServedOK {
			findings = append(findings, alerting.CertServedFinding{Host: h.Host, Status: h.Status, Detail: h.Detail})
		}
	}
	st.health.Set(findings)
	now := time.Now().UTC()
	res := tlsServedResponse{CheckedAt: &now, Skipped: skipped, Hosts: hosts}
	st.mu.Lock()
	st.last = res
	st.mu.Unlock()
	rt.saveTLSServedResult(ctx, res)
	res.IntervalMinutes = rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSServedCheckIntervalMinutes)
	return res, nil
}

// StartTLSServedCheck runs the scheduled served certificate check; an interval of 0 keeps it idle.
func (rt *Router) StartTLSServedCheck(ctx context.Context) {
	interval := func() time.Duration {
		return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSServedCheckIntervalMinutes)) * time.Minute
	}
	rt.loadTLSServedResult(ctx)
	first := tlsServedStartDelay
	if every := interval(); every > 0 {
		first = min(every, tlsServedStartDelay)
	}
	footprint.AfterVar(ctx, first, func(context.Context) time.Duration {
		every := interval()
		if every <= 0 {
			return tlsServedIdleWait
		}
		return every + rand.N(every/10+1) //nolint:gosec,forbidigo // schedule jitter, not a secret
	}, func(ctx context.Context) {
		if interval() <= 0 {
			return
		}
		if _, err := rt.CheckTLSServed(ctx); err != nil {
			rt.logger.Warn("api: served certificate check failed", slog.String("error", err.Error()))
		}
	})
}

// handleGetTLSServed returns what every routed host served at the last check.
func (rt *Router) handleGetTLSServed(w http.ResponseWriter, r *http.Request) {
	st := rt.tlsServed()
	st.mu.Lock()
	res := st.last
	st.mu.Unlock()
	res.IntervalMinutes = rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyTLSServedCheckIntervalMinutes)
	res.Hosts = slices.Clone(res.Hosts)
	if res.Hosts == nil {
		res.Hosts = []tlsServedHost{}
	}
	writeJSON(w, http.StatusOK, res)
}

// handleRunTLSServed checks every routed host now, at most once a minute.
func (rt *Router) handleRunTLSServed(w http.ResponseWriter, r *http.Request) {
	st := rt.tlsServed()
	st.mu.Lock()
	wait := tlsServedRunCooldown - time.Since(st.lastRun)
	if wait <= 0 {
		st.lastRun = time.Now()
	}
	st.mu.Unlock()
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "the served certificate check ran less than a minute ago")
		return
	}
	res, err := rt.CheckTLSServed(context.WithoutCancel(r.Context()))
	if err != nil {
		rt.internalError(w, "api: served certificate check failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
