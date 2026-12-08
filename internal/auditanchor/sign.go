package auditanchor

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/edsig"
	"github.com/glincker/levelrail/internal/store"
)

// The signed bytes (format v1) are documented in docs/audit-log.md; key_id is
// unsigned and only selects the public key. Anchors without ed_sig stay valid.
const (
	messageDomain = edsig.AnchorDomain

	keySeedName  = "signing-key"
	keyInstallID = "install-id"
)

// Errors a verifier can branch on.
var (
	ErrUnsigned     = edsig.ErrUnsigned
	ErrKeyMismatch  = edsig.ErrKeyMismatch
	ErrBadSignature = edsig.ErrBadSignature
	ErrBadField     = edsig.ErrBadField
	// ErrKeyNotFound is what a KeyStore returns for a value it has never stored.
	ErrKeyNotFound = errors.New("auditanchor: key value not found")
)

// Signed is an anchor plus the Ed25519 signature block. The legacy checkpoint
// signature stays in sig; the new one is ed_sig so old readers keep working.
type Signed struct {
	store.AuditAnchor
	KeyID     string `json:"key_id,omitempty"`
	InstallID string `json:"install_id,omitempty"`
	EdSig     string `json:"ed_sig,omitempty"`
}

// KeyInfo is the public half an operator publishes. It holds no secret.
type KeyInfo struct {
	Algorithm   string `json:"algorithm"`
	KeyID       string `json:"key_id"`
	PublicKey   string `json:"public_key"`
	Fingerprint string `json:"fingerprint"`
	InstallID   string `json:"install_id"`
}

// KeyStore is encrypted storage for the signing seed and install id; it
// returns ErrKeyNotFound for a missing name. The caller owns the namespace.
type KeyStore interface {
	Resolve(ctx context.Context, name string) (string, error)
	SetValue(ctx context.Context, name, plaintext string) error
}

// Signer signs anchors with the installation key.
type Signer struct {
	priv      ed25519.PrivateKey
	pub       ed25519.PublicKey
	installID string
}

// NewSigner wraps a key and install id; tests and LoadOrCreateSigner use it.
func NewSigner(priv ed25519.PrivateKey, installID string) *Signer {
	// ref: e12b797249a9
	return &Signer{priv: priv, pub: priv.Public().(ed25519.PublicKey), installID: installID}
}

// LoadOrCreateSigner reads the key from the encrypted secrets store and mints
// it on first use. The seed is only ever stored wrapped, never logged or returned.
func LoadOrCreateSigner(ctx context.Context, ks KeyStore) (*Signer, error) {
	seed, err := ks.Resolve(ctx, keySeedName)
	switch {
	case err == nil:
	case errors.Is(err, ErrKeyNotFound):
		_, p, gerr := ed25519.GenerateKey(rand.Reader)
		if gerr != nil {
			return nil, fmt.Errorf("auditanchor: generate signing key: %w", gerr)
		}
		if serr := ks.SetValue(ctx, keySeedName, base64.StdEncoding.EncodeToString(p.Seed())); serr != nil {
			return nil, fmt.Errorf("auditanchor: store signing key: %w", serr)
		}
		// Read back so concurrent first boots converge on whichever key was stored last.
		if seed, err = ks.Resolve(ctx, keySeedName); err != nil {
			return nil, fmt.Errorf("auditanchor: reload signing key: %w", err)
		}
	default:
		return nil, fmt.Errorf("auditanchor: load signing key: %w", err)
	}
	raw, derr := base64.StdEncoding.DecodeString(seed)
	if derr != nil || len(raw) != ed25519.SeedSize {
		return nil, errors.New("auditanchor: stored signing key is malformed")
	}
	priv := ed25519.NewKeyFromSeed(raw)
	id, err := loadOrCreateInstallID(ctx, ks)
	if err != nil {
		return nil, err
	}
	return NewSigner(priv, id), nil
}

func loadOrCreateInstallID(ctx context.Context, ks KeyStore) (string, error) {
	id, err := ks.Resolve(ctx, keyInstallID)
	if err == nil {
		if !validInstallID(id) {
			return "", errors.New("auditanchor: stored install id is malformed")
		}
		return id, nil
	}
	if !errors.Is(err, ErrKeyNotFound) {
		return "", fmt.Errorf("auditanchor: load install id: %w", err)
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auditanchor: generate install id: %w", err)
	}
	id = hex.EncodeToString(buf)
	if err := ks.SetValue(ctx, keyInstallID, id); err != nil {
		return "", fmt.Errorf("auditanchor: store install id: %w", err)
	}
	stored, err := ks.Resolve(ctx, keyInstallID)
	if err != nil {
		return "", fmt.Errorf("auditanchor: reload install id: %w", err)
	}
	if !validInstallID(stored) {
		return "", errors.New("auditanchor: stored install id is malformed")
	}
	return stored, nil
}

// validInstallID is kept as a local name for the shared check.
func validInstallID(id string) bool { return edsig.ValidInstallID(id) }

// KeyIDOf is the short stable id of a public key.
func KeyIDOf(pub ed25519.PublicKey) string { return edsig.KeyIDOf(pub) }

// FingerprintOf is the full SHA-256 of the public key, hex encoded.
func FingerprintOf(pub ed25519.PublicKey) string { return edsig.FingerprintOf(pub) }

// Info returns the public half for the API, CLI and dashboard.
func (s *Signer) Info() KeyInfo {
	return KeyInfo{
		Algorithm: "ed25519", KeyID: KeyIDOf(s.pub), PublicKey: base64.StdEncoding.EncodeToString(s.pub),
		Fingerprint: FingerprintOf(s.pub), InstallID: s.installID,
	}
}

// Message builds the canonical bytes that are signed; see the format above.
func Message(installID string, seq int64, hash, at string) ([]byte, error) {
	if !validInstallID(installID) {
		return nil, ErrBadField
	}
	for _, f := range []string{hash, at} {
		if strings.ContainsAny(f, "\n\r") {
			return nil, ErrBadField
		}
	}
	return []byte(messageDomain + "\n" + installID + "\n" + strconv.FormatInt(seq, 10) + "\n" + hash + "\n" + at), nil
}

// Sign attaches the installation signature to an anchor.
func (s *Signer) Sign(a store.AuditAnchor) (Signed, error) {
	msg, err := Message(s.installID, a.Seq, a.Hash, a.At)
	if err != nil {
		return Signed{}, err
	}
	return Signed{
		AuditAnchor: a, KeyID: KeyIDOf(s.pub), InstallID: s.installID,
		EdSig: base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, msg)),
	}, nil
}

// Verify checks a signed anchor against a published public key. It needs no
// database and no secret, so an offline verifier can call it directly.
func Verify(pub ed25519.PublicKey, a Signed) error {
	if a.EdSig == "" {
		return ErrUnsigned
	}
	if len(pub) != ed25519.PublicKeySize {
		return ErrKeyMismatch
	}
	if a.KeyID != KeyIDOf(pub) {
		return ErrKeyMismatch
	}
	sig, err := base64.StdEncoding.DecodeString(a.EdSig)
	if err != nil {
		return ErrBadSignature
	}
	msg, err := Message(a.InstallID, a.Seq, a.Hash, a.At)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, msg, sig) {
		return ErrBadSignature
	}
	return nil
}

// record signs a when a signer is set, otherwise returns the legacy shape.
func record(s *Signer, a store.AuditAnchor) (Signed, error) {
	if s == nil {
		return Signed{AuditAnchor: a}, nil
	}
	return s.Sign(a)
}

// DomainMessage builds the domain separated signed bytes; see edsig.
func DomainMessage(domain, installID string, body []byte) ([]byte, error) {
	return edsig.DomainMessage(domain, installID, body)
}

// SignDomain signs body under its own domain so one installation key can serve
// several document kinds without a signature crossing from one to another.
func (s *Signer) SignDomain(domain string, body []byte) (keyID, installID, sig string, err error) {
	msg, err := DomainMessage(domain, s.installID, body)
	if err != nil {
		return "", "", "", err
	}
	return KeyIDOf(s.pub), s.installID, base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, msg)), nil
}

// VerifyDomain checks a SignDomain signature against a published public key.
func VerifyDomain(pub ed25519.PublicKey, domain, keyID, installID string, body []byte, sig string) error {
	return edsig.VerifyDomain(pub, domain, keyID, installID, body, sig)
}
