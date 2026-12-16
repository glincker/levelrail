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
}

// handleGetInternalCA returns the public root certificate of the built-in authority for internal names.
func (rt *Router) handleGetInternalCA(w http.ResponseWriter, r *http.Request) {
	reader, ok := rt.certs.(certStorageReader)
	if !ok {
		writeError(w, http.StatusNotFound, "certificate storage is not available on this server")
		return
	}
	value, err := reader.GetCertStorageValue(r.Context(), internalCARootKey)
	if errors.Is(err, store.ErrCertStorageKeyNotFound) {
		writeError(w, http.StatusNotFound, "no internal certificate authority yet: it is created when the first internal name is served over HTTPS")
		return
	}
	if err != nil {
		rt.internalError(w, "api: read internal CA failed", err)
		return
	}
	res, err := parseInternalCA(value.Value)
	if err != nil {
		rt.internalError(w, "api: parse internal CA failed", err)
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
