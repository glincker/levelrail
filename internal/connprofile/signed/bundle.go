// Package signed signs, seals and verifies connection profile bundles and node release records.
package signed

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/connprofile"
	"time"

	"github.com/glincker/levelrail/internal/edsig"
)

// Domain separates profile bundle signatures from every other signed document.
const Domain = "levelrail-connection-profile-v1"

// Format names the bundle file shape.
const Format = "connection-profiles"

// Errors a caller maps to a response.
var (
	ErrTooLarge      = errors.New("connprofile: bundle is larger than the allowed size")
	ErrBadBundle     = errors.New("connprofile: not a connection profile bundle")
	ErrUnsigned      = errors.New("connprofile: bundle is not signed")
	ErrUntrustedSign = errors.New("connprofile: the signer is not trusted")
)

// Signer is the installation key; auditanchor.Signer satisfies it.
type Signer interface {
	SignDomain(domain string, body []byte) (keyID, installID, sig string, err error)
}

// Payload is the signed body: profiles only, never status such as the holder.
type Payload struct {
	Version    int                   `json:"version"`
	ExportedAt string                `json:"exportedAt"`
	Profiles   []connprofile.Profile `json:"profiles"`
}

// Signed is a bundle file: the payload bytes plus the signature block.
type Signed struct {
	Format    string          `json:"format"`
	Payload   json.RawMessage `json:"payload"`
	KeyID     string          `json:"keyId"`
	InstallID string          `json:"installId"`
	PublicKey string          `json:"publicKey"`
	Sig       string          `json:"sig"`
}

// Build validates the profiles and signs them. publicKey is the base64 public
// half of the signing key, carried so a new instance can show and pin it.
func Build(s Signer, publicKey string, profiles []connprofile.Profile, now time.Time, maxBytes int) (Signed, error) {
	// ref: 881f3f10de22
	out := make([]connprofile.Profile, len(profiles))
	copy(out, profiles)
	for i := range out {
		if err := out[i].Validate(); err != nil {
			return Signed{}, fmt.Errorf("profile %q: %w", out[i].Name, err)
		}
	}
	body, err := json.Marshal(Payload{Version: 1, ExportedAt: now.UTC().Format(time.RFC3339), Profiles: out})
	if err != nil {
		return Signed{}, fmt.Errorf("connprofile: encode payload: %w", err)
	}
	keyID, installID, sig, err := s.SignDomain(Domain, body)
	if err != nil {
		return Signed{}, fmt.Errorf("connprofile: sign: %w", err)
	}
	b := Signed{Format: Format, Payload: body, KeyID: keyID, InstallID: installID, PublicKey: publicKey, Sig: sig}
	if enc, err := json.Marshal(b); err != nil || (maxBytes > 0 && len(enc) > maxBytes) {
		return Signed{}, ErrTooLarge
	}
	return b, nil
}

// Parse reads a bundle file under the size cap. It checks the shape only.
func Parse(data []byte, maxBytes int) (Signed, error) {
	if maxBytes > 0 && len(data) > maxBytes {
		return Signed{}, ErrTooLarge
	}
	var b Signed
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&b); err != nil || b.Format != Format || len(b.Payload) == 0 {
		return Signed{}, ErrBadBundle
	}
	if b.Sig == "" {
		return Signed{}, ErrUnsigned
	}
	return b, nil
}

// PublicKeyBytes decodes the carried public key and checks it matches the key id.
func (b Signed) PublicKeyBytes() (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(b.PublicKey)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, edsig.ErrKeyMismatch
	}
	pub := ed25519.PublicKey(raw)
	if edsig.KeyIDOf(pub) != b.KeyID {
		return nil, edsig.ErrKeyMismatch
	}
	return pub, nil
}

// Fingerprint is the full fingerprint of the carried public key, for display.
func (b Signed) Fingerprint() string {
	pub, err := b.PublicKeyBytes()
	if err != nil {
		return ""
	}
	return edsig.FingerprintOf(pub)
}

// Verify checks the signature against pub, which the caller got from a trusted
// source and not from the bundle. Compacting first makes a re-indented file verify.
func (b Signed) Verify(pub ed25519.PublicKey) error {
	var buf bytes.Buffer
	if err := json.Compact(&buf, b.Payload); err != nil {
		return ErrBadBundle
	}
	return edsig.VerifyDomain(pub, Domain, b.KeyID, b.InstallID, buf.Bytes(), b.Sig)
}

// Profiles decodes the payload and validates every profile again, since a
// signature proves origin and not that the signer was careful.
func (b Signed) Profiles() ([]connprofile.Profile, error) {
	var p Payload
	if err := json.Unmarshal(b.Payload, &p); err != nil || p.Version != 1 {
		return nil, ErrBadBundle
	}
	seen := map[string]bool{}
	for i := range p.Profiles {
		if err := p.Profiles[i].Validate(); err != nil {
			return nil, fmt.Errorf("profile %q: %w", p.Profiles[i].Name, err)
		}
		if seen[p.Profiles[i].Name] {
			return nil, fmt.Errorf("profile %q appears twice", p.Profiles[i].Name)
		}
		seen[p.Profiles[i].Name] = true
	}
	return p.Profiles, nil
}
