package api

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditActionTLSLibrarySwapRolledBack = "tls.library.swap_rolled_back"

	errCodeTLSLibraryLostHosts  = "tls_library_lost_hosts"
	errCodeTLSLibrarySwapFailed = "tls_library_swap_failed"

	tlsLibraryStatusExpired = "expired"

	// tlsSwapWildcardLabel stands in for a wildcard host, which cannot be an SNI name.
	tlsSwapWildcardLabel = "swap-check"
)

// Swapped by tests: the handshake, the unit of the timeout setting and the poll pause.
var (
	tlsSwapDial     = dialTLSLeafFingerprint
	tlsSwapTimeUnit = time.Second
	tlsSwapPause    = 500 * time.Millisecond
)

// tlsSwapHostResult is what one host served after a swap.
type tlsSwapHostResult struct {
	Host   string `json:"host"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type tlsSwapReport struct {
	hosts   []tlsSwapHostResult
	warning string
}

// tlsLibrarySwapFailedResponse answers a swap the handshake check refused.
type tlsLibrarySwapFailedResponse struct {
	Error         string              `json:"error"`
	Code          string              `json:"code"`
	RolledBack    bool                `json:"rolled_back"`
	ActiveVersion int                 `json:"active_version"`
	SwapCheck     []tlsSwapHostResult `json:"swap_check"`
}

type swapCandidate struct {
	cert     ingress.LibraryCert
	issuer   string
	chainPEM string
}

func emptyTLSLibraryImpact() ingress.LibraryImpact {
	// ref: 68926d7d7f95
	return ingress.LibraryImpact{NewlyCovered: []string{}, Shadowed: []string{}, Conflicts: []ingress.LibraryConflict{},
		NoLongerCovered: []string{}, MovesToAutomatic: []string{}, Changes: []ingress.LibraryHostChange{}}
}

// refuseLostHosts answers 409 with the preview unless dropping served hosts was confirmed.
func refuseLostHosts(w http.ResponseWriter, resp tlsLibraryValidationResponse, confirmed bool) bool {
	lost := resp.Impact.NoLongerCovered
	if confirmed || len(lost) == 0 {
		return false
	}
	resp.Error = "this would stop serving " + strings.Join(lost, ", ") + ": send confirm_lost_hosts to go ahead"
	resp.Code = errCodeTLSLibraryLostHosts
	writeJSON(w, http.StatusConflict, resp)
	return true
}

// automaticallyIssuable reports whether a public authority could certify host.
func automaticallyIssuable(host string) bool {
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return false
	}
	for _, suffix := range []string{".local", ".internal", ".lan", ".localhost", ".home.arpa", ".test", ".invalid"} {
		if strings.HasSuffix(host, suffix) {
			return false
		}
	}
	return true
}

// tlsLibraryChain reads a stored chain where the secrets backend can, else "".
func (rt *Router) tlsLibraryChain(ctx context.Context, ref string) string {
	r, ok := rt.domainTLSCertSecrets.(interface {
		Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	})
	if !ok || ref == "" {
		return ""
	}
	chain, err := r.Resolve(ctx, ref, store.DomainTLSCertCertificateEnvKey)
	if err != nil {
		rt.logger.Warn("api: tls library chain unreadable for preview", slog.String("error", err.Error()))
		return ""
	}
	return chain
}

// intermediates is every certificate after the leaf, as one comparable string.
func intermediates(chainPEM string) string {
	var out strings.Builder
	rest := []byte(chainPEM)
	for i := 0; ; i++ {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			return out.String()
		}
		if i > 0 {
			sum := sha256.Sum256(block.Bytes)
			out.WriteString(hex.EncodeToString(sum[:]))
		}
	}
}

// tlsLibrarySwapImpact adds the hosts that move to automatic issuance or change issuer or chain.
func (rt *Router) tlsLibrarySwapImpact(ctx context.Context, s tlsLibraryStore, cand swapCandidate, hosts []string,
	perApp map[string]bool, lib []ingress.LibraryCert, impact *ingress.LibraryImpact) error {
	for _, h := range impact.NoLongerCovered {
		if automaticallyIssuable(h) {
			impact.MovesToAutomatic = append(impact.MovesToAutomatic, h)
		}
	}
	certs, err := s.ListTLSLibraryCerts(ctx)
	if err != nil {
		return err
	}
	issuers := make(map[string]string, len(certs))
	var oldRef string
	for _, c := range certs {
		issuers[c.ID] = c.Active.Issuer
		if c.ID == cand.cert.ID {
			oldRef = c.Active.SecretRef
		}
	}
	after := []ingress.LibraryCert{cand.cert}
	for _, c := range lib {
		if c.ID != cand.cert.ID {
			after = append(after, c)
		}
	}
	oldChain := rt.tlsLibraryChain(ctx, oldRef)
	chainChanged := oldChain != "" && cand.chainPEM != "" && intermediates(oldChain) != intermediates(cand.chainPEM)
	for _, h := range hosts {
		if cur, ok := ingress.SelectLibraryCert(h, perApp[h], lib); !ok || cur.ID != cand.cert.ID {
			continue
		}
		next, ok := ingress.SelectLibraryCert(h, perApp[h], after)
		if !ok {
			continue
		}
		change := ingress.LibraryHostChange{Host: h, CertID: next.ID, FromIssuer: issuers[cand.cert.ID], ToIssuer: issuers[next.ID]}
		if next.ID == cand.cert.ID {
			change.ToIssuer, change.ChainChanged = cand.issuer, chainChanged
		}
		if next.ID != cand.cert.ID || change.ChainChanged || change.FromIssuer != change.ToIssuer {
			impact.Changes = append(impact.Changes, change)
		}
	}
	return nil
}

// tlsLibraryRollbackPreview reports what serving a kept version again would change.
func (rt *Router) tlsLibraryRollbackPreview(ctx context.Context, s tlsLibraryStore, id string, v store.TLSLibraryVersion) (tlsLibraryValidationResponse, error) {
	resp := tlsLibraryValidationResponse{Valid: true, DryRun: true, Impact: emptyTLSLibraryImpact(),
		Report: ingress.LibraryCertReport{KeyMatches: true, SANs: v.SANs, Issuer: v.Issuer, Fingerprint: v.Fingerprint,
			NotBefore: v.NotBefore.UTC(), NotAfter: v.NotAfter.UTC(), DaysLeft: int(time.Until(v.NotAfter).Hours() / 24),
			Errors: []string{}, Warnings: []string{}}}
	lib, err := rt.tlsLibraryMatchable(ctx, s)
	if err != nil {
		return resp, err
	}
	hosts, perApp, err := rt.tlsLibraryHosts(ctx)
	if err != nil {
		return resp, err
	}
	cand := ingress.LibraryCert{ID: id, SANs: v.SANs, NotAfter: v.NotAfter}
	resp.Impact = ingress.ImpactOf(cand, hosts, perApp, lib)
	resp.Impact.MovesToAutomatic, resp.Impact.Changes = []string{}, []ingress.LibraryHostChange{}
	err = rt.tlsLibrarySwapImpact(ctx, s, swapCandidate{cert: cand, issuer: v.Issuer, chainPEM: rt.tlsLibraryChain(ctx, v.SecretRef)},
		hosts, perApp, lib, &resp.Impact)
	return resp, err
}

// dialTLSLeafFingerprint handshakes with SNI and returns the served leaf's SHA-256.
func dialTLSLeafFingerprint(ctx context.Context, addr, sni string) (string, error) {
	// Trust is not the question here: the leaf is compared byte for byte.
	d := tls.Dialer{Config: &tls.Config{ServerName: sni, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}} //nolint:gosec // only the leaf bytes are compared, so chain trust does not apply
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	tc, ok := conn.(*tls.Conn)
	if !ok || len(tc.ConnectionState().PeerCertificates) == 0 {
		return "", errors.New("no certificate was served")
	}
	sum := sha256.Sum256(tc.ConnectionState().PeerCertificates[0].Raw)
	return hex.EncodeToString(sum[:]), nil
}

// verifyTLSSwap polls the local ingress until every host serves fingerprint or
// the timeout passes, since the ingress applies the change asynchronously.
func (rt *Router) verifyTLSSwap(ctx context.Context, hosts []string, fingerprint string) []tlsSwapHostResult {
	timeout := time.Duration(max(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSLibrarySwapCheckTimeout), 1)) * tlsSwapTimeUnit
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out := make([]tlsSwapHostResult, len(hosts))
	for i, h := range hosts {
		out[i] = tlsSwapHostResult{Host: h, Detail: "not checked before the timeout"}
	}
	for {
		var wg sync.WaitGroup
		for i := range out {
			if out[i].OK {
				continue
			}
			wg.Add(1)
			go func(res *tlsSwapHostResult) {
				defer wg.Done()
				sni := res.Host
				if base, ok := strings.CutPrefix(sni, "*."); ok {
					sni = tlsSwapWildcardLabel + "." + base
				}
				dialCtx, stop := context.WithTimeout(ctx, timeout/3)
				defer stop()
				got, err := tlsSwapDial(dialCtx, rt.probeDialAddr(sni, false, 0), sni)
				switch {
				case ctx.Err() != nil && err != nil:
				case err != nil:
					res.Detail = "handshake failed: " + err.Error()
				case got != fingerprint:
					res.Detail = "served a different certificate (" + got[:min(len(got), 16)] + ")"
				default:
					res.OK, res.Detail = true, ""
				}
			}(&out[i])
		}
		wg.Wait()
		if !slices.ContainsFunc(out, func(r tlsSwapHostResult) bool { return !r.OK }) {
			return out
		}
		select {
		case <-ctx.Done():
			return out
		case <-time.After(tlsSwapPause):
		}
	}
}

// checkTLSSwapOrRollBack verifies the just activated version on its served
// hosts. On failure it restores previous, answers 502 and returns false.
func (rt *Router) checkTLSSwapOrRollBack(w http.ResponseWriter, r *http.Request, s tlsLibraryStore, want *bool,
	id string, previous int, ver store.TLSLibraryVersion) (tlsSwapReport, bool) {
	var report tlsSwapReport
	if want != nil && !*want {
		report.warning = "the handshake check was skipped, so nothing confirms the hosts serve this certificate"
		return report, true
	}
	if rt.doctorHTTPSPort == 0 {
		report.warning = "the handshake check was skipped: this server does not know its ingress HTTPS port"
		return report, true
	}
	// A client that hangs up must not look like a failed certificate.
	ctx := context.WithoutCancel(r.Context())
	served, err := rt.tlsLibraryServed(ctx, s)
	if err != nil {
		rt.logger.Warn("api: tls library swap check could not list hosts", slog.String("error", err.Error()), slog.String("cert_id", id))
		report.warning = "the handshake check was skipped: the served hosts could not be listed"
		return report, true
	}
	hosts := served[id]
	if len(hosts) == 0 {
		report.warning = "no host is served by this certificate, so there was nothing to check"
		return report, true
	}
	if limit := max(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSLibrarySwapCheckHosts), 1); len(hosts) > limit {
		report.warning = "checked " + strconv.Itoa(limit) + " of " + strconv.Itoa(len(hosts)) + " hosts"
		hosts = hosts[:limit]
	}
	report.hosts = rt.verifyTLSSwap(ctx, hosts, ver.Fingerprint)
	var failed []string
	var first tlsSwapHostResult
	for _, h := range report.hosts {
		if !h.OK {
			if len(failed) == 0 {
				first = h
			}
			failed = append(failed, h.Host+" ("+h.Detail+")")
		}
	}
	if len(failed) == 0 {
		return report, true
	}
	out := tlsLibrarySwapFailedResponse{Code: errCodeTLSLibrarySwapFailed, ActiveVersion: ver.Version, SwapCheck: report.hosts}
	outcome := rt.restoreTLSLibraryVersion(ctx, s, id, previous, ver.Version)
	if outcome == "" {
		out.RolledBack, out.ActiveVersion = true, previous
		outcome = "version " + strconv.Itoa(previous) + " was restored"
		rt.auditTLSSwapRollback(r, id, ver.Version, previous, first)
	}
	out.Error = "the handshake check failed for " + strings.Join(failed, "; ") + ": " + outcome
	writeJSON(w, http.StatusBadGateway, out)
	return report, false
}

// restoreTLSLibraryVersion returns "" once previous is active again, else why not.
func (rt *Router) restoreTLSLibraryVersion(ctx context.Context, s tlsLibraryStore, id string, previous, failed int) string {
	stays := "version " + strconv.Itoa(failed) + " stays active"
	vs, err := s.ListTLSLibraryVersions(ctx, id)
	if err == nil {
		i := slices.IndexFunc(vs, func(v store.TLSLibraryVersion) bool { return v.Version == previous })
		if previous == failed || i < 0 || time.Now().After(vs[i].NotAfter) {
			return "there is no earlier unexpired version to restore, so " + stays
		}
		err = s.SetTLSLibraryActiveVersion(ctx, id, previous)
	}
	if err != nil {
		rt.logger.Error("api: restore tls library version failed", slog.String("error", err.Error()), slog.String("cert_id", id))
		return "restoring the previous version failed, so " + stays
	}
	rt.nudgeReconciler()
	return ""
}

// auditTLSSwapRollback records which host failed and why, never key material.
func (rt *Router) auditTLSSwapRollback(r *http.Request, certID string, rejected, restored int, bad tlsSwapHostResult) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: tls library audit id failed", slog.String("error", err.Error()))
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	detail, _ := json.Marshal(map[string]string{
		"cert_id": certID, "version": strconv.Itoa(rejected), "restored_version": strconv.Itoa(restored),
		"host": bad.Host, "reason": bad.Detail,
	})
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot,
		Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusBadGateway, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: auditActionTLSLibrarySwapRolledBack, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save tls library audit entry failed", slog.String("error", err.Error()))
	}
}
