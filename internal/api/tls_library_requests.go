package api

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// tlsLibraryRequestStore is the optional store surface of company CA signing requests.
type tlsLibraryRequestStore interface {
	tlsLibraryStore
	CreateTLSLibraryRequest(ctx context.Context, r store.TLSLibraryRequest) error
	GetTLSLibraryRequest(ctx context.Context, id string) (store.TLSLibraryRequest, bool, error)
	ListTLSLibraryRequests(ctx context.Context) ([]store.TLSLibraryRequest, error)
	CancelTLSLibraryRequest(ctx context.Context, id string) error
	ExpireTLSLibraryRequest(ctx context.Context, id string) error
	DeleteTLSLibraryRequest(ctx context.Context, id string) error
	ListTLSLibraryRequestsToExpire(ctx context.Context) ([]store.TLSLibraryRequest, error)
	ClearTLSLibraryRequestSecretRef(ctx context.Context, id string) error
	CompleteTLSLibraryRequest(ctx context.Context, id string, c store.TLSLibraryCert, v store.TLSLibraryVersion) error
}

// tlsLibraryKeyReader reads a stored request key back to check the signed certificate against it.
type tlsLibraryKeyReader interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

const (
	auditActionTLSRequestCreate   = "tls_library_request.create"
	auditActionTLSRequestComplete = "tls_library_request.complete"
	auditActionTLSRequestCancel   = "tls_library_request.cancel"
	auditActionTLSRequestDelete   = "tls_library_request.delete"

	errCodeTLSRequestClosed = "tls_library_request_closed"

	tlsKeyECDSAP256 = "ecdsa-p256"
	tlsKeyRSA2048   = "rsa2048"
	tlsKeyRSA3072   = "rsa3072"

	// X.509 upper bounds for a common name and for organization fields.
	maxTLSSubjectField = 64
	maxTLSRequestName  = 120
	// Public CAs stop at 100 names per certificate, so more cannot be signed anyway.
	maxTLSRequestSANs = 100
)

var tlsRequestHostPattern = lazyre.New(`^(\*\.)?([a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.)*[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?$`)

type tlsLibraryRequestCreate struct {
	Name         string   `json:"name"`
	SANs         []string `json:"sans"`
	KeyAlgorithm string   `json:"key_algorithm"`
	Organization string   `json:"organization"`
	OrgUnit      string   `json:"org_unit"`
}

type tlsLibraryRequestComplete struct {
	Cert  string `json:"cert"`
	Chain string `json:"chain"`
}

// tlsLibraryRequestResource is a signing request's public data, never its key or secret reference.
type tlsLibraryRequestResource struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	SANs            []string `json:"sans"`
	KeyAlgorithm    string   `json:"key_algorithm"`
	Status          string   `json:"status"`
	CSRPEM          string   `json:"csr_pem"`
	CreatedBy       string   `json:"created_by"`
	CreatedAt       string   `json:"created_at"`
	CompletedCertID string   `json:"completed_cert_id,omitempty"`
}

type tlsLibraryRequestListResponse struct {
	Items []tlsLibraryRequestResource `json:"items"`
}

// The path is "library-requests" because "library/requests/{id}" would collide with "library/{id}/versions".
func (rt *Router) registerTLSLibraryRequestRoutes(mux *http.ServeMux) {
	// ref: 0f7cc29efeba
	mux.HandleFunc("POST /api/v1/tls/library-requests", rt.requireAbility(AbilityRoot, rt.handleCreateTLSLibraryRequest))
	mux.HandleFunc("GET /api/v1/tls/library-requests", rt.requireAbility(AbilityRoot, rt.handleListTLSLibraryRequests))
	mux.HandleFunc("GET /api/v1/tls/library-requests/{id}", rt.requireAbility(AbilityRoot, rt.handleGetTLSLibraryRequest))
	mux.HandleFunc("GET /api/v1/tls/library-requests/{id}/csr", rt.requireAbility(AbilityRoot, rt.handleGetTLSLibraryRequestCSR))
	mux.HandleFunc("POST /api/v1/tls/library-requests/{id}/complete", rt.requireAbility(AbilityRoot, rt.handleCompleteTLSLibraryRequest))
	mux.HandleFunc("DELETE /api/v1/tls/library-requests/{id}", rt.requireAbility(AbilityRoot, rt.handleCancelTLSLibraryRequest))
	mux.HandleFunc("DELETE /api/v1/tls/library-requests/{id}/record", rt.requireAbility(AbilityRoot, rt.handleDeleteTLSLibraryRequest))
}

func (rt *Router) tlsLibraryRequests(w http.ResponseWriter) (tlsLibraryRequestStore, bool) {
	s, ok := rt.domainTLSCert.(tlsLibraryRequestStore)
	if !ok {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSLibraryUnavailable, "this store does not support certificate requests")
	}
	return s, ok
}

// auditedTLSRequest records every mutation with its real status; the detail holds names and ids only.
func (rt *Router) auditedTLSRequest(action string, h func(http.ResponseWriter, *http.Request, *store.TLSLibraryRequest)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sw := &tlsLibraryStatusWriter{ResponseWriter: w, status: http.StatusOK}
		info := &store.TLSLibraryRequest{ID: r.PathValue("id")}
		defer func() { rt.auditTLSRequest(r, action, info, sw.status) }()
		h(sw, r, info)
	}
}

func (rt *Router) auditTLSRequest(r *http.Request, action string, req *store.TLSLibraryRequest, status int) {
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: tls request audit id failed", slog.String("error", err.Error()))
		return
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	detail, _ := json.Marshal(map[string]string{
		"request_id": req.ID, "name": req.Name, "sans": strings.Join(req.SANs, ","),
		"key_algorithm": req.KeyAlgorithm, "cert_id": req.CompletedCertID,
	})
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot,
		Method: r.Method, Path: r.URL.Path, StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save tls request audit entry failed", slog.String("error", err.Error()))
	}
}

// tlsRequestNames lowercases and checks the wanted names with the library's wildcard rule.
func tlsRequestNames(in []string) ([]string, error) {
	var out []string
	for _, n := range in {
		n = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), "."))
		if n == "" {
			continue
		}
		if net.ParseIP(n) != nil || len(n) > 253 || !tlsRequestHostPattern.MatchString(n) {
			return nil, fmt.Errorf("%q is not a usable DNS name: use a host name, or one leading \"*.\" label as in *.example.com", n)
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("at least one DNS name is required in sans")
	}
	if len(out) > maxTLSRequestSANs {
		return nil, fmt.Errorf("a request can name at most %d DNS names", maxTLSRequestSANs)
	}
	return out, nil
}

// tlsRequestText trims a free text field, refuses control characters and cuts it to limit runes.
func tlsRequestText(label, v string, limit int) (string, error) {
	v = strings.TrimSpace(v)
	if strings.ContainsFunc(v, unicode.IsControl) {
		return "", fmt.Errorf("%s must not contain control characters", label)
	}
	if r := []rune(v); len(r) > limit {
		v = strings.TrimSpace(string(r[:limit]))
	}
	return v, nil
}

func tlsRequestSubjectField(label, v string) ([]string, error) {
	v, err := tlsRequestText(label, v, maxTLSSubjectField)
	if err != nil || v == "" {
		return nil, err
	}
	return []string{v}, nil
}

// newTLSRequestKey makes the private key and returns it as a signer and as PKCS#8 PEM.
func newTLSRequestKey(algorithm string) (crypto.Signer, string, error) {
	var key crypto.Signer
	var err error
	switch algorithm {
	case tlsKeyECDSAP256:
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case tlsKeyRSA2048:
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	case tlsKeyRSA3072:
		key, err = rsa.GenerateKey(rand.Reader, 3072)
	default:
		return nil, "", fmt.Errorf("unknown key algorithm %q", algorithm)
	}
	if err != nil {
		return nil, "", fmt.Errorf("generate key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, "", fmt.Errorf("encode key: %w", err)
	}
	return key, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), nil
}

// handleCreateTLSLibraryRequest generates a private key on this server and returns the CSR for a company CA to sign.
func (rt *Router) handleCreateTLSLibraryRequest(w http.ResponseWriter, r *http.Request) {
	rt.auditedTLSRequest(auditActionTLSRequestCreate, rt.createTLSLibraryRequest)(w, r)
}

func (rt *Router) createTLSLibraryRequest(w http.ResponseWriter, r *http.Request, info *store.TLSLibraryRequest) {
	s, ok := rt.tlsLibraryRequests(w)
	if !ok {
		return
	}
	if _, ok := rt.domainTLSCertSecrets.(tlsLibraryKeyReader); !ok {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSCertNoMasterKey, msgTLSCertNoMasterKey)
		return
	}
	var body tlsLibraryRequestCreate
	if !decodeReqLimit(w, r, &body, maxTLSLibraryBody) {
		return
	}
	sans, err := tlsRequestNames(body.SANs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	algorithm := strings.ToLower(strings.TrimSpace(body.KeyAlgorithm))
	if algorithm == "" {
		algorithm = tlsKeyECDSAP256
	}
	if algorithm != tlsKeyECDSAP256 && algorithm != tlsKeyRSA2048 && algorithm != tlsKeyRSA3072 {
		writeError(w, http.StatusBadRequest, "key_algorithm must be ecdsa-p256, rsa2048 or rsa3072")
		return
	}
	org, err := tlsRequestSubjectField("organization", body.Organization)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	unit, err := tlsRequestSubjectField("org_unit", body.OrgUnit)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, err := tlsRequestText("name", body.Name, maxTLSRequestName)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if name == "" {
		// A host name is ASCII, so this cut cannot split a character.
		name = sans[0][:min(len(sans[0]), maxTLSRequestName)]
	}

	var ids [3]string
	for i := range ids {
		if ids[i], err = newTLSLibraryID(); err != nil {
			rt.internalError(w, "api: tls request id failed", err)
			return
		}
	}
	// The future certificate id is reserved now so the key sits where library removal sweeps.
	req := store.TLSLibraryRequest{ID: ids[0], Name: name, SANs: sans, KeyAlgorithm: algorithm,
		SecretRef: store.TLSLibrarySecretsKey(ids[1], 1, ids[2]), Status: store.TLSLibraryRequestPending, CreatedAt: time.Now().UTC()}
	_, _, req.CreatedBy, _ = rt.currentActor(r)
	*info = req

	key, keyPEM, err := newTLSRequestKey(algorithm)
	if err != nil {
		rt.internalError(w, "api: generate tls request key failed", err)
		return
	}
	subject := pkix.Name{Organization: org, OrganizationalUnit: unit}
	if len(sans[0]) <= maxTLSSubjectField {
		subject.CommonName = sans[0]
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: subject, DNSNames: sans}, key)
	if err != nil {
		rt.internalError(w, "api: create tls request csr failed", err)
		return
	}
	req.CSRPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}))

	ctx := r.Context()
	if err := rt.domainTLSCertSecrets.SetValue(ctx, req.SecretRef, store.DomainTLSCertPrivateKeyEnvKey, keyPEM); err != nil {
		rt.eraseTLSLibrarySecrets(ctx, req.ID, req.SecretRef)
		rt.logger.Error("api: save tls request key failed", slog.String("error", err.Error()), slog.String("request_id", req.ID))
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertSaveKey, "saving the private key failed, nothing changed")
		return
	}
	if err := s.CreateTLSLibraryRequest(ctx, req); err != nil {
		if !rt.eraseTLSLibrarySecrets(ctx, req.ID, req.SecretRef) {
			rt.logger.Warn("api: a tls request key is left without a request", slog.String("request_id", req.ID), slog.String("secret_ref", req.SecretRef))
		}
		rt.internalError(w, "api: save tls request failed", err)
		return
	}
	writeJSON(w, http.StatusCreated, toTLSLibraryRequestResource(req))
}

// handleListTLSLibraryRequests lists certificate signing requests, newest first.
func (rt *Router) handleListTLSLibraryRequests(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsLibraryRequests(w)
	if !ok {
		return
	}
	reqs, err := s.ListTLSLibraryRequests(r.Context())
	if err != nil {
		rt.internalError(w, "api: list tls requests failed", err)
		return
	}
	out := tlsLibraryRequestListResponse{Items: make([]tlsLibraryRequestResource, 0, len(reqs))}
	for _, req := range reqs {
		out.Items = append(out.Items, toTLSLibraryRequestResource(req))
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) loadTLSLibraryRequest(w http.ResponseWriter, r *http.Request, s tlsLibraryRequestStore) (store.TLSLibraryRequest, bool) {
	req, found, err := s.GetTLSLibraryRequest(r.Context(), r.PathValue("id"))
	if err != nil {
		rt.internalError(w, "api: get tls request failed", err)
		return req, false
	}
	if !found {
		writeError(w, http.StatusNotFound, "certificate request not found")
	}
	return req, found
}

// handleGetTLSLibraryRequest returns one certificate signing request with its CSR.
func (rt *Router) handleGetTLSLibraryRequest(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsLibraryRequests(w)
	if !ok {
		return
	}
	if req, ok := rt.loadTLSLibraryRequest(w, r, s); ok {
		writeJSON(w, http.StatusOK, toTLSLibraryRequestResource(req))
	}
}

// handleGetTLSLibraryRequestCSR downloads the PEM signing request to send to the CA.
func (rt *Router) handleGetTLSLibraryRequestCSR(w http.ResponseWriter, r *http.Request) {
	s, ok := rt.tlsLibraryRequests(w)
	if !ok {
		return
	}
	req, ok := rt.loadTLSLibraryRequest(w, r, s)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(req.CSRPEM))
}

// handleCompleteTLSLibraryRequest takes the signed certificate and adds it to the library with the key kept on this server.
func (rt *Router) handleCompleteTLSLibraryRequest(w http.ResponseWriter, r *http.Request) {
	rt.auditedTLSRequest(auditActionTLSRequestComplete, rt.completeTLSLibraryRequest)(w, r)
}

func (rt *Router) completeTLSLibraryRequest(w http.ResponseWriter, r *http.Request, info *store.TLSLibraryRequest) {
	s, ok := rt.tlsLibraryRequests(w)
	if !ok {
		return
	}
	keys, ok := rt.domainTLSCertSecrets.(tlsLibraryKeyReader)
	if !ok {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSCertNoMasterKey, msgTLSCertNoMasterKey)
		return
	}
	var body tlsLibraryRequestComplete
	if refuseOversizedTLSUpload(w, r) || !decodeReqLimit(w, r, &body, maxTLSLibraryBody) {
		return
	}
	if strings.TrimSpace(body.Cert) == "" {
		writeError(w, http.StatusBadRequest, "cert is required")
		return
	}
	ctx := r.Context()
	tlsLibraryMu.Lock()
	defer tlsLibraryMu.Unlock()
	req, ok := rt.loadTLSLibraryRequest(w, r, s)
	if !ok {
		return
	}
	*info = req
	if req.Status != store.TLSLibraryRequestPending {
		writeCodedError(w, http.StatusConflict, errCodeTLSRequestClosed, "this request is already "+req.Status)
		return
	}
	keyPEM, err := keys.Resolve(ctx, req.SecretRef, store.DomainTLSCertPrivateKeyEnvKey)
	if err != nil {
		rt.internalError(w, "api: read tls request key failed", err)
		return
	}
	v, resp, err := rt.checkTLSLibraryUpload(ctx, s, tlsLibraryUploadRequest{Cert: body.Cert, Chain: body.Chain, Key: keyPEM}, "")
	if err != nil {
		rt.internalError(w, "api: check tls request cert failed", err)
		return
	}
	if !v.OK() {
		resp.Error, resp.Code = "the certificate cannot be used: "+strings.Join(v.Report.Errors, "; "), errCodeTLSLibraryInvalid
		writeJSON(w, http.StatusBadRequest, resp)
		return
	}
	if !tlsRequestKeyMatches(req.CSRPEM, v.Leaf.PublicKey) {
		writeCodedError(w, http.StatusBadRequest, errCodeTLSLibraryInvalid, "the certificate was not issued for this request's CSR")
		return
	}
	parts := strings.Split(req.SecretRef, "/")
	if len(parts) != 3 {
		rt.internalError(w, "api: tls request secret reference is malformed", errors.New("unexpected secret reference"))
		return
	}
	// Only the chain is written: the key stays where it was generated.
	if err := rt.domainTLSCertSecrets.SetValue(ctx, req.SecretRef, store.DomainTLSCertCertificateEnvKey, v.ChainPEM); err != nil {
		rt.logger.Error("api: save tls request chain failed", slog.String("error", err.Error()), slog.String("request_id", req.ID))
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertSaveCert, "saving the certificate failed, the request is still pending")
		return
	}
	now := time.Now().UTC()
	_, _, actor, _ := rt.currentActor(r)
	cert := store.TLSLibraryCert{ID: parts[1], Name: req.Name, CreatedAt: now, CreatedBy: actor}
	ver := store.TLSLibraryVersion{Version: 1, SANs: v.Report.SANs, Issuer: v.Report.Issuer, NotBefore: v.Leaf.NotBefore,
		NotAfter: v.Leaf.NotAfter, Fingerprint: v.Report.Fingerprint, CreatedAt: now, SecretRef: req.SecretRef}
	if err := s.CompleteTLSLibraryRequest(ctx, req.ID, cert, ver); err != nil {
		rt.logger.Error("api: complete tls request failed", slog.String("error", err.Error()), slog.String("request_id", req.ID))
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertSaveRow, "recording the certificate failed, the request is still pending")
		return
	}
	info.CompletedCertID = cert.ID
	rt.nudgeReconciler()
	c, _, err := s.GetTLSLibraryCert(ctx, cert.ID)
	if err != nil {
		rt.internalError(w, "api: get tls library cert failed", err)
		return
	}
	served, err := rt.tlsLibraryServed(ctx, s)
	if err != nil {
		rt.logger.Warn("api: tls library coverage failed", slog.String("error", err.Error()))
	}
	writeJSON(w, http.StatusCreated, toTLSLibraryCertResource(c, served[c.ID]))
}

func tlsRequestKeyMatches(csrPEM string, pub crypto.PublicKey) bool {
	block, _ := pem.Decode([]byte(csrPEM))
	if block == nil {
		return false
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return false
	}
	want, ok := csr.PublicKey.(interface{ Equal(crypto.PublicKey) bool })
	return ok && want.Equal(pub)
}

// handleCancelTLSLibraryRequest cancels a pending request and erases its private key.
func (rt *Router) handleCancelTLSLibraryRequest(w http.ResponseWriter, r *http.Request) {
	rt.auditedTLSRequest(auditActionTLSRequestCancel, rt.cancelTLSLibraryRequest)(w, r)
}

func (rt *Router) cancelTLSLibraryRequest(w http.ResponseWriter, r *http.Request, info *store.TLSLibraryRequest) {
	s, ok := rt.tlsLibraryRequests(w)
	if !ok {
		return
	}
	if rt.domainTLSCertSecrets == nil {
		writeCodedError(w, http.StatusNotImplemented, errCodeTLSCertNoMasterKey, msgTLSCertNoMasterKey)
		return
	}
	ctx := r.Context()
	tlsLibraryMu.Lock()
	defer tlsLibraryMu.Unlock()
	req, ok := rt.loadTLSLibraryRequest(w, r, s)
	if !ok {
		return
	}
	*info = req
	switch req.Status {
	case store.TLSLibraryRequestCompleted:
		writeCodedError(w, http.StatusConflict, errCodeTLSRequestClosed, "this request is completed: remove the certificate from the library instead")
		return
	case store.TLSLibraryRequestExpired:
		writeCodedError(w, http.StatusConflict, errCodeTLSRequestClosed, "this request is already expired: delete it instead")
		return
	case store.TLSLibraryRequestCancelled:
		// Falls through to the erase, so a failed one can be retried.
	default:
		// The row changes first, so only a request that is no longer pending loses its key.
		if err := s.CancelTLSLibraryRequest(ctx, req.ID); err != nil {
			rt.internalError(w, "api: cancel tls request failed", err)
			return
		}
	}
	if !rt.eraseTLSLibrarySecrets(ctx, req.ID, req.SecretRef) {
		writeCodedError(w, http.StatusInternalServerError, errCodeTLSCertDeleteStoredKey, "the request is cancelled but the stored key could not be erased: send the cancel again")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func toTLSLibraryRequestResource(r store.TLSLibraryRequest) tlsLibraryRequestResource {
	return tlsLibraryRequestResource{ID: r.ID, Name: r.Name, SANs: r.SANs, KeyAlgorithm: r.KeyAlgorithm, Status: r.Status,
		CSRPEM: r.CSRPEM, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339), CompletedCertID: r.CompletedCertID}
}
