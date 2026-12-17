package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

// maxTLSTrustBody caps one upload; a root CA certificate is a few KB.
const maxTLSTrustBody = 256 << 10

// trustApplyMu keeps list, pool swap and bundle write in one order when two changes race.
var trustApplyMu sync.Mutex

// trustAnchorStore is reached by type assertion so the Store interface does not grow.
type trustAnchorStore interface {
	SaveTrustAnchor(ctx context.Context, a store.TrustAnchor) error
	ListTrustAnchors(ctx context.Context) ([]store.TrustAnchor, error)
	DeleteTrustAnchor(ctx context.Context, id string) (bool, error)
}

type tlsTrustAnchor struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Fingerprint string    `json:"fingerprint"`
	Subject     string    `json:"subject"`
	NotAfter    time.Time `json:"not_after"`
	CreatedAt   time.Time `json:"created_at"`
	CreatedBy   string    `json:"created_by"`
	PEM         string    `json:"pem"`
}

type tlsTrustListResponse struct {
	Anchors    []tlsTrustAnchor `json:"anchors"`
	Generation uint64           `json:"generation"`
	BundlePath string           `json:"bundle_path,omitempty"`
}

type addTLSTrustRequest struct {
	Name   string `json:"name"`
	PEM    string `json:"pem"`
	DryRun bool   `json:"dry_run"`
}

type addTLSTrustResponse struct {
	Anchor   tlsTrustAnchor `json:"anchor"`
	DryRun   bool           `json:"dry_run"`
	Warnings []string       `json:"warnings"`
}

func (rt *Router) trustAnchors() trustAnchorStore {
	// ref: ac626eeda5d2
	st, _ := rt.apps.(trustAnchorStore)
	return st
}

func (rt *Router) trustBundlePath() string {
	if rt.dataDir == "" {
		return ""
	}
	return filepath.Join(rt.dataDir, "trust", "ca-bundle.pem")
}

func toTLSTrustAnchor(a store.TrustAnchor) tlsTrustAnchor {
	return tlsTrustAnchor{ID: a.ID, Name: a.Name, Fingerprint: a.Fingerprint, Subject: a.Subject,
		NotAfter: a.NotAfter, CreatedAt: a.CreatedAt, CreatedBy: a.CreatedBy, PEM: a.PEM}
}

// LoadTrustAnchors applies the stored anchors at boot and gates build injection on the live setting.
func (rt *Router) LoadTrustAnchors(ctx context.Context) error {
	netguard.DefaultTrust.SetBuildGate(func() bool {
		return rt.runtimeSettings.Bool(context.Background(), runtimesettings.KeyTLSTrustInjectIntoBuilds)
	})
	return rt.applyTrustAnchors(ctx)
}

// applyTrustAnchors swaps the process pool and rewrites the bundle file from the store.
func (rt *Router) applyTrustAnchors(ctx context.Context) error {
	trustApplyMu.Lock()
	defer trustApplyMu.Unlock()
	st := rt.trustAnchors()
	if st == nil {
		return nil
	}
	list, err := st.ListTrustAnchors(ctx)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, a := range list {
		b.WriteString(strings.TrimSpace(a.PEM))
		b.WriteByte('\n')
	}
	if _, err := netguard.DefaultTrust.Set([]byte(b.String())); err != nil {
		return err
	}
	if p := rt.trustBundlePath(); p != "" {
		return netguard.DefaultTrust.WriteBundle(p)
	}
	return nil
}

// AgentTrustBundle is the anchors PEM pushed to agents, or nil when pushing is off.
func (rt *Router) AgentTrustBundle(ctx context.Context) []byte {
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyTLSTrustPushToAgents) {
		return nil
	}
	return netguard.DefaultTrust.PEM()
}

// handleListTLSTrust lists the root CA certificates trusted beyond the system roots.
func (rt *Router) handleListTLSTrust(w http.ResponseWriter, r *http.Request) {
	st := rt.trustAnchors()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "trust anchors are not available on this store")
		return
	}
	list, err := st.ListTrustAnchors(r.Context())
	if err != nil {
		rt.internalError(w, "api: list trust anchors failed", err)
		return
	}
	out := tlsTrustListResponse{Anchors: make([]tlsTrustAnchor, 0, len(list)), Generation: netguard.DefaultTrust.Generation()}
	for _, a := range list {
		out.Anchors = append(out.Anchors, toTLSTrustAnchor(a))
	}
	if len(list) > 0 {
		out.BundlePath = rt.trustBundlePath()
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAddTLSTrust validates one CA certificate and trusts it, or only reports it on dry_run.
func (rt *Router) handleAddTLSTrust(w http.ResponseWriter, r *http.Request) {
	st := rt.trustAnchors()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "trust anchors are not available on this store")
		return
	}
	var req addTLSTrustRequest
	if !decodeReqLimit(w, r, &req, maxTLSTrustBody) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	certs, err := netguard.ParseCACerts([]byte(req.PEM))
	switch {
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case len(certs) != 1:
		writeError(w, http.StatusBadRequest, "send one CA certificate per trust anchor")
		return
	}
	c := certs[0]
	now := time.Now().UTC()
	if msg := trustAnchorProblem(c, now); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	sum := sha256.Sum256(c.Raw)
	if req.Name == "" {
		req.Name = c.Subject.CommonName
	}
	if req.Name == "" || len(req.Name) > 200 || strings.IndexFunc(req.Name, unicode.IsControl) >= 0 {
		writeError(w, http.StatusBadRequest, "name is required, at most 200 characters, with no control characters")
		return
	}
	warnings := []string{}
	if len(c.PermittedDNSDomains) == 0 {
		warnings = append(warnings, "this CA has no name constraints, so it can sign any name")
	}
	idBytes := make([]byte, 8)
	if _, err := rand.Read(idBytes); err != nil {
		rt.internalError(w, "api: trust anchor id failed", err)
		return
	}
	a := store.TrustAnchor{ID: "ta_" + hex.EncodeToString(idBytes), Name: req.Name,
		PEM: string(netguard.EncodeCerts(certs)), Fingerprint: hex.EncodeToString(sum[:]),
		Subject: c.Subject.String(), NotAfter: c.NotAfter.UTC(), CreatedAt: now, CreatedBy: rt.accessActor(r).name}
	if req.DryRun {
		writeJSON(w, http.StatusOK, addTLSTrustResponse{Anchor: toTLSTrustAnchor(a), DryRun: true, Warnings: warnings})
		return
	}
	if err := st.SaveTrustAnchor(r.Context(), a); err != nil {
		if errors.Is(err, store.ErrTrustAnchorExists) {
			writeError(w, http.StatusConflict, "this CA certificate is already trusted")
			return
		}
		rt.internalError(w, "api: save trust anchor failed", err)
		return
	}
	rt.auditTrust(r, "tls.trust.added", a)
	if err := rt.applyTrustAnchors(r.Context()); err != nil {
		rt.logger.Error("api: apply trust anchors failed", slog.String("error", err.Error()))
	}
	writeJSON(w, http.StatusCreated, addTLSTrustResponse{Anchor: toTLSTrustAnchor(a), Warnings: warnings})
}

// handleDeleteTLSTrust stops trusting one root CA certificate.
func (rt *Router) handleDeleteTLSTrust(w http.ResponseWriter, r *http.Request) {
	st := rt.trustAnchors()
	if st == nil {
		writeError(w, http.StatusNotImplemented, "trust anchors are not available on this store")
		return
	}
	id := r.PathValue("id")
	found, err := st.DeleteTrustAnchor(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: delete trust anchor failed", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "trust anchor not found")
		return
	}
	rt.auditTrust(r, "tls.trust.removed", store.TrustAnchor{ID: id})
	if err := rt.applyTrustAnchors(r.Context()); err != nil {
		// Fail closed: a removed CA must never stay trusted, so drop every anchor until the next good apply.
		_, _ = netguard.DefaultTrust.Set(nil)
		if p := rt.trustBundlePath(); p != "" {
			_ = netguard.DefaultTrust.WriteBundle(p)
		}
		rt.internalError(w, "api: reapply trust anchors after delete failed, all own root CAs dropped", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTLSTrustBundle serves the trusted root CA certificates as one PEM file.
func (rt *Router) handleTLSTrustBundle(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/x-pem-file")
	w.Header().Set("Content-Disposition", `attachment; filename="ca-bundle.pem"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(netguard.DefaultTrust.PEM())
}

// doctorCheckDockerRegistryTrust explains that image pulls use the Docker daemon's own trust; it changes nothing.
func (rt *Router) doctorCheckDockerRegistryTrust(context.Context) doctorCheckResource {
	const code, name = "docker_registry_trust", "Own root CAs for image pulls"
	n := netguard.DefaultTrust.Count()
	if n == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "no own root CA is trusted, so image pulls use the system roots"}
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK,
		Message:  "builds, git and health checks trust your own root CAs, but the Docker daemon does not read them: for a private registry copy the CA to /etc/docker/certs.d/<registry host:port>/ca.crt on every node",
		Evidence: "GET /api/v1/tls/trust/bundle.pem"}
}

// trustAnchorProblem refuses a CA that is not yet valid, expired or has a weak key.
func trustAnchorProblem(c *x509.Certificate, now time.Time) string {
	switch {
	case now.Before(c.NotBefore):
		return "the CA certificate is not valid before " + c.NotBefore.UTC().Format(time.RFC3339)
	case now.After(c.NotAfter):
		return "the CA certificate expired on " + c.NotAfter.UTC().Format(time.RFC3339)
	}
	switch k := c.PublicKey.(type) {
	case *rsa.PublicKey:
		if k.N.BitLen() < 2048 {
			return "the CA key is weaker than RSA 2048"
		}
	case *ecdsa.PublicKey:
		if k.Curve.Params().BitSize < 256 {
			return "the CA key is weaker than EC 256"
		}
	}
	return ""
}

// auditTrust records the fingerprint next to the middleware entry, which only holds the path.
func (rt *Router) auditTrust(r *http.Request, action string, a store.TrustAnchor) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	raw, _ := json.Marshal(map[string]string{"id": a.ID, "name": a.Name, "fingerprint": a.Fingerprint})
	actor := rt.accessActor(r)
	entry := store.AuditEntry{ID: id, ActorType: actor.kind, ActorID: actor.id, ActorName: actor.name, Ability: AbilityRoot,
		Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: action, Detail: string(raw)}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil {
		rt.logger.Warn("api: save trust audit entry failed", slog.String("action", action))
	}
}
