package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

// tlsLibraryStore is the optional store surface of the own certificates
// library, reached by type assertion so the core Store interface does not grow.
type tlsLibraryStore interface {
	CreateTLSLibraryCert(ctx context.Context, c store.TLSLibraryCert, v store.TLSLibraryVersion) error
	AddTLSLibraryVersion(ctx context.Context, v store.TLSLibraryVersion) error
	SetTLSLibraryActiveVersion(ctx context.Context, id string, version int) error
	GetTLSLibraryCert(ctx context.Context, id string) (store.TLSLibraryCert, bool, error)
	ListTLSLibraryCerts(ctx context.Context) ([]store.TLSLibraryCert, error)
	ListTLSLibraryVersions(ctx context.Context, id string) ([]store.TLSLibraryVersion, error)
	PrunableTLSLibraryVersions(ctx context.Context, id string, keep int) ([]store.TLSLibraryVersion, error)
	DeleteTLSLibraryVersion(ctx context.Context, id string, version int) error
	ListSecretServicesWithPrefix(ctx context.Context, prefix string) ([]string, error)
	DeleteTLSLibraryCert(ctx context.Context, id string) error
}

// maxTLSLibraryBody caps an upload; a long chain plus key stays well under it.
const maxTLSLibraryBody = 256 << 10

// tlsLibraryMu serializes library writes so version numbers and their secrets never race.
var tlsLibraryMu sync.Mutex

const (
	auditActionTLSLibraryAdd      = "tls_library.add"
	auditActionTLSLibraryReplace  = "tls_library.replace"
	auditActionTLSLibraryRollback = "tls_library.rollback"
	auditActionTLSLibraryRemove   = "tls_library.remove"

	errCodeTLSLibraryUnavailable = "tls_library_unavailable"
	errCodeTLSLibraryInvalid     = "tls_library_invalid_certificate"
	errCodeTLSLibraryExpired     = "tls_library_version_expired"
)

// tlsLibraryUploadRequest carries the PEM inputs; the key is input only and never echoed.
type tlsLibraryUploadRequest struct {
	Name   string `json:"name"`
	Cert   string `json:"cert"`
	Chain  string `json:"chain"`
	Key    string `json:"key"`
	CertID string `json:"cert_id"`
	DryRun bool   `json:"dry_run"`
	// ConfirmLostHosts accepts a replacement that stops serving hosts.
	ConfirmLostHosts bool `json:"confirm_lost_hosts"`
	// SwapCheck false skips the handshake check after the swap; absent means check.
	SwapCheck *bool `json:"swap_check"`
}

type tlsLibraryRollbackRequest struct {
	Version          int   `json:"version"`
	DryRun           bool  `json:"dry_run"`
	ConfirmLostHosts bool  `json:"confirm_lost_hosts"`
	SwapCheck        *bool `json:"swap_check"`
}

// tlsLibraryCertResource is a library certificate's public metadata, never its key.
type tlsLibraryCertResource struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Status        string   `json:"status"`
	ActiveVersion int      `json:"active_version"`
	SANs          []string `json:"sans"`
	Issuer        string   `json:"issuer"`
	NotBefore     string   `json:"not_before"`
	NotAfter      string   `json:"not_after"`
	DaysLeft      int      `json:"days_left"`
	Expired       bool     `json:"expired"`
	Fingerprint   string   `json:"fingerprint"`
	CreatedAt     string   `json:"created_at"`
	CreatedBy     string   `json:"created_by"`
	ServedHosts   []string `json:"served_hosts"`
	// NoLongerCovered is set by a replace that stops serving hosts.
	NoLongerCovered []string `json:"no_longer_covered,omitempty"`
	// SwapCheck and SwapWarning report the handshake check after a replace or rollback.
	SwapCheck   []tlsSwapHostResult `json:"swap_check,omitempty"`
	SwapWarning string              `json:"swap_warning,omitempty"`
}

type tlsLibraryListResponse struct {
	Items []tlsLibraryCertResource `json:"items"`
	// DashboardHost is the dashboard's own domain, so a client can tell it apart from app hosts.
	DashboardHost string `json:"dashboard_host,omitempty"`
}

type tlsLibraryVersionResource struct {
	Version     int      `json:"version"`
	Active      bool     `json:"active"`
	SANs        []string `json:"sans"`
	Issuer      string   `json:"issuer"`
	NotBefore   string   `json:"not_before"`
	NotAfter    string   `json:"not_after"`
	Expired     bool     `json:"expired"`
	Fingerprint string   `json:"fingerprint"`
	CreatedAt   string   `json:"created_at"`
}

type tlsLibraryVersionsResponse struct {
	CertID   string                      `json:"cert_id"`
	Versions []tlsLibraryVersionResource `json:"versions"`
}

// tlsLibraryValidationResponse is the validation and dry run report.
type tlsLibraryValidationResponse struct {
	Error  string                    `json:"error,omitempty"`
	Code   string                    `json:"code,omitempty"`
	Valid  bool                      `json:"valid"`
	DryRun bool                      `json:"dry_run"`
	Report ingress.LibraryCertReport `json:"report"`
	Impact ingress.LibraryImpact     `json:"impact"`
}

type tlsLibraryCoverageRow struct {
	Host     string `json:"host"`
	Source   string `json:"source"`
	CertID   string `json:"cert_id,omitempty"`
	CertName string `json:"cert_name,omitempty"`
}

type tlsLibraryCoverageResponse struct {
	Enabled   bool                    `json:"enabled"`
	Hosts     []tlsLibraryCoverageRow `json:"hosts"`
	Uncovered []string                `json:"uncovered"`
}

// Coverage sources: an app's own upload, the library, or automatic issuance.
const (
	tlsSourceAppUpload = "app_upload"
	tlsSourceLibrary   = "library"
	tlsSourceAutomatic = "automatic"
)

func (rt *Router) registerTLSLibraryRoutes(mux *http.ServeMux) {
	// ref: 382e5113b63d
	mux.HandleFunc("GET /api/v1/tls/library", rt.requireAbility(AbilityRoot, rt.handleListTLSLibrary))
	mux.HandleFunc("POST /api/v1/tls/library", rt.requireAbility(AbilityRoot, rt.handleCreateTLSLibraryCert))
	mux.HandleFunc("GET /api/v1/tls/library/coverage", rt.requireAbility(AbilityRoot, rt.handleTLSLibraryCoverage))
	mux.HandleFunc("POST /api/v1/tls/library/validate", rt.requireAbility(AbilityRoot, rt.handleValidateTLSLibraryCert))
	mux.HandleFunc("GET /api/v1/tls/library/{id}", rt.requireAbility(AbilityRoot, rt.handleGetTLSLibraryCert))
	mux.HandleFunc("PUT /api/v1/tls/library/{id}", rt.requireAbility(AbilityRoot, rt.handleReplaceTLSLibraryCert))
	mux.HandleFunc("DELETE /api/v1/tls/library/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteTLSLibraryCert))
	mux.HandleFunc("GET /api/v1/tls/library/{id}/versions", rt.requireAbility(AbilityRoot, rt.handleListTLSLibraryVersions))
	mux.HandleFunc("POST /api/v1/tls/library/{id}/rollback", rt.requireAbility(AbilityRoot, rt.handleRollbackTLSLibraryCert))
	// Serves the dashboard with a certificate from the library.
	mux.HandleFunc("POST /api/v1/tls/library/{id}/dashboard", rt.requireAbility(AbilityRoot, rt.handleUseTLSLibraryForDashboard))
}

func (rt *Router) tlsLibrary(w http.ResponseWriter) (tlsLibraryStore, bool) {
	s, ok := rt.domainTLSCert.(tlsLibraryStore)
	if !ok {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSLibraryUnavailable, "this store does not support the own certificates library")
	}
	return s, ok
}

// tlsLibraryHostName is the spelling app domains are saved in: lowercase punycode.
func tlsLibraryHostName(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if ascii, err := spec.ValidateAppDomain(h); err == nil {
		return ascii
	}
	return h
}

// tlsLibraryHosts is every routed host plus the dashboard's own domain.
func (rt *Router) tlsLibraryHosts(ctx context.Context) ([]string, map[string]bool, error) {
	rows, err := rt.domains.ListServiceDomains(ctx)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	var hosts []string
	add := func(h string) {
		h = tlsLibraryHostName(h)
		if h != "" && !seen[h] {
			seen[h] = true
			hosts = append(hosts, h)
		}
	}
	for _, r := range rows {
		add(r.Domain)
	}
	if s, err := rt.ingressSettings.GetIngressSettings(ctx); err == nil {
		add(s.PrimaryDomain)
	}
	sort.Strings(hosts)
	uploads, err := rt.domainTLSCert.ListDomainTLSCerts(ctx)
	if err != nil {
		return nil, nil, err
	}
	perApp := make(map[string]bool, len(uploads))
	for _, u := range uploads {
		perApp[tlsLibraryHostName(u.Domain)] = true
	}
	return hosts, perApp, nil
}

// tlsLibraryMatchable is the library as the ingress sees it: enabled, active, unexpired.
func (rt *Router) tlsLibraryMatchable(ctx context.Context, s tlsLibraryStore) ([]ingress.LibraryCert, error) {
	// Without a secrets manager the ingress cannot read any library key, so nothing is served.
	if rt.domainTLSCertSecrets == nil || !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyTLSLibraryEnabled) {
		return nil, nil
	}
	certs, err := s.ListTLSLibraryCerts(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]ingress.LibraryCert, 0, len(certs))
	for _, c := range certs {
		if c.Status == store.TLSLibraryStatusActive && c.Active.NotAfter.After(now) {
			out = append(out, ingress.LibraryCert{ID: c.ID, Name: c.Name, Version: c.ActiveVersion, SANs: c.Active.SANs, NotAfter: c.Active.NotAfter})
		}
	}
	return out, nil
}

// tlsLibraryCoveredHosts is every known host a library certificate serves. Best effort.
func (rt *Router) tlsLibraryCoveredHosts(ctx context.Context) map[string]bool {
	s, ok := rt.domainTLSCert.(tlsLibraryStore)
	if !ok {
		return nil
	}
	lib, err := rt.tlsLibraryMatchable(ctx, s)
	if err != nil || len(lib) == 0 {
		return nil
	}
	hosts, perApp, err := rt.tlsLibraryHosts(ctx)
	if err != nil {
		rt.logger.Warn("api: tls library coverage skipped", slog.String("error", err.Error()))
		return nil
	}
	out := map[string]bool{}
	for _, h := range hosts {
		if _, ok := ingress.SelectLibraryCert(h, perApp[h], lib); ok {
			out[h] = true
		}
	}
	return out
}

// tlsLibraryCovers reports whether the library serves domain, for the renew refusal.
func (rt *Router) tlsLibraryCovers(ctx context.Context, domain string) bool {
	return rt.tlsLibraryCoveredHosts(ctx)[tlsLibraryHostName(domain)]
}

// handleListTLSLibrary lists the own certificates library with the hosts each one serves.
func (rt *Router) handleListTLSLibrary(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return
	}
	certs, err := s.ListTLSLibraryCerts(r.Context())
	if err != nil {
		rt.internalError(w, "api: list tls library failed", err)
		return
	}
	served, err := rt.tlsLibraryServed(r.Context(), s)
	if err != nil {
		rt.internalError(w, "api: tls library coverage failed", err)
		return
	}
	out := tlsLibraryListResponse{Items: make([]tlsLibraryCertResource, 0, len(certs))}
	if is, err := rt.ingressSettings.GetIngressSettings(r.Context()); err == nil {
		out.DashboardHost = tlsLibraryHostName(is.PrimaryDomain)
	}
	for _, c := range certs {
		out.Items = append(out.Items, toTLSLibraryCertResource(c, served[c.ID]))
	}
	writeJSON(w, http.StatusOK, out)
}

// tlsLibraryServed maps certificate id to the hosts it serves now.
func (rt *Router) tlsLibraryServed(ctx context.Context, s tlsLibraryStore) (map[string][]string, error) {
	rows, _, err := rt.tlsLibraryCoverage(ctx, s)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, row := range rows {
		if row.Source == tlsSourceLibrary {
			out[row.CertID] = append(out[row.CertID], row.Host)
		}
	}
	return out, nil
}

func (rt *Router) tlsLibraryCoverage(ctx context.Context, s tlsLibraryStore) ([]tlsLibraryCoverageRow, []string, error) {
	lib, err := rt.tlsLibraryMatchable(ctx, s)
	if err != nil {
		return nil, nil, err
	}
	hosts, perApp, err := rt.tlsLibraryHosts(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows := make([]tlsLibraryCoverageRow, 0, len(hosts))
	uncovered := []string{}
	for _, h := range hosts {
		row := tlsLibraryCoverageRow{Host: h, Source: tlsSourceAutomatic}
		switch c, ok := ingress.SelectLibraryCert(h, perApp[h], lib); {
		case perApp[h]:
			row.Source = tlsSourceAppUpload
		case ok:
			row.Source, row.CertID, row.CertName = tlsSourceLibrary, c.ID, c.Name
		default:
			uncovered = append(uncovered, h)
		}
		rows = append(rows, row)
	}
	return rows, uncovered, nil
}

// handleTLSLibraryCoverage reports, for every routed host and the dashboard domain, which certificate serves it.
func (rt *Router) handleTLSLibraryCoverage(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return
	}
	rows, uncovered, err := rt.tlsLibraryCoverage(r.Context(), s)
	if err != nil {
		rt.internalError(w, "api: tls library coverage failed", err)
		return
	}
	writeJSON(w, http.StatusOK, tlsLibraryCoverageResponse{
		Enabled: rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyTLSLibraryEnabled), Hosts: rows, Uncovered: uncovered,
	})
}

// handleGetTLSLibraryCert returns one library certificate's metadata.
func (rt *Router) handleGetTLSLibraryCert(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return
	}
	c, found, err := s.GetTLSLibraryCert(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.internalError(w, "api: get tls library cert failed", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "certificate not found")
		return
	}
	served, err := rt.tlsLibraryServed(r.Context(), s)
	if err != nil {
		rt.internalError(w, "api: tls library coverage failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toTLSLibraryCertResource(c, served[c.ID]))
}

// handleListTLSLibraryVersions lists the kept versions of a library certificate, newest first.
func (rt *Router) handleListTLSLibraryVersions(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	c, found, err := s.GetTLSLibraryCert(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: get tls library cert failed", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "certificate not found")
		return
	}
	vs, err := s.ListTLSLibraryVersions(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: list tls library versions failed", err)
		return
	}
	now := time.Now()
	out := tlsLibraryVersionsResponse{CertID: id, Versions: make([]tlsLibraryVersionResource, 0, len(vs))}
	for _, v := range vs {
		out.Versions = append(out.Versions, tlsLibraryVersionResource{
			Version: v.Version, Active: v.Version == c.ActiveVersion, SANs: v.SANs, Issuer: v.Issuer,
			NotBefore: v.NotBefore.UTC().Format(time.RFC3339), NotAfter: v.NotAfter.UTC().Format(time.RFC3339),
			Expired: now.After(v.NotAfter), Fingerprint: v.Fingerprint, CreatedAt: v.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// checkTLSLibraryUpload validates a request against the current hosts and library.
func (rt *Router) checkTLSLibraryUpload(ctx context.Context, s tlsLibraryStore, req tlsLibraryUploadRequest, selfID string) (ingress.ValidatedLibraryCert, tlsLibraryValidationResponse, error) {
	certPEM := strings.TrimSpace(req.Cert)
	if chain := strings.TrimSpace(req.Chain); chain != "" {
		certPEM += "\n" + chain
	}
	warn := rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSLibraryExpiryWarnDays)
	maxChain := rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSLibraryMaxChainCerts)
	v := ingress.ValidateLibraryCert(certPEM, req.Key, time.Now(), warn, maxChain, netguard.DefaultTrust.Roots())
	resp := tlsLibraryValidationResponse{Valid: v.OK(), DryRun: req.DryRun, Report: v.Report,
		Impact: emptyTLSLibraryImpact()}
	if v.Leaf == nil {
		return v, resp, nil
	}
	lib, err := rt.tlsLibraryMatchable(ctx, s)
	if err != nil {
		return v, resp, err
	}
	hosts, perApp, err := rt.tlsLibraryHosts(ctx)
	if err != nil {
		return v, resp, err
	}
	cand := ingress.LibraryCert{ID: selfID, SANs: v.Report.SANs, NotAfter: v.Leaf.NotAfter}
	if cand.ID == "" {
		cand.ID = "new"
	}
	resp.Impact = ingress.ImpactOf(cand, hosts, perApp, lib)
	if selfID != "" {
		err = rt.tlsLibrarySwapImpact(ctx, s, swapCandidate{cert: cand, issuer: v.Report.Issuer, chainPEM: v.ChainPEM}, hosts, perApp, lib, &resp.Impact)
	}
	return v, resp, err
}

func (rt *Router) decodeTLSLibraryUpload(w http.ResponseWriter, r *http.Request) (tlsLibraryUploadRequest, bool) {
	var req tlsLibraryUploadRequest
	if refuseOversizedTLSUpload(w, r) || !decodeReqLimit(w, r, &req, maxTLSLibraryBody) {
		return req, false
	}
	if strings.TrimSpace(req.Cert) == "" || strings.TrimSpace(req.Key) == "" {
		writeError(w, http.StatusBadRequest, "cert and key are both required")
		return req, false
	}
	return req, true
}

// handleValidateTLSLibraryCert checks a certificate and key without storing anything.
func (rt *Router) handleValidateTLSLibraryCert(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return
	}
	req, ok := rt.decodeTLSLibraryUpload(w, r)
	if !ok {
		return
	}
	req.DryRun = true
	_, resp, err := rt.checkTLSLibraryUpload(r.Context(), s, req, strings.TrimSpace(req.CertID))
	if err != nil {
		rt.internalError(w, "api: validate tls library cert failed", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// tlsLibraryAuditInfo collects what a mutation's audit entry names, filled as the handler learns it.
type tlsLibraryAuditInfo struct {
	action string
	cert   store.TLSLibraryCert
	dryRun bool
}

// tlsLibraryStatusWriter records the status a handler sent, so every outcome is audited.
type tlsLibraryStatusWriter struct {
	http.ResponseWriter
	status int
}

func (s *tlsLibraryStatusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// auditedTLSLibrary wraps a mutation so its audit entry carries the real status,
// including refusals and failures after authorization.
func (rt *Router) auditedTLSLibrary(action string, h func(http.ResponseWriter, *http.Request, *tlsLibraryAuditInfo)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sw := &tlsLibraryStatusWriter{ResponseWriter: w, status: http.StatusOK}
		info := &tlsLibraryAuditInfo{action: action, cert: store.TLSLibraryCert{ID: r.PathValue("id")}}
		defer func() { rt.auditTLSLibrary(r, info, sw.status) }()
		h(sw, r, info)
	}
}

// handleCreateTLSLibraryCert adds a certificate to the library, or with dry_run only reports what would change.
func (rt *Router) handleCreateTLSLibraryCert(w http.ResponseWriter, r *http.Request) {
	rt.auditedTLSLibrary(auditActionTLSLibraryAdd, func(w http.ResponseWriter, r *http.Request, info *tlsLibraryAuditInfo) {
		rt.uploadTLSLibraryCert(w, r, "", info)
	})(w, r)
}

// handleReplaceTLSLibraryCert uploads a new version of a library certificate and serves it; old versions stay for rollback.
func (rt *Router) handleReplaceTLSLibraryCert(w http.ResponseWriter, r *http.Request) {
	rt.auditedTLSLibrary(auditActionTLSLibraryReplace, func(w http.ResponseWriter, r *http.Request, info *tlsLibraryAuditInfo) {
		rt.uploadTLSLibraryCert(w, r, r.PathValue("id"), info)
	})(w, r)
}

func (rt *Router) uploadTLSLibraryCert(w http.ResponseWriter, r *http.Request, id string, info *tlsLibraryAuditInfo) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return
	}
	req, ok := rt.decodeTLSLibraryUpload(w, r)
	if !ok {
		return
	}
	info.dryRun = req.DryRun
	ctx := r.Context()
	if !req.DryRun {
		tlsLibraryMu.Lock()
		defer tlsLibraryMu.Unlock()
	}
	previous := 0
	if id != "" {
		if !rt.guardTLSLibraryCert(w, r, id) {
			return
		}
		c, found, err := s.GetTLSLibraryCert(ctx, id)
		if err != nil {
			rt.internalError(w, "api: get tls library cert failed", err)
			return
		}
		if !found {
			writeError(w, http.StatusNotFound, "certificate not found")
			return
		}
		info.cert, previous = c, c.ActiveVersion
	}
	v, resp, err := rt.checkTLSLibraryUpload(ctx, s, req, id)
	if err != nil {
		rt.internalError(w, "api: check tls library cert failed", err)
		return
	}
	if !rt.guardTLSLibraryCert(w, r, "", v.Report.SANs...) {
		return
	}
	info.cert.Active.Fingerprint, info.cert.Active.SANs = v.Report.Fingerprint, v.Report.SANs
	if !v.OK() {
		resp.Error, resp.Code = "the certificate cannot be used: "+strings.Join(v.Report.Errors, "; "), errCodeTLSLibraryInvalid
		writeJSON(w, http.StatusBadRequest, resp)
		return
	}
	if req.DryRun {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if rt.domainTLSCertSecrets == nil {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSCertNoMasterKey, msgTLSCertNoMasterKey)
		return
	}
	if refuseLostHosts(w, resp, req.ConfirmLostHosts) {
		return
	}

	now := time.Now().UTC()
	ver := store.TLSLibraryVersion{CertID: id, Version: 1, SANs: v.Report.SANs, Issuer: v.Report.Issuer,
		NotBefore: v.Leaf.NotBefore, NotAfter: v.Leaf.NotAfter, Fingerprint: v.Report.Fingerprint, CreatedAt: now}
	if id == "" {
		if ver.CertID, err = newTLSLibraryID(); err != nil {
			rt.internalError(w, "api: tls library id failed", err)
			return
		}
		info.cert.ID = ver.CertID
	} else {
		vs, err := s.ListTLSLibraryVersions(ctx, id)
		if err != nil {
			rt.internalError(w, "api: list tls library versions failed", err)
			return
		}
		if len(vs) > 0 {
			ver.Version = vs[0].Version + 1
		}
	}
	info.cert.ActiveVersion = ver.Version
	suffix, err := newTLSLibraryID()
	if err != nil {
		rt.internalError(w, "api: tls library id failed", err)
		return
	}
	ver.SecretRef = store.TLSLibrarySecretsKey(ver.CertID, ver.Version, suffix)
	if code, msg, err := rt.writeTLSLibrarySecrets(ctx, ver.SecretRef, v.ChainPEM, v.KeyPEM); err != nil {
		rt.logger.Error("api: save tls library secrets failed", slog.String("error", err.Error()), slog.String("cert_id", ver.CertID))
		writeCodedError(w, http.StatusInternalServerError, code, msg)
		return
	}
	if id == "" {
		name := strings.TrimSpace(req.Name)
		if name == "" && len(ver.SANs) > 0 {
			name = ver.SANs[0]
		}
		if len(name) > 120 {
			name = name[:120]
		}
		_, _, actor, _ := rt.currentActor(r)
		err = s.CreateTLSLibraryCert(ctx, store.TLSLibraryCert{ID: ver.CertID, Name: name, CreatedAt: now, CreatedBy: actor}, ver)
	} else {
		err = s.AddTLSLibraryVersion(ctx, ver)
	}
	if err != nil {
		rt.eraseTLSLibrarySecrets(ctx, ver.CertID, ver.SecretRef)
		rt.logger.Error("api: save tls library record failed", slog.String("error", err.Error()), slog.String("cert_id", ver.CertID))
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertSaveRow, "recording the certificate failed, the upload was rolled back and nothing changed")
		return
	}
	rt.nudgeReconciler()
	var swap tlsSwapReport
	if id != "" {
		if swap, ok = rt.checkTLSSwapOrRollBack(w, r, s, req.SwapCheck, id, previous, ver); !ok {
			return
		}
		// Pruned only after the check, so the version to fall back to is still there.
		rt.pruneTLSLibrary(ctx, s, id)
	}
	c, _, err := s.GetTLSLibraryCert(ctx, ver.CertID)
	if err != nil {
		rt.internalError(w, "api: get tls library cert failed", err)
		return
	}
	info.cert = c
	served, err := rt.tlsLibraryServed(ctx, s)
	if err != nil {
		rt.logger.Warn("api: tls library coverage failed", slog.String("error", err.Error()))
	}
	status := http.StatusCreated
	if id != "" {
		status = http.StatusOK
	}
	out := toTLSLibraryCertResource(c, served[c.ID])
	out.NoLongerCovered = resp.Impact.NoLongerCovered
	out.SwapCheck, out.SwapWarning = swap.hosts, swap.warning
	writeJSON(w, status, out)
}

// writeTLSLibrarySecrets stores chain and key, erasing both if either write fails.
func (rt *Router) writeTLSLibrarySecrets(ctx context.Context, svc, chainPEM, keyPEM string) (code, msg string, err error) {
	if err := rt.domainTLSCertSecrets.SetValue(ctx, svc, store.DomainTLSCertCertificateEnvKey, chainPEM); err != nil {
		rt.eraseTLSLibrarySecrets(ctx, "", svc)
		return errCodeTLSCertSaveCert, "saving the certificate failed, nothing changed", err
	}
	if err := rt.domainTLSCertSecrets.SetValue(ctx, svc, store.DomainTLSCertPrivateKeyEnvKey, keyPEM); err != nil {
		rt.eraseTLSLibrarySecrets(ctx, "", svc)
		return errCodeTLSCertSaveKey, "saving the private key failed, nothing changed", err
	}
	return "", "", nil
}

func (rt *Router) eraseTLSLibrarySecrets(ctx context.Context, id, svc string) bool {
	if err := rt.domainTLSCertSecrets.DeleteAll(context.WithoutCancel(ctx), svc); err != nil {
		rt.logger.Error("api: erase tls library secrets failed", slog.String("error", err.Error()), slog.String("cert_id", id), slog.String("service", svc))
		return false
	}
	return true
}

// pruneTLSLibrary drops versions past the kept count: the stored key is erased
// first and the row goes only once that worked, so no key outlives its record.
func (rt *Router) pruneTLSLibrary(ctx context.Context, s tlsLibraryStore, id string) {
	keep := max(rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSLibraryVersionsKept), 1)
	old, err := s.PrunableTLSLibraryVersions(ctx, id, keep)
	if err != nil {
		rt.logger.Warn("api: list prunable tls library versions failed", slog.String("error", err.Error()), slog.String("cert_id", id))
		return
	}
	for _, v := range old {
		if v.SecretRef != "" && !rt.eraseTLSLibrarySecrets(ctx, id, v.SecretRef) {
			continue
		}
		if err := s.DeleteTLSLibraryVersion(ctx, id, v.Version); err != nil {
			rt.logger.Warn("api: prune tls library version failed", slog.String("error", err.Error()), slog.String("cert_id", id))
		}
	}
}

// handleRollbackTLSLibraryCert serves an earlier kept version again; an expired version is refused.
func (rt *Router) handleRollbackTLSLibraryCert(w http.ResponseWriter, r *http.Request) {
	rt.auditedTLSLibrary(auditActionTLSLibraryRollback, rt.rollbackTLSLibraryCert)(w, r)
}

func (rt *Router) rollbackTLSLibraryCert(w http.ResponseWriter, r *http.Request, info *tlsLibraryAuditInfo) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return
	}
	var req tlsLibraryRollbackRequest
	if !decodeReq(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	ctx := r.Context()
	if !rt.guardTLSLibraryCert(w, r, id) {
		return
	}
	info.cert.ActiveVersion, info.dryRun = req.Version, req.DryRun
	tlsLibraryMu.Lock()
	defer tlsLibraryMu.Unlock()
	vs, err := s.ListTLSLibraryVersions(ctx, id)
	if err != nil {
		rt.internalError(w, "api: list tls library versions failed", err)
		return
	}
	var target *store.TLSLibraryVersion
	for i := range vs {
		if vs[i].Version == req.Version {
			target = &vs[i]
		}
	}
	if target == nil {
		writeError(w, http.StatusNotFound, "version "+strconv.Itoa(req.Version)+" of this certificate is not kept")
		return
	}
	if !rt.guardTLSLibraryCert(w, r, "", target.SANs...) {
		return
	}
	info.cert.Active = *target
	if time.Now().After(target.NotAfter) {
		writeCodedError(w, http.StatusConflict, errCodeTLSLibraryExpired, "version "+strconv.Itoa(req.Version)+" has expired and cannot be served again")
		return
	}
	current, _, err := s.GetTLSLibraryCert(ctx, id)
	if err != nil {
		rt.internalError(w, "api: get tls library cert failed", err)
		return
	}
	resp, err := rt.tlsLibraryRollbackPreview(ctx, s, id, *target)
	if err != nil {
		rt.internalError(w, "api: tls library rollback preview failed", err)
		return
	}
	if req.DryRun {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	if refuseLostHosts(w, resp, req.ConfirmLostHosts) {
		return
	}
	if err := s.SetTLSLibraryActiveVersion(ctx, id, req.Version); err != nil {
		rt.internalError(w, "api: rollback tls library cert failed", err)
		return
	}
	rt.nudgeReconciler()
	swap, ok := rt.checkTLSSwapOrRollBack(w, r, s, req.SwapCheck, id, current.ActiveVersion, *target)
	if !ok {
		return
	}
	c, _, err := s.GetTLSLibraryCert(ctx, id)
	if err != nil {
		rt.internalError(w, "api: get tls library cert failed", err)
		return
	}
	info.cert = c
	served, err := rt.tlsLibraryServed(ctx, s)
	if err != nil {
		rt.logger.Warn("api: tls library coverage failed", slog.String("error", err.Error()))
	}
	out := toTLSLibraryCertResource(c, served[c.ID])
	out.NoLongerCovered = resp.Impact.NoLongerCovered
	out.SwapCheck, out.SwapWarning = swap.hosts, swap.warning
	writeJSON(w, http.StatusOK, out)
}

// handleDeleteTLSLibraryCert erases every stored key of a library certificate, then removes it.
func (rt *Router) handleDeleteTLSLibraryCert(w http.ResponseWriter, r *http.Request) {
	rt.auditedTLSLibrary(auditActionTLSLibraryRemove, rt.deleteTLSLibraryCert)(w, r)
}

// deleteTLSLibraryCert erases keys before the row, so a failed erase leaves a
// record to retry from, and sweeps the id's prefix for keys no row names.
func (rt *Router) deleteTLSLibraryCert(w http.ResponseWriter, r *http.Request, info *tlsLibraryAuditInfo) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return
	}
	if rt.domainTLSCertSecrets == nil {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSCertNoMasterKey, msgTLSCertNoMasterKey)
		return
	}
	id := r.PathValue("id")
	ctx := r.Context()
	if !rt.guardTLSLibraryCert(w, r, id) {
		return
	}
	tlsLibraryMu.Lock()
	defer tlsLibraryMu.Unlock()
	c, found, err := s.GetTLSLibraryCert(ctx, id)
	if err != nil {
		rt.internalError(w, "api: get tls library cert failed", err)
		return
	}
	if found {
		info.cert = c
	}
	vs, err := s.ListTLSLibraryVersions(ctx, id)
	if err != nil {
		rt.internalError(w, "api: list tls library versions failed", err)
		return
	}
	swept, err := s.ListSecretServicesWithPrefix(ctx, store.TLSLibrarySecretsPrefix(id))
	if err != nil {
		rt.internalError(w, "api: list tls library secrets failed", err)
		return
	}
	services := make([]string, 0, len(vs)+len(swept))
	for _, v := range vs {
		if v.SecretRef != "" {
			services = append(services, v.SecretRef)
		}
	}
	for _, svc := range swept {
		if !slices.Contains(services, svc) {
			services = append(services, svc)
		}
	}
	if !found && len(services) == 0 {
		writeError(w, http.StatusNotFound, "certificate not found")
		return
	}
	failed := false
	for _, svc := range services {
		if !rt.eraseTLSLibrarySecrets(ctx, id, svc) {
			failed = true
		}
	}
	if failed {
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertDeleteStoredKey, "a stored key could not be erased, so the certificate was not removed: send the removal again")
		return
	}
	if found {
		if err := s.DeleteTLSLibraryCert(ctx, id); err != nil {
			rt.logger.Error("api: delete tls library cert failed", slog.String("error", err.Error()), slog.String("cert_id", id))
			writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertDeleteRow, "the stored keys were erased but the certificate record could not be removed: send the removal again")
			return
		}
	}
	rt.nudgeReconciler()
	w.WriteHeader(http.StatusNoContent)
}

// auditTLSLibrary records metadata only: id, name, version, fingerprint and names, never PEM.
func (rt *Router) auditTLSLibrary(r *http.Request, info *tlsLibraryAuditInfo, status int) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: tls library audit id failed", slog.String("error", err.Error()))
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	c := info.cert
	detail, _ := json.Marshal(map[string]string{
		"cert_id": c.ID, "name": c.Name, "version": strconv.Itoa(c.ActiveVersion),
		"fingerprint": c.Active.Fingerprint, "sans": strings.Join(c.Active.SANs, ","), "dry_run": strconv.FormatBool(info.dryRun),
	})
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot,
		Method: r.Method, Path: r.URL.Path, StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: info.action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save tls library audit entry failed", slog.String("error", err.Error()))
	}
}

func toTLSLibraryCertResource(c store.TLSLibraryCert, served []string) tlsLibraryCertResource {
	if served == nil {
		served = []string{}
	}
	left := time.Until(c.Active.NotAfter)
	// The stored status stays; only the answer says the served version ran out.
	status := c.Status
	if status == store.TLSLibraryStatusActive && left <= 0 {
		status = tlsLibraryStatusExpired
	}
	return tlsLibraryCertResource{
		ID: c.ID, Name: c.Name, Status: status, ActiveVersion: c.ActiveVersion, SANs: c.Active.SANs, Issuer: c.Active.Issuer,
		NotBefore: c.Active.NotBefore.UTC().Format(time.RFC3339), NotAfter: c.Active.NotAfter.UTC().Format(time.RFC3339),
		DaysLeft: int(left.Hours() / 24), Expired: left <= 0, Fingerprint: c.Active.Fingerprint,
		CreatedAt: c.CreatedAt.UTC().Format(time.RFC3339), CreatedBy: c.CreatedBy, ServedHosts: served,
	}
}

func newTLSLibraryID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errors.New("generate certificate id: " + err.Error())
	}
	return hex.EncodeToString(b[:]), nil
}
