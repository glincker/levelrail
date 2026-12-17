package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Export formats. PKCS#12 and Java keystores need an encoder this build does
// not carry, so they are refused with a clear code instead of faked.
const (
	tlsExportPEMBundle = "pem-bundle"
	tlsExportPFX       = "pfx"
	tlsExportJKS       = "jks"
	tlsExportK8sSecret = "k8s-secret"

	tlsExportSourceLibrary = "library"
	tlsExportSourceDomain  = "domain"
	tlsExportSourceACME    = "acme"

	auditActionTLSExport = "tls_export"

	errCodeTLSExportKeyNeeded = "tls_export_key_required"
	errCodeTLSExportPassword  = "tls_export_password_invalid"
	errCodeTLSExportConfirm   = "tls_export_confirm_required"
	errCodeTLSExportRateLimit = "tls_export_rate_limited"
	errCodeTLSExportNoSource  = "tls_export_source_not_found"
	errCodeTLSExportInvalid   = "tls_export_invalid"

	maxTLSExportBody = 16 << 10
)

var (
	k8sNameRe      = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$`)
	k8sNamespaceRe = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	fileSafeRe     = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
)

type tlsExportSource struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Version int    `json:"version"`
	App     string `json:"app"`
	Host    string `json:"host"`
}

type tlsExportRequest struct {
	Source            tlsExportSource `json:"source"`
	Format            string          `json:"format"`
	IncludeKey        bool            `json:"include_key"`
	ConfirmPrivateKey bool            `json:"confirm_private_key"`
	Name              string          `json:"name"`
	Namespace         string          `json:"namespace"`
	// Password protects pfx and jks files; it is input only and never stored, logged or audited.
	Password string `json:"password"`
	// Legacy switches pfx and jks to RC2 based encryption for Java 8 and old appliances.
	Legacy bool `json:"legacy"`
}

const minTLSExportPasswordLen = 8

// tlsExportError carries the status and code a failed export answers with.
type tlsExportError struct {
	status    int
	code, msg string
	cause     error
}

func (e *tlsExportError) Error() string { return e.msg }

// tlsExportMaterial is what a source yields: the chain always, the key only on request.
type tlsExportMaterial struct {
	chainPEM, keyPEM string
	label, ref       string
	version          int
}

var (
	tlsExportLimitersMu sync.Mutex
	tlsExportLimiters   = map[*Router]*apiRateLimiter{}
)

// tlsExportLimiter reads its capacity from the runtime setting on every call.
func (rt *Router) tlsExportLimiter() *apiRateLimiter {
	// ref: fa43341f7f00
	tlsExportLimitersMu.Lock()
	defer tlsExportLimitersMu.Unlock()
	l, ok := tlsExportLimiters[rt]
	if !ok {
		l = newAPIRateLimiter(0)
		l.source = func() int {
			if rt.runtimeSettings == nil {
				return 0
			}
			return rt.runtimeSettings.Int(context.Background(), runtimesettings.KeyTLSExportKeyPerMinute)
		}
		tlsExportLimiters[rt] = l
	}
	return l
}

func (rt *Router) registerTLSExportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/tls/export", rt.requireAbility(AbilityRoot, rt.handleTLSExport))
}

// handleTLSExport streams one certificate as a file in the format the target system needs.
func (rt *Router) handleTLSExport(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[tlsExportRequest](w, r, maxTLSExportBody)
	if !ok {
		return
	}
	req.Format = strings.ToLower(strings.TrimSpace(req.Format))
	refuse := func(status int, code, msg string) {
		_ = rt.auditTLSExport(r, req, tlsExportMaterial{}, "refused:"+code)
		writeCodedError(w, status, code, msg)
	}
	switch req.Format {
	case tlsExportPEMBundle, tlsExportK8sSecret:
	case tlsExportPFX, tlsExportJKS:
		if !req.IncludeKey {
			refuse(http.StatusBadRequest, errCodeTLSExportKeyNeeded, "pfx and jks files always carry the private key: set include_key and confirm_private_key")
			return
		}
		if len(req.Password) < minTLSExportPasswordLen {
			refuse(http.StatusBadRequest, errCodeTLSExportPassword, "the password must be at least "+strconv.Itoa(minTLSExportPasswordLen)+" characters")
			return
		}
	default:
		refuse(http.StatusBadRequest, errCodeTLSExportInvalid, "format must be pem-bundle, pfx, jks or k8s-secret")
		return
	}
	if req.IncludeKey && !req.ConfirmPrivateKey {
		refuse(http.StatusBadRequest, errCodeTLSExportConfirm, "exporting the private key needs confirm_private_key=true")
		return
	}
	if req.Format == tlsExportK8sSecret {
		if err := normalizeK8sExport(&req); err != nil {
			refuse(http.StatusBadRequest, errCodeTLSExportInvalid, err.Error())
			return
		}
	}
	if req.IncludeKey {
		_, actorID, _, known := rt.currentActor(r)
		if !known || actorID == "" {
			refuse(http.StatusForbidden, errCodeTLSExportInvalid, "the caller could not be identified")
			return
		}
		if allowed, retry := rt.tlsExportLimiter().allow("export:" + actorID); !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			refuse(http.StatusTooManyRequests, errCodeTLSExportRateLimit, "too many private key exports, try again shortly")
			return
		}
	}
	if !rt.exportAppsAllowed(w, r, req) {
		return
	}

	mat, err := rt.loadTLSExportMaterial(r.Context(), req)
	if err != nil {
		var ee *tlsExportError
		if errors.As(err, &ee) {
			if ee.cause != nil {
				rt.logger.Error("api: tls export failed", slog.String("error", ee.cause.Error()))
			}
			refuse(ee.status, ee.code, ee.msg)
			return
		}
		rt.internalError(w, "api: tls export failed", err)
		return
	}
	body, ctype, filename, err := buildTLSExport(req, mat)
	if err != nil {
		rt.internalError(w, "api: build tls export failed", err)
		return
	}
	// The row is written before any byte leaves, so a key never goes out unrecorded.
	if err := rt.auditTLSExport(r, req, mat, "ok"); err != nil {
		rt.internalError(w, "api: tls export audit failed", err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// exportAppsAllowed applies per-app deny policies and environment scoping to the apps that own the
// exported host; a denied or hidden app answers 404 like the per-app routes do.
func (rt *Router) exportAppsAllowed(w http.ResponseWriter, r *http.Request, req tlsExportRequest) bool {
	var apps []string
	switch req.Source.Kind {
	case tlsExportSourceDomain:
		apps = []string{strings.TrimSpace(req.Source.App)}
	case tlsExportSourceACME:
		owners, err := rt.domainOwners(r.Context())
		if err != nil {
			rt.internalError(w, "api: tls export owners failed", err)
			return false
		}
		apps = owners[strings.ToLower(strings.TrimSpace(req.Source.Host))]
	}
	if len(apps) == 0 {
		return true
	}
	ptype, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: tls export resolve caller failed", err)
		return false
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(r.Context(), ptype, pid)
	if err != nil {
		rt.internalError(w, "api: tls export policy lookup failed", err)
		return false
	}
	for _, app := range apps {
		allowed, hidden, err := rt.authorizeResourceInEnvironment(r.Context(), ptype, pid, abilities, policies, AbilityRoot, resourcePrefixApp+app)
		if err != nil {
			rt.internalError(w, "api: tls export authorize failed", err)
			return false
		}
		if !allowed || hidden {
			_ = rt.auditTLSExport(r, req, tlsExportMaterial{}, "refused:app_access")
			writeCodedError(w, http.StatusNotFound, errCodeTLSExportNoSource, "certificate not found")
			return false
		}
	}
	return true
}

func normalizeK8sExport(req *tlsExportRequest) error {
	req.Namespace = strings.TrimSpace(req.Namespace)
	if req.Namespace == "" {
		req.Namespace = "default"
	}
	if !k8sNamespaceRe.MatchString(req.Namespace) {
		return errors.New("namespace must be a Kubernetes label: lowercase letters, digits and dashes")
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		base := req.Source.Host
		if base == "" {
			base = req.Source.ID
		}
		req.Name = strings.Trim(strings.ReplaceAll(fileSafeRe.ReplaceAllString(strings.ToLower(base), "-"), "_", "-"), "-.") + "-tls"
	}
	if !k8sNameRe.MatchString(req.Name) {
		return errors.New("name must be a Kubernetes name: lowercase letters, digits, dashes and dots")
	}
	return nil
}

func (rt *Router) loadTLSExportMaterial(ctx context.Context, req tlsExportRequest) (tlsExportMaterial, error) {
	var m tlsExportMaterial
	var err error
	switch req.Source.Kind {
	case tlsExportSourceLibrary:
		m, err = rt.exportFromLibrary(ctx, req)
	case tlsExportSourceDomain:
		m, err = rt.exportFromDomain(ctx, req)
	case tlsExportSourceACME:
		m, err = rt.exportFromACME(ctx, req)
	default:
		return m, &tlsExportError{status: http.StatusBadRequest, code: errCodeTLSExportInvalid, msg: "source.kind must be library, domain or acme"}
	}
	if err != nil {
		return m, err
	}
	if block, _ := pem.Decode([]byte(m.chainPEM)); block == nil || block.Type != "CERTIFICATE" {
		return m, &tlsExportError{status: http.StatusInternalServerError, code: errCodeTLSExportInvalid, msg: "the stored certificate is not valid PEM"}
	}
	if req.IncludeKey {
		if block, _ := pem.Decode([]byte(m.keyPEM)); block == nil {
			return m, &tlsExportError{status: http.StatusNotFound, code: errCodeTLSExportNoSource, msg: "no private key is stored for this certificate"}
		}
	}
	return m, nil
}

func notFoundExport(msg string) error {
	return &tlsExportError{status: http.StatusNotFound, code: errCodeTLSExportNoSource, msg: msg}
}

func (rt *Router) exportResolver() (secretResolver, error) {
	if rt.domainTLSCertSecrets == nil {
		return nil, &tlsExportError{status: http.StatusNotImplemented, code: errCodeTLSCertNoMasterKey, msg: msgTLSCertNoMasterKey}
	}
	res, ok := rt.domainTLSCertSecrets.(secretResolver)
	if !ok {
		return nil, &tlsExportError{status: http.StatusNotImplemented, code: errCodeTLSCertNoMasterKey, msg: msgTLSCertNoMasterKey}
	}
	return res, nil
}

func (rt *Router) resolveExportPair(ctx context.Context, res secretResolver, svc string, wantKey bool) (chain, key string, err error) {
	chain, err = res.Resolve(ctx, svc, store.DomainTLSCertCertificateEnvKey)
	if err != nil || chain == "" {
		return "", "", &tlsExportError{status: http.StatusNotFound, code: errCodeTLSExportNoSource, msg: "the certificate could not be read", cause: err}
	}
	if wantKey {
		key, err = res.Resolve(ctx, svc, store.DomainTLSCertPrivateKeyEnvKey)
		if err != nil {
			return "", "", &tlsExportError{status: http.StatusNotFound, code: errCodeTLSExportNoSource, msg: "the private key could not be read", cause: err}
		}
	}
	return chain, key, nil
}

func (rt *Router) exportFromLibrary(ctx context.Context, req tlsExportRequest) (tlsExportMaterial, error) {
	var m tlsExportMaterial
	s, ok := rt.domainTLSCert.(tlsLibraryStore)
	if !ok {
		return m, &tlsExportError{status: http.StatusNotImplemented, code: errCodeTLSLibraryUnavailable, msg: "this store does not support the own certificates library"}
	}
	res, err := rt.exportResolver()
	if err != nil {
		return m, err
	}
	c, found, err := s.GetTLSLibraryCert(ctx, req.Source.ID)
	if err != nil {
		return m, err
	}
	if !found {
		return m, notFoundExport("certificate not found")
	}
	ref, version := c.Active.SecretRef, c.ActiveVersion
	if v := req.Source.Version; v > 0 && v != c.ActiveVersion {
		versions, err := s.ListTLSLibraryVersions(ctx, c.ID)
		if err != nil {
			return m, err
		}
		i := slices.IndexFunc(versions, func(x store.TLSLibraryVersion) bool { return x.Version == v })
		if i < 0 {
			return m, notFoundExport("that certificate version is not kept")
		}
		ref, version = versions[i].SecretRef, v
	}
	m.chainPEM, m.keyPEM, err = rt.resolveExportPair(ctx, res, ref, req.IncludeKey)
	m.label, m.ref, m.version = c.Name, c.ID, version
	return m, err
}

func (rt *Router) exportFromDomain(ctx context.Context, req tlsExportRequest) (tlsExportMaterial, error) {
	var m tlsExportMaterial
	host := strings.ToLower(strings.TrimSpace(req.Source.Host))
	app := strings.TrimSpace(req.Source.App)
	if host == "" || app == "" {
		return m, &tlsExportError{status: http.StatusBadRequest, code: errCodeTLSExportInvalid, msg: "source.app and source.host are required"}
	}
	owners, err := rt.domainOwners(ctx)
	if err != nil {
		return m, err
	}
	if !slices.Contains(owners[host], app) {
		return m, notFoundExport("that app does not own this domain")
	}
	if rt.domainTLSCert == nil {
		return m, notFoundExport("this domain has no custom certificate")
	}
	if _, found, err := rt.domainTLSCert.GetDomainTLSCert(ctx, host); err != nil {
		return m, err
	} else if !found {
		return m, notFoundExport("this domain has no custom certificate")
	}
	res, err := rt.exportResolver()
	if err != nil {
		return m, err
	}
	m.chainPEM, m.keyPEM, err = rt.resolveExportPair(ctx, res, store.DomainTLSCertSecretsKey(host), req.IncludeKey)
	m.label, m.ref = host, app+"/"+host
	return m, err
}

// exportFromACME reads the Caddy storage entries certmagic keeps per host.
func (rt *Router) exportFromACME(ctx context.Context, req tlsExportRequest) (tlsExportMaterial, error) {
	var m tlsExportMaterial
	host := strings.ToLower(strings.TrimSpace(req.Source.Host))
	if host == "" {
		return m, &tlsExportError{status: http.StatusBadRequest, code: errCodeTLSExportInvalid, msg: "source.host is required"}
	}
	keys, err := rt.certs.ListCertStorageKeys(ctx, "certificates", true)
	if err != nil {
		return m, err
	}
	slices.Sort(keys)
	site := strings.ReplaceAll(host, "*", "wildcard_")
	var crtKey string
	for _, k := range keys {
		if path.Ext(k) == ".crt" && path.Base(k) == site+".crt" {
			crtKey = k
			break
		}
	}
	if crtKey == "" {
		return m, notFoundExport("no automatic certificate is stored for this host")
	}
	crt, err := rt.certs.GetCertStorageValue(ctx, crtKey)
	if err != nil {
		return m, &tlsExportError{status: http.StatusNotFound, code: errCodeTLSExportNoSource, msg: "the certificate could not be read", cause: err}
	}
	m.chainPEM, m.label, m.ref = string(crt.Value), host, host
	if req.IncludeKey {
		k, err := rt.certs.GetCertStorageValue(ctx, strings.TrimSuffix(crtKey, ".crt")+".key")
		if err != nil {
			return m, &tlsExportError{status: http.StatusNotFound, code: errCodeTLSExportNoSource, msg: "the private key could not be read", cause: err}
		}
		m.keyPEM = string(k.Value)
	}
	return m, nil
}

type k8sSecretMeta struct {
	Name      string `yaml:"name"`
	Namespace string `yaml:"namespace"`
}

type k8sSecretDoc struct {
	APIVersion string            `yaml:"apiVersion"`
	Kind       string            `yaml:"kind"`
	Metadata   k8sSecretMeta     `yaml:"metadata"`
	Type       string            `yaml:"type"`
	Data       map[string]string `yaml:"data"`
}

func exportFileBase(m tlsExportMaterial) string {
	b := strings.Trim(fileSafeRe.ReplaceAllString(strings.ReplaceAll(m.label, "*", "wildcard"), "-"), "-.")
	if b == "" {
		b = "certificate"
	}
	return b
}

// buildTLSExport renders the file, its content type and its download name.
func buildTLSExport(req tlsExportRequest, m tlsExportMaterial) ([]byte, string, string, error) {
	base := exportFileBase(m)
	chain := strings.TrimSpace(m.chainPEM) + "\n"
	switch req.Format {
	case tlsExportPFX, tlsExportJKS:
		return buildTLSExportPKCS12(req, m, base)
	case tlsExportK8sSecret:
		data := map[string]string{"tls.crt": base64.StdEncoding.EncodeToString([]byte(chain))}
		note := "# Certificate only. Add tls.key before applying: a kubernetes.io/tls Secret needs both.\n"
		if req.IncludeKey {
			data["tls.key"] = base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(m.keyPEM) + "\n"))
			note = ""
		}
		out, err := yaml.Marshal(k8sSecretDoc{APIVersion: "v1", Kind: "Secret", Metadata: k8sSecretMeta{Name: req.Name, Namespace: req.Namespace}, Type: "kubernetes.io/tls", Data: data})
		return append([]byte(note), out...), "application/yaml", base + "-secret.yaml", err
	default:
		if !req.IncludeKey {
			return []byte(chain), "application/x-pem-file", base + "-fullchain.pem", nil
		}
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, f := range []struct{ name, body string }{{"fullchain.pem", chain}, {"privkey.pem", strings.TrimSpace(m.keyPEM) + "\n"}} {
			fw, err := zw.Create(f.name)
			if err != nil {
				return nil, "", "", err
			}
			if _, err := fw.Write([]byte(f.body)); err != nil {
				return nil, "", "", err
			}
		}
		if err := zw.Close(); err != nil {
			return nil, "", "", err
		}
		return buf.Bytes(), "application/zip", base + "-pem.zip", nil
	}
}

// auditTLSExport records format, source and outcome only, never any PEM.
func (rt *Router) auditTLSExport(r *http.Request, req tlsExportRequest, m tlsExportMaterial, outcome string) error {
	id, err := store.NewAuditEntryID()
	if err != nil {
		return err
	}
	fp := ""
	if block, _ := pem.Decode([]byte(m.chainPEM)); block != nil {
		if cert, perr := x509.ParseCertificate(block.Bytes); perr == nil {
			sum := sha256.Sum256(cert.Raw)
			fp = hex.EncodeToString(sum[:])
		}
	}
	actorType, actorID, actorName, _ := rt.currentActor(r)
	detail, _ := json.Marshal(map[string]string{
		"format": req.Format, "source": req.Source.Kind, "ref": m.ref, "version": strconv.Itoa(m.version),
		"include_key": strconv.FormatBool(req.IncludeKey), "fingerprint": fp, "outcome": outcome,
		"password_set": strconv.FormatBool(req.Password != ""), "legacy": strconv.FormatBool(req.Legacy),
	})
	entry := store.AuditEntry{
		ID: id, ActorType: actorType, ActorID: actorID, ActorName: actorName, Ability: AbilityRoot,
		Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: auditActionTLSExport, Detail: string(detail),
	}
	if !strings.HasPrefix(outcome, "ok") {
		entry.StatusCode = http.StatusForbidden
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: save tls export audit entry failed", slog.String("error", err.Error()))
		return err
	}
	return nil
}

// buildTLSExportPKCS12 encodes key, leaf and chain; a jks request is the same PKCS#12 file
// under .p12, which Java 9 and later read as a keystore.
func buildTLSExportPKCS12(req tlsExportRequest, m tlsExportMaterial, base string) ([]byte, string, string, error) {
	key, err := parseExportKey(m.keyPEM)
	if err != nil {
		return nil, "", "", err
	}
	var certs []*x509.Certificate
	rest := []byte(m.chainPEM)
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, "", "", err
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		return nil, "", "", errors.New("no certificate in the chain")
	}
	enc := pkcs12.Modern2023
	if req.Legacy {
		enc = pkcs12.LegacyRC2
	}
	out, err := enc.Encode(key, certs[0], certs[1:], req.Password)
	if err != nil {
		return nil, "", "", err
	}
	if req.Format == tlsExportJKS {
		return out, "application/x-pkcs12", base + ".p12", nil
	}
	return out, "application/x-pkcs12", base + ".pfx", nil
}

func parseExportKey(keyPEM string) (crypto.PrivateKey, error) {
	block, _ := pem.Decode([]byte(keyPEM))
	if block == nil {
		return nil, errors.New("no private key")
	}
	if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	if k, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	return x509.ParsePKCS1PrivateKey(block.Bytes)
}
