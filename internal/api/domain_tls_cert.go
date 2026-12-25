package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/certfallback"
	"github.com/glincker/levelrail/internal/domaindoctor"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

// DomainTLSCertStore is the store surface GET/PUT/DELETE
// .../domains/{domain}/tls-cert need: the upload/expiry metadata for a
// domain's BYO certificate, same "core Store interface" shape as
// DomainBasicAuthStore.
type DomainTLSCertStore interface {
	GetDomainTLSCert(ctx context.Context, domain string) (store.DomainTLSCert, bool, error)
	SetDomainTLSCert(ctx context.Context, domain string, uploadedAt, expiresAt time.Time) error
	DeleteDomainTLSCert(ctx context.Context, domain string) error
	// ListDomainTLSCerts backs handleListCertificates' Source field (api/
	// certificates.go): every domain with a custom cert on file, so the
	// certificate center page can tell "custom" apart from "acme" per row.
	ListDomainTLSCerts(ctx context.Context) ([]store.DomainTLSCert, error)
}

// DomainTLSCertSecrets is the surface these handlers need from
// internal/secrets.Manager for a domain's certificate and private key:
// set both (PUT) and clear both (DELETE). *secrets.Manager satisfies
// this structurally, the same narrow shape DomainBasicAuthSecrets
// already establishes.
type DomainTLSCertSecrets interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	DeleteAll(ctx context.Context, serviceName string) error
}

// domainTLSCertResource is the wire shape for GET/PUT/DELETE
// .../domains/{domain}/tls-cert. Neither the certificate nor the private
// key ever appears in a response: only whether one is set and its
// expiry, mirroring domainBasicAuthResource's has_password convention.
type domainTLSCertResource struct {
	Domain     string `json:"domain"`
	Enabled    bool   `json:"enabled"`
	UploadedAt string `json:"uploaded_at,omitempty"`
	ExpiresAt  string `json:"expires_at,omitempty"`
	// Applied is true once an ingress pass after the upload loaded the
	// certificate; false means it is stored but still pending, and ApplyIssue
	// says why when the last pass could not use it.
	Applied    bool   `json:"applied"`
	ApplyIssue string `json:"apply_issue,omitempty"`
	// Warnings are set by an upload that was accepted with reservations.
	Warnings []string `json:"warnings,omitempty"`
}

const (
	errCodeTLSCertNoMasterKey     = "tls_cert_no_master_key"
	errCodeTLSCertSaveCert        = "tls_cert_save_certificate_failed"
	errCodeTLSCertSaveKey         = "tls_cert_save_key_failed"
	errCodeTLSCertSaveRow         = "tls_cert_save_record_failed"
	errCodeTLSCertDeleteRow       = "tls_cert_delete_record_failed"
	errCodeTLSCertDeleteStoredKey = "tls_cert_delete_stored_key_failed"
	msgTLSCertNoMasterKey         = "certificate upload needs the control plane master key, which is not configured: set APP_MASTER_KEY (or APP_MASTER_KEY_FILE) and restart the control plane"
)

// secretResolver is the optional read side of DomainTLSCertSecrets, used to
// restore the previous certificate when an overwrite fails part way.
type secretResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// domainConditionsReader is the optional ingress-pass evidence the store
// offers, used to tell an applied certificate from a pending one.
type domainConditionsReader interface {
	ListDomainConditions(ctx context.Context) ([]store.DomainCondition, time.Time, bool, error)
}

// annotateTLSCertApplied sets Applied and ApplyIssue from the last ingress pass.
func (rt *Router) annotateTLSCertApplied(ctx context.Context, res *domainTLSCertResource, cert store.DomainTLSCert) {
	if !res.Enabled {
		return
	}
	reader, ok := rt.domainTLSCert.(domainConditionsReader)
	if !ok {
		return
	}
	conds, at, known, err := reader.ListDomainConditions(ctx)
	if err != nil {
		rt.logger.Warn("api: read domain conditions failed", slog.String("error", err.Error()), slog.String("domain", res.Domain))
		return
	}
	if !known || at.Before(cert.UploadedAt) {
		return
	}
	for _, c := range conds {
		if c.Domain == res.Domain && c.Code == store.DomainCondCustomCertUnresolved {
			res.ApplyIssue = c.Message
			return
		}
	}
	res.Applied = true
}

func toDomainTLSCertResource(domain string, cert store.DomainTLSCert, found bool) domainTLSCertResource {
	res := domainTLSCertResource{Domain: domain}
	if !found {
		return res
	}
	res.Enabled = true
	res.UploadedAt = cert.UploadedAt.UTC().Format(time.RFC3339)
	res.ExpiresAt = cert.ExpiresAt.UTC().Format(time.RFC3339)
	return res
}

// setDomainTLSCertRequest is PUT .../tls-cert's request body: the
// certificate and private key as PEM text. Both are required every
// call, unlike setDomainBasicAuthRequest's optional password: there is
// no "leave the current certificate unchanged" case here, a cert/key
// pair is only ever replaced as a matched whole.
type setDomainTLSCertRequest struct {
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

// validateCertKeyPair parses certPEM/keyPEM as a matched pair using
// crypto/tls.X509KeyPair, the exact check Caddy's own load_pem loader
// performs (modules/caddytls/pemloader.go), so a rejected pair here
// would also fail at Caddy's own load step. An already-expired
// certificate is rejected rather than accepted with a warning: uploading
// dead cert material is almost certainly a mistake worth failing loudly
// on, not silently accepting.
func validateCertKeyPair(certPEM, keyPEM string) (*x509.Certificate, error) {
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return nil, fmt.Errorf("certificate and key do not form a valid pair: %w", err)
	}
	leaf := pair.Leaf
	if leaf == nil {
		leaf, err = x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return nil, fmt.Errorf("parse certificate: %w", err)
		}
	}
	if time.Now().After(leaf.NotAfter) {
		return nil, fmt.Errorf("certificate is already expired (expired at %s)", leaf.NotAfter.UTC().Format(time.RFC3339))
	}
	return leaf, nil
}

// handleGetDomainTLSCert handles GET
// /api/v1/apps/{name}/domains/{domain}/tls-cert: current BYO certificate
// state for domain. AbilityRead, the same passive-visibility tier GET
// .../domains/{domain}/auth already uses.
func (rt *Router) handleGetDomainTLSCert(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}

	cert, found, err := rt.domainTLSCert.GetDomainTLSCert(r.Context(), domain)
	if err != nil {
		rt.internalError(w, "api: get domain tls cert failed", err, slog.String("domain", domain))
		return
	}
	res := toDomainTLSCertResource(domain, cert, found)
	rt.annotateTLSCertApplied(r.Context(), &res, cert)
	writeJSON(w, http.StatusOK, res)
}

// handleSetDomainTLSCert handles PUT
// /api/v1/apps/{name}/domains/{domain}/tls-cert: uploads a BYO
// certificate for domain, used by Caddy in place of automatic ACME/
// internal issuance on the next ingress reconcile pass. AbilityRoot, the
// same "real infrastructure, high blast radius" tier PUT
// .../domains/{domain}/auth already reserves for a credential-bearing
// change. Returns 501 without domainTLSCertSecrets configured (no master
// key).
func (rt *Router) handleSetDomainTLSCert(w http.ResponseWriter, r *http.Request) {
	if rt.domainTLSCertSecrets == nil {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSCertNoMasterKey, msgTLSCertNoMasterKey)
		return
	}

	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}

	var req setDomainTLSCertRequest
	if refuseOversizedTLSUpload(w, r) || !decodeReq(w, r, &req) {
		return
	}
	req.Cert = strings.TrimSpace(req.Cert)
	req.Key = strings.TrimSpace(req.Key)
	if req.Cert == "" || req.Key == "" {
		writeError(w, http.StatusBadRequest, "cert and key are both required")
		return
	}

	v := rt.checkDomainTLSUpload(r.Context(), domain, req)
	if !v.OK() {
		writeError(w, http.StatusBadRequest, "the certificate cannot be used: "+strings.Join(v.Report.Errors, "; "))
		return
	}

	if code, msg, err := rt.saveDomainTLSCert(r.Context(), domain, strings.TrimSpace(v.ChainPEM), strings.TrimSpace(v.KeyPEM), v.Leaf); err != nil {
		rt.logger.Error("api: save domain tls cert failed", slog.String("error", err.Error()), slog.String("domain", domain))
		writeCodedError(w, http.StatusInternalServerError, code, msg)
		return
	}

	rt.nudgeReconciler()
	cert, found, err := rt.domainTLSCert.GetDomainTLSCert(r.Context(), domain)
	if err != nil {
		rt.internalError(w, "api: get domain tls cert failed", err, slog.String("domain", domain))
		return
	}
	res := toDomainTLSCertResource(domain, cert, found)
	rt.annotateTLSCertApplied(r.Context(), &res, cert)
	res.Warnings = v.Report.Warnings
	writeJSON(w, http.StatusOK, res)
}

// refuseOversizedTLSUpload names the size limit, which the body decoder would report as malformed.
func refuseOversizedTLSUpload(w http.ResponseWriter, r *http.Request) bool {
	if r.ContentLength <= maxTLSLibraryBody {
		return false
	}
	writeError(w, http.StatusBadRequest, fmt.Sprintf("the upload is larger than %d KB: send only the certificate, its chain and the key", maxTLSLibraryBody>>10))
	return true
}

// checkDomainTLSUpload holds a per-app upload to the library's rules, plus covering its domain.
func (rt *Router) checkDomainTLSUpload(ctx context.Context, domain string, req setDomainTLSCertRequest) ingress.ValidatedLibraryCert {
	warn := rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSLibraryExpiryWarnDays)
	maxChain := rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSLibraryMaxChainCerts)
	v := ingress.ValidateLibraryCert(req.Cert, req.Key, time.Now(), warn, maxChain, netguard.DefaultTrust.Roots())
	if v.Leaf != nil && len(v.Report.SANs) > 0 && !ingress.Covers(v.Report.SANs, tlsLibraryHostName(domain)) {
		v.Report.Errors = append(v.Report.Errors, fmt.Sprintf("the certificate does not cover %s, it names %s", domain, strings.Join(v.Report.SANs, ", ")))
	}
	return v
}

// saveDomainTLSCert writes a validated pair for domain and rolls back on any failed step. Shared with the
// Cloudflare origin certificate install so both paths store key material the same way. The error is
// for logs only; code and msg are safe to return.
func (rt *Router) saveDomainTLSCert(ctx context.Context, domain, certPEM, keyPEM string, leaf *x509.Certificate) (code, msg string, err error) {
	key := store.DomainTLSCertSecretsKey(domain)
	prev, hadPrev, err := rt.snapshotTLSCert(ctx, domain, key)
	if err != nil {
		return errCodeTLSCertSaveCert, "could not read the current certificate before replacing it, nothing was changed", err
	}
	steps := []struct {
		code, label, envKey, value string
	}{
		{errCodeTLSCertSaveCert, "certificate", store.DomainTLSCertCertificateEnvKey, certPEM},
		{errCodeTLSCertSaveKey, "private key", store.DomainTLSCertPrivateKeyEnvKey, keyPEM},
	}
	for _, st := range steps {
		if err := rt.domainTLSCertSecrets.SetValue(ctx, key, st.envKey, st.value); err != nil {
			rt.rollbackTLSCert(ctx, domain, key, prev, hadPrev)
			return st.code, "saving the " + st.label + " failed, the upload was rolled back and nothing changed", err
		}
	}
	if err := rt.domainTLSCert.SetDomainTLSCert(ctx, domain, time.Now().UTC(), leaf.NotAfter); err != nil {
		rt.rollbackTLSCert(ctx, domain, key, prev, hadPrev)
		return errCodeTLSCertSaveRow, "recording the certificate failed, the upload was rolled back and nothing changed", err
	}
	return "", "", nil
}

type tlsCertSnapshot struct{ cert, key string }

// snapshotTLSCert reads the pair about to be overwritten so a failed upload
// can restore it; hadPrev is false when there is nothing to restore.
func (rt *Router) snapshotTLSCert(ctx context.Context, domain, key string) (tlsCertSnapshot, bool, error) {
	_, found, err := rt.domainTLSCert.GetDomainTLSCert(ctx, domain)
	if err != nil || !found {
		return tlsCertSnapshot{}, false, err
	}
	res, ok := rt.domainTLSCertSecrets.(secretResolver)
	if !ok {
		return tlsCertSnapshot{}, false, nil
	}
	certPEM, err := res.Resolve(ctx, key, store.DomainTLSCertCertificateEnvKey)
	if err != nil {
		return tlsCertSnapshot{}, false, fmt.Errorf("resolve current certificate: %w", err)
	}
	keyPEM, err := res.Resolve(ctx, key, store.DomainTLSCertPrivateKeyEnvKey)
	if err != nil {
		return tlsCertSnapshot{}, false, fmt.Errorf("resolve current private key: %w", err)
	}
	return tlsCertSnapshot{cert: certPEM, key: keyPEM}, true, nil
}

// rollbackTLSCert restores the previous pair, or removes the half-written one
// when the domain had no custom certificate before.
func (rt *Router) rollbackTLSCert(ctx context.Context, domain, key string, prev tlsCertSnapshot, hadPrev bool) {
	if hadPrev {
		for envKey, v := range map[string]string{store.DomainTLSCertCertificateEnvKey: prev.cert, store.DomainTLSCertPrivateKeyEnvKey: prev.key} {
			if err := rt.domainTLSCertSecrets.SetValue(ctx, key, envKey, v); err != nil {
				rt.logger.Error("api: restore previous domain tls secret failed", slog.String("error", err.Error()), slog.String("domain", domain), slog.String("slot", envKey))
			}
		}
		return
	}
	if _, found, err := rt.domainTLSCert.GetDomainTLSCert(ctx, domain); err == nil && found {
		return
	}
	if err := rt.domainTLSCertSecrets.DeleteAll(ctx, key); err != nil {
		rt.logger.Error("api: clean up partial domain tls secrets failed", slog.String("error", err.Error()), slog.String("domain", domain))
	}
}

// handleClearDomainTLSCert handles DELETE
// /api/v1/apps/{name}/domains/{domain}/tls-cert: removes domain's BYO
// certificate, reverting it to Caddy's automatic ACME/internal issuance
// on the next ingress reconcile pass. AbilityRoot. Idempotent: clearing
// a domain with none uploaded is not an error.
func (rt *Router) handleClearDomainTLSCert(w http.ResponseWriter, r *http.Request) {
	if rt.domainTLSCertSecrets == nil {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSCertNoMasterKey, msgTLSCertNoMasterKey)
		return
	}

	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}

	if err := rt.domainTLSCert.DeleteDomainTLSCert(r.Context(), domain); err != nil {
		rt.logger.Error("api: clear domain tls cert failed", slog.String("error", err.Error()), slog.String("domain", domain))
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertDeleteRow, "removing the certificate record failed, the custom certificate is still in use")
		return
	}
	rt.nudgeReconciler()
	if err := rt.domainTLSCertSecrets.DeleteAll(r.Context(), store.DomainTLSCertSecretsKey(domain)); err != nil {
		rt.logger.Error("api: clear domain tls cert secrets failed", slog.String("error", err.Error()), slog.String("domain", domain))
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertDeleteStoredKey, "the custom certificate is no longer used, but its stored key could not be erased: send the removal again")
		return
	}
	writeJSON(w, http.StatusOK, domainTLSCertResource{Domain: domain})
}

// renewCertificateResponse is POST .../cert/renew's response body.
type renewCertificateResponse struct {
	Domain string `json:"domain"`
	// HadStoredCertificate is true when a previously-issued certificate
	// was found and removed to force re-issuance; false when the renew
	// request found none (either domain has never been issued one yet,
	// or ingress hasn't reconciled it yet), still a valid "request it now"
	// call, not an error.
	HadStoredCertificate bool   `json:"had_stored_certificate"`
	Status               string `json:"status"`
	// DroppedFallback is true when the stored certificate was the untrusted
	// local-issuer fallback and only that was removed.
	DroppedFallback bool `json:"dropped_fallback,omitempty"`
	// Reason echoes why the operator forced the renewal (audit trail).
	Reason string `json:"reason,omitempty"`
	// PreviousError is the CA error of the attempt this renewal replaces, so a
	// repeat failure is visible on demand; Explanation is it in plain language.
	PreviousError string `json:"previous_error,omitempty"`
	Explanation   string `json:"explanation,omitempty"`
}

// renewCertificateRequest is the optional POST .../cert/renew body.
type renewCertificateRequest struct {
	Reason string `json:"reason"`
}

// maxRenewReasonLen caps the free-text reason so it stays a log line.
const maxRenewReasonLen = 200

// handleRenewDomainCertificate handles POST
// /api/v1/apps/{name}/domains/{domain}/cert/renew: clears domain's stored
// certificate and nudges the reconciler, so the next pass re-obtains one
// (ACME or internal, whichever that domain's policy uses) within seconds
// instead of waiting for the normal resync interval. AbilityRoot, same
// tier as PUT/DELETE .../tls-cert: real infra, real blast radius.
func (rt *Router) handleRenewDomainCertificate(w http.ResponseWriter, r *http.Request) {
	domain, ok := rt.requireOwnedDomain(w, r)
	if !ok {
		return
	}
	rt.renewCertificateFor(w, r, domain)
}

// renewCertificateFor forces re-issuance for a domain the caller already authorized.
func (rt *Router) renewCertificateFor(w http.ResponseWriter, r *http.Request, domain string) {
	if _, found, err := rt.domainTLSCert.GetDomainTLSCert(r.Context(), domain); err != nil {
		rt.internalError(w, "api: renew domain certificate: get domain tls cert failed", err, slog.String("domain", domain))
		return
	} else if found {
		writeError(w, http.StatusConflict, fmt.Sprintf("domain %q uses an operator-uploaded certificate; renewal only applies to automatic ACME/internal issuance. Remove the custom certificate first.", domain))
		return
	}
	if rt.tlsLibraryCovers(r.Context(), domain) {
		writeError(w, http.StatusConflict, fmt.Sprintf("domain %q is served by a certificate from the own certificates library; renewal only applies to automatic issuance. Replace that certificate in the library instead.", domain))
		return
	}

	var req renewCertificateRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if len(req.Reason) > maxRenewReasonLen {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("reason is longer than %d characters", maxRenewReasonLen))
		return
	}

	st, err := rt.domainCertStatus(r.Context(), domain)
	if err != nil {
		rt.internalError(w, "api: renew domain certificate: status check failed", err, slog.String("domain", domain))
		return
	}
	if st.NextSafeAt != nil && st.NextSafeAt.After(time.Now()) {
		rt.auditCertRenew(r, domain, http.StatusTooManyRequests)
		w.Header().Set("Retry-After", strconv.Itoa(int(time.Until(*st.NextSafeAt).Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "the certificate authority's rate limit would be hit; try again after "+st.NextSafeAt.UTC().Format(time.RFC3339))
		return
	}

	// Record the old certificate with the watcher first, or a renew soon after
	// issuance would have nothing to compare against and emit no cert.renewed.
	watcher, watching := rt.certRenewalWatcher()
	if watching {
		rt.scanCertRenewals(context.WithoutCancel(r.Context()), watcher)
	}

	// A stored local-issuer fallback is dropped on its own so a public-CA
	// certificate is never removed in its place.
	dropped, err := certfallback.Drop(r.Context(), rt.certs, domain)
	if err != nil {
		rt.internalError(w, "api: renew domain certificate: drop fallback failed", err, slog.String("domain", domain))
		return
	}
	// Mark before the delete so a periodic scan in between cannot prune the renewal state.
	ingress.MarkForcedRenew(domain, rt.forcedRenewTTL(r.Context()))
	hadCert := dropped > 0
	if dropped > 0 {
		a := rt.accessActor(r)
		rt.AuditCertFallbackDrop(r.Context(), a.kind, a.id, a.name, domain, "manual renewal dropped the local-issuer fallback certificate")
	} else if hadCert, err = alerting.DeleteCertificateForDomain(r.Context(), rt.certs, rt.certs, domain); err != nil {
		ingress.ClearForcedRenew(domain)
		rt.internalError(w, "api: renew domain certificate failed", err, slog.String("domain", domain))
		return
	}
	if !hadCert {
		ingress.ClearForcedRenew(domain)
	}

	out := renewCertificateResponse{Domain: domain, HadStoredCertificate: hadCert, DroppedFallback: dropped > 0, Status: "renewal_requested", Reason: req.Reason}
	// Drop the old failure so GET .../cert/status afterwards reports only this attempt.
	if f, ok := ingress.DefaultACMEFailures().Get(domain); ok {
		out.PreviousError, out.Explanation = f.Error, domaindoctor.ExplainACME(f.Error)
		ingress.DefaultACMEFailures().Clear(domain)
	}

	// Nothing was removed, so there is no stale certificate to evict.
	if hadCert {
		rt.requestCertCacheReset(r.Context(), domain)
	}
	rt.nudgeReconciler()
	if hadCert && watching {
		life, _ := tlsRenewLifetimes.Load(rt)
		ctx, ok := life.(context.Context)
		if !ok {
			ctx = context.WithoutCancel(r.Context())
		}
		go rt.announceForcedRenewal(ctx, watcher, domain)
	}
	rt.logger.Info("api: domain certificate renewal requested", slog.String("domain", domain), slog.Bool("had_stored_certificate", hadCert), slog.String("reason", req.Reason))

	rt.auditCertRenew(r, domain, http.StatusAccepted)

	writeJSON(w, http.StatusAccepted, out)
}

// forcedRenewScanEvery is how often a forced renew checks for the new certificate.
const forcedRenewScanEvery = 2 * time.Second

// forcedRenewAnnouncers holds the domains with a running announcer, one each.
var forcedRenewAnnouncers sync.Map

// forcedRenewTTLWatches is how many watch intervals a forced renew mark lives.
const forcedRenewTTLWatches = 3

// forcedRenewTTL ties the mark's life to the watch interval, with the idle wait when the watch is off.
func (rt *Router) forcedRenewTTL(ctx context.Context) time.Duration {
	every := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSRenewalWatchIntervalSeconds)) * time.Second
	if every <= 0 {
		return tlsRenewIdleWait
	}
	return forcedRenewTTLWatches * every
}

// announceForcedRenewal scans until the new certificate lands, then publishes
// cert.renewed once; the periodic watcher then sees no change. It gives up
// after one watch interval and leaves the rest to that watcher.
func (rt *Router) announceForcedRenewal(ctx context.Context, w *alerting.CertRenewalWatcher, domain string) {
	if _, running := forcedRenewAnnouncers.LoadOrStore(strings.ToLower(domain), struct{}{}); running {
		return
	}
	defer forcedRenewAnnouncers.Delete(strings.ToLower(domain))
	wait := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSRenewalWatchIntervalSeconds)) * time.Second
	if wait <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	tick := time.NewTicker(forcedRenewScanEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		events, err := w.Scan(ctx)
		if err != nil {
			rt.logger.Warn("api: forced renewal scan failed", slog.String("domain", domain), slog.String("error", err.Error()))
			continue
		}
		rt.publishCertRenewed(context.WithoutCancel(ctx), events, false)
		for _, e := range events {
			if strings.EqualFold(e.Host, domain) {
				return
			}
		}
	}
}

const auditActionCertRenew = "domain.certificate_renew"

// auditCertRenew names the domain, which the status page renew URL does not carry.
func (rt *Router) auditCertRenew(r *http.Request, domain string, status int) {
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: certificate renew audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, Path: auditRequestPath(r.URL.Path) + "#" + domain, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: auditActionCertRenew,
	}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil {
		rt.logger.Warn("api: certificate renew audit save failed", slog.String("error", err.Error()), slog.String("domain", domain))
	}
}

// annotateDomainIssues attaches the last ingress pass's per-domain problems.
// Best effort: a read failure only omits them.
func (rt *Router) annotateDomainIssues(ctx context.Context, rows []domainResource) {
	reader, ok := rt.domainTLSCert.(domainConditionsReader)
	if !ok || len(rows) == 0 {
		return
	}
	conds, _, known, err := reader.ListDomainConditions(ctx)
	if err != nil {
		rt.logger.Warn("api: list domains: conditions skipped", slog.String("error", err.Error()))
		return
	}
	if !known || len(conds) == 0 {
		return
	}
	byDomain := make(map[string][]store.DomainCondition, len(conds))
	for _, c := range conds {
		byDomain[c.Domain] = append(byDomain[c.Domain], c)
	}
	for i := range rows {
		rows[i].Issues = byDomain[rows[i].Domain]
	}
}

// pathRuleAttentionItems raises one item per visible domain whose path rules the last ingress pass refused.
func (rt *Router) pathRuleAttentionItems(r *http.Request, abilities []string) []attention.Item {
	reader, ok := rt.domainTLSCert.(domainConditionsReader)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	conds, _, _, err := reader.ListDomainConditions(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: domain conditions failed", slog.String("error", err.Error()))
		return nil
	}
	conds = slices.DeleteFunc(conds, func(c store.DomainCondition) bool { return c.Code != store.DomainCondPathRuleRefused })
	if len(conds) == 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	domains, err := rt.domains.ListServiceDomains(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list domains failed", slog.String("error", err.Error()))
		return nil
	}
	owner := make(map[string]string, len(domains))
	for _, d := range domains {
		owner[d.Domain] = d.ServiceName
	}
	var items []attention.Item
	for _, c := range conds {
		if app := owner[c.Domain]; app != "" && canSee(app) {
			items = append(items, feedItem(attention.Warning, attention.KindPathRuleRefused, c.Domain, c.Message, map[string]string{"app": app}))
		}
	}
	return items
}

// certResetGate coalesces cache resets, since each one briefly drops every listener.
type certResetGate struct {
	mu      sync.Mutex
	last    time.Time
	pending bool
}

// requestCertCacheReset resets now when the minimum interval has passed, else
// schedules one trailing reset so a dropped certificate is still evicted.
func (rt *Router) requestCertCacheReset(ctx context.Context, domain string) {
	if rt.certCacheReset == nil {
		return
	}
	interval := 30 * time.Second
	if rt.runtimeSettings != nil {
		interval = time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyCertResetMinInterval)) * time.Second
	}
	g := &rt.certReset
	g.mu.Lock()
	wait := interval - time.Since(g.last)
	if wait > 0 {
		if !g.pending {
			g.pending = true
			time.AfterFunc(wait, func() {
				g.mu.Lock()
				g.pending = false
				g.last = time.Now()
				g.mu.Unlock()
				rt.runCertCacheReset(context.Background(), domain)
			})
		}
		g.mu.Unlock()
		return
	}
	g.last = time.Now()
	g.mu.Unlock()
	rt.runCertCacheReset(ctx, domain)
}

func (rt *Router) runCertCacheReset(ctx context.Context, domain string) {
	if err := rt.certCacheReset(ctx); err != nil {
		rt.logger.Warn("api: reset certificate cache after renewal", slog.String("domain", domain), slog.String("error", err.Error()))
	}
}
