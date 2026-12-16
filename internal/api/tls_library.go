package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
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
	PruneTLSLibraryVersions(ctx context.Context, id string, keep int) ([]int, error)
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
}

type tlsLibraryRollbackRequest struct {
	Version int `json:"version"`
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
}

type tlsLibraryListResponse struct {
	Items []tlsLibraryCertResource `json:"items"`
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
}

func (rt *Router) tlsLibrary(w http.ResponseWriter) (tlsLibraryStore, bool) {
	s, ok := rt.domainTLSCert.(tlsLibraryStore)
	if !ok {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSLibraryUnavailable, "this store does not support the own certificates library")
	}
	return s, ok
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
		h = strings.ToLower(strings.TrimSpace(h))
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
		perApp[strings.ToLower(u.Domain)] = true
	}
	return hosts, perApp, nil
}

// tlsLibraryMatchable is the library as the ingress sees it: enabled, active, unexpired.
func (rt *Router) tlsLibraryMatchable(ctx context.Context, s tlsLibraryStore) ([]ingress.LibraryCert, error) {
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyTLSLibraryEnabled) {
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
	return rt.tlsLibraryCoveredHosts(ctx)[strings.ToLower(domain)]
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
	v := ingress.ValidateLibraryCert(certPEM, req.Key, time.Now(), warn, nil)
	resp := tlsLibraryValidationResponse{Valid: v.OK(), DryRun: req.DryRun, Report: v.Report,
		Impact: ingress.LibraryImpact{NewlyCovered: []string{}, Shadowed: []string{}, Conflicts: []ingress.LibraryConflict{}}}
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
	return v, resp, nil
}

func (rt *Router) decodeTLSLibraryUpload(w http.ResponseWriter, r *http.Request) (tlsLibraryUploadRequest, bool) {
	var req tlsLibraryUploadRequest
	if !decodeReqLimit(w, r, &req, maxTLSLibraryBody) {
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

// handleCreateTLSLibraryCert adds a certificate to the library, or with dry_run only reports what would change.
func (rt *Router) handleCreateTLSLibraryCert(w http.ResponseWriter, r *http.Request) {
	rt.uploadTLSLibraryCert(w, r, "")
}

// handleReplaceTLSLibraryCert uploads a new version of a library certificate and serves it; old versions stay for rollback.
func (rt *Router) handleReplaceTLSLibraryCert(w http.ResponseWriter, r *http.Request) {
	rt.uploadTLSLibraryCert(w, r, r.PathValue("id"))
}

func (rt *Router) uploadTLSLibraryCert(w http.ResponseWriter, r *http.Request, id string) {
	s, ok := rt.tlsLibrary(w)
	if !ok {
		return
	}
	req, ok := rt.decodeTLSLibraryUpload(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if id != "" {
		_, found, err := s.GetTLSLibraryCert(ctx, id)
		if err != nil {
			rt.internalError(w, "api: get tls library cert failed", err)
			return
		}
		if !found {
			writeError(w, http.StatusNotFound, "certificate not found")
			return
		}
	}
	v, resp, err := rt.checkTLSLibraryUpload(ctx, s, req, id)
	if err != nil {
		rt.internalError(w, "api: check tls library cert failed", err)
		return
	}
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

	tlsLibraryMu.Lock()
	defer tlsLibraryMu.Unlock()
	now := time.Now().UTC()
	ver := store.TLSLibraryVersion{CertID: id, Version: 1, SANs: v.Report.SANs, Issuer: v.Report.Issuer,
		NotBefore: v.Leaf.NotBefore, NotAfter: v.Leaf.NotAfter, Fingerprint: v.Report.Fingerprint, CreatedAt: now}
	action := auditActionTLSLibraryReplace
	if id == "" {
		action = auditActionTLSLibraryAdd
		if ver.CertID, err = newTLSLibraryID(); err != nil {
			rt.internalError(w, "api: tls library id failed", err)
			return
		}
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
	svc := store.TLSLibrarySecretsKey(ver.CertID, ver.Version)
	if code, msg, err := rt.writeTLSLibrarySecrets(ctx, svc, v.ChainPEM, req.Key); err != nil {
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
		rt.eraseTLSLibrarySecrets(ctx, ver.CertID, svc)
		rt.logger.Error("api: save tls library record failed", slog.String("error", err.Error()), slog.String("cert_id", ver.CertID))
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertSaveRow, "recording the certificate failed, the upload was rolled back and nothing changed")
		return
	}
	if id != "" {
		rt.pruneTLSLibrary(ctx, s, id)
	}
	rt.nudgeReconciler()
	c, _, err := s.GetTLSLibraryCert(ctx, ver.CertID)
	if err != nil {
		rt.internalError(w, "api: get tls library cert failed", err)
		return
	}
	status := http.StatusCreated
	if id != "" {
		status = http.StatusOK
	}
	rt.auditTLSLibrary(r, action, c, status)
	served, err := rt.tlsLibraryServed(ctx, s)
	if err != nil {
		rt.logger.Warn("api: tls library coverage failed", slog.String("error", err.Error()))
	}
	writeJSON(w, status, toTLSLibraryCertResource(c, served[c.ID]))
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

func (rt *Router) eraseTLSLibrarySecrets(ctx context.Context, id, svc string) {
	if err := rt.domainTLSCertSecrets.DeleteAll(context.WithoutCancel(ctx), svc); err != nil {
		rt.logger.Error("api: erase tls library secrets failed", slog.String("error", err.Error()), slog.String("cert_id", id), slog.String("service", svc))
	}
}

// pruneTLSLibrary drops versions past the kept count, with their stored keys.
func (rt *Router) pruneTLSLibrary(ctx context.Context, s tlsLibraryStore, id string) {
	keep := rt.runtimeSettings.Int(ctx, runtimesettings.KeyTLSLibraryVersionsKept)
	if keep < 1 {
		keep = 1
	}
	removed, err := s.PruneTLSLibraryVersions(ctx, id, keep)
	if err != nil {
		rt.logger.Warn("api: prune tls library versions failed", slog.String("error", err.Error()), slog.String("cert_id", id))
	}
	for _, n := range removed {
		rt.eraseTLSLibrarySecrets(ctx, id, store.TLSLibrarySecretsKey(id, n))
	}
}

// handleRollbackTLSLibraryCert serves an earlier kept version again; an expired version is refused.
func (rt *Router) handleRollbackTLSLibraryCert(w http.ResponseWriter, r *http.Request) {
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
	if time.Now().After(target.NotAfter) {
		writeCodedError(w, http.StatusConflict, errCodeTLSLibraryExpired, "version "+strconv.Itoa(req.Version)+" has expired and cannot be served again")
		return
	}
	if err := s.SetTLSLibraryActiveVersion(ctx, id, req.Version); err != nil {
		rt.internalError(w, "api: rollback tls library cert failed", err)
		return
	}
	rt.nudgeReconciler()
	c, _, err := s.GetTLSLibraryCert(ctx, id)
	if err != nil {
		rt.internalError(w, "api: get tls library cert failed", err)
		return
	}
	rt.auditTLSLibrary(r, auditActionTLSLibraryRollback, c, http.StatusOK)
	writeJSON(w, http.StatusOK, toTLSLibraryCertResource(c, nil))
}

// handleDeleteTLSLibraryCert removes a library certificate and erases every stored version.
func (rt *Router) handleDeleteTLSLibraryCert(w http.ResponseWriter, r *http.Request) {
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
	tlsLibraryMu.Lock()
	defer tlsLibraryMu.Unlock()
	c, found, err := s.GetTLSLibraryCert(ctx, id)
	if err != nil {
		rt.internalError(w, "api: get tls library cert failed", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "certificate not found")
		return
	}
	vs, err := s.ListTLSLibraryVersions(ctx, id)
	if err != nil {
		rt.internalError(w, "api: list tls library versions failed", err)
		return
	}
	if err := s.DeleteTLSLibraryCert(ctx, id); err != nil {
		rt.logger.Error("api: delete tls library cert failed", slog.String("error", err.Error()), slog.String("cert_id", id))
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertDeleteRow, "removing the certificate record failed, the certificate is still in use")
		return
	}
	rt.nudgeReconciler()
	var failed bool
	for _, v := range vs {
		if err := rt.domainTLSCertSecrets.DeleteAll(ctx, store.TLSLibrarySecretsKey(id, v.Version)); err != nil {
			failed = true
			rt.logger.Error("api: erase tls library secrets failed", slog.String("error", err.Error()), slog.String("cert_id", id))
		}
	}
	rt.auditTLSLibrary(r, auditActionTLSLibraryRemove, c, http.StatusNoContent)
	if failed {
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertDeleteStoredKey, "the certificate is no longer used, but a stored key could not be erased: send the removal again")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// auditTLSLibrary records metadata only: id, name, version, fingerprint and names, never PEM.
func (rt *Router) auditTLSLibrary(r *http.Request, action string, c store.TLSLibraryCert, status int) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: tls library audit id failed", slog.String("error", err.Error()))
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	detail, _ := json.Marshal(map[string]string{
		"cert_id": c.ID, "name": c.Name, "version": strconv.Itoa(c.ActiveVersion),
		"fingerprint": c.Active.Fingerprint, "sans": strings.Join(c.Active.SANs, ","),
	})
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot,
		Method: r.Method, Path: r.URL.Path, StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, Detail: string(detail),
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
	return tlsLibraryCertResource{
		ID: c.ID, Name: c.Name, Status: c.Status, ActiveVersion: c.ActiveVersion, SANs: c.Active.SANs, Issuer: c.Active.Issuer,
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
