package ingress

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// internalRootCertKey is where Caddy stores the internal CA's public root.
// Its private key lives under a different key, which nothing here reads.
const internalRootCertKey = "pki/authorities/local/root.crt"

// ErrNoInternalRoot means the internal CA has not been created yet.
var ErrNoInternalRoot = errors.New("ingress: the internal certificate authority has not been created yet")

// RootCAReader is the one cert storage read the root export needs.
type RootCAReader interface {
	GetCertStorageValue(ctx context.Context, key string) (*store.CertStorageValue, error)
}

// InternalRootCA is the public half of this instance's own certificate authority.
type InternalRootCA struct {
	PEM         []byte
	Certificate *x509.Certificate
	Subject     string
	NotAfter    time.Time
	// Fingerprint is the SHA-256 of the DER certificate, colon separated.
	Fingerprint string
}

// LoadInternalRootCA reads the internal CA root certificate. The returned PEM
// is re-encoded from the parsed certificate, so no other stored block can leak.
func LoadInternalRootCA(ctx context.Context, r RootCAReader) (InternalRootCA, error) {
	// ref: 4798b7b23d5e
	v, err := r.GetCertStorageValue(ctx, internalRootCertKey)
	if errors.Is(err, store.ErrCertStorageKeyNotFound) {
		return InternalRootCA{}, ErrNoInternalRoot
	}
	if err != nil {
		return InternalRootCA{}, fmt.Errorf("ingress: load internal root certificate: %w", err)
	}
	block, _ := pem.Decode(v.Value)
	if block == nil || block.Type != "CERTIFICATE" {
		return InternalRootCA{}, errors.New("ingress: stored internal root is not a PEM certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return InternalRootCA{}, fmt.Errorf("ingress: parse internal root certificate: %w", err)
	}
	if !cert.IsCA {
		return InternalRootCA{}, errors.New("ingress: stored internal root is not a certificate authority")
	}
	sum := sha256.Sum256(cert.Raw)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return InternalRootCA{
		PEM:         pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}),
		Certificate: cert,
		Subject:     cert.Subject.CommonName,
		NotAfter:    cert.NotAfter,
		Fingerprint: strings.Join(parts, ":"),
	}, nil
}
