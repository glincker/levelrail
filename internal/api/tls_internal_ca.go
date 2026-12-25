package api

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// internalCARootKey is where Caddy's pki app stores the local CA root in cert storage.
const internalCARootKey = "pki/authorities/local/root.crt"

// certStorageReader is read from storage, not Caddy's admin API, which would create the CA on request.
type certStorageReader interface {
	GetCertStorageValue(ctx context.Context, key string) (*store.CertStorageValue, error)
}

type internalCAResponse struct {
	PEM         string    `json:"pem"`
	Fingerprint string    `json:"fingerprint_sha256"`
	Subject     string    `json:"subject"`
	NotAfter    time.Time `json:"not_after"`
	Hosts       []string  `json:"hosts"`
}

func (rt *Router) registerTLSInternalCARoutes(mux *http.ServeMux) {
	// ref: 76b716de48ca
	mux.HandleFunc("GET /api/v1/tls/internal-ca", rt.requireAbility(AbilityRead, rt.handleGetInternalCA))
	mux.HandleFunc("GET /api/v1/tls/internal-ca/file", rt.requireAbility(AbilityRead, rt.handleInternalCAFile))
	mux.HandleFunc("GET /api/v1/tls/internal-ca/link", rt.requireAbility(AbilityRead, rt.handleInternalCALink))
	mux.HandleFunc("GET /api/v1/hooks/internal-ca/{token}/{file}", rt.handleInternalCALinkFile)
}

var (
	errNoCertStorage = errors.New("certificate storage is not available on this server")
	errNoInternalCA  = errors.New("no internal certificate authority yet: it is created when the first internal name is served over HTTPS")
)

// readInternalCA returns the stored root certificate; the key beside it in storage is never read.
func (rt *Router) readInternalCA(ctx context.Context) (internalCAResponse, error) {
	reader, ok := rt.certs.(certStorageReader)
	if !ok {
		return internalCAResponse{}, errNoCertStorage
	}
	value, err := reader.GetCertStorageValue(ctx, internalCARootKey)
	if errors.Is(err, store.ErrCertStorageKeyNotFound) {
		return internalCAResponse{}, errNoInternalCA
	}
	if err != nil {
		return internalCAResponse{}, err
	}
	return parseInternalCA(value.Value)
}

// loadInternalCA is readInternalCA for signed-in routes: it writes the error answer itself.
func (rt *Router) loadInternalCA(w http.ResponseWriter, r *http.Request) (internalCAResponse, bool) {
	ca, err := rt.readInternalCA(r.Context())
	if errors.Is(err, errNoCertStorage) || errors.Is(err, errNoInternalCA) {
		writeError(w, http.StatusNotFound, err.Error())
		return ca, false
	}
	if err != nil {
		rt.internalError(w, "api: read internal CA failed", err)
		return ca, false
	}
	return ca, true
}

// handleGetInternalCA returns the public root certificate of the built-in authority for internal names.
func (rt *Router) handleGetInternalCA(w http.ResponseWriter, r *http.Request) {
	res, ok := rt.loadInternalCA(w, r)
	if !ok {
		return
	}
	certs, err := rt.certificateStatuses(r)
	if err != nil {
		rt.internalError(w, "api: list internal CA hosts failed", err)
		return
	}
	for _, c := range certs {
		if !isInternalIssuer(c.Issuer) {
			continue
		}
		if len(c.SANs) == 0 {
			res.Hosts = append(res.Hosts, c.Domain)
		}
		res.Hosts = append(res.Hosts, c.SANs...)
	}
	slices.Sort(res.Hosts)
	res.Hosts = slices.Compact(res.Hosts)
	writeJSON(w, http.StatusOK, res)
}

// parseInternalCA re-encodes only the certificate block, so nothing else stored beside it can leak.
func parseInternalCA(raw []byte) (internalCAResponse, error) {
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != "CERTIFICATE" {
		return internalCAResponse{}, errors.New("stored root is not a PEM certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return internalCAResponse{}, err
	}
	sum := sha256.Sum256(cert.Raw)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = strings.ToUpper(hex.EncodeToString([]byte{b}))
	}
	return internalCAResponse{
		PEM:         string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})),
		Fingerprint: strings.Join(parts, ":"),
		Subject:     cert.Subject.String(),
		NotAfter:    cert.NotAfter.UTC(),
		Hosts:       []string{},
	}, nil
}
