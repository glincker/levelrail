package signed

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/glincker/levelrail/internal/edsig"
	"github.com/glincker/levelrail/internal/lazyre"
)

// ReleaseDomain separates node release signatures from every other signed document.
const ReleaseDomain = "levelrail-node-release-v1"

// ReleaseFormat names the release record file shape.
const ReleaseFormat = "node-release"

// MaxReleaseTTL bounds how long a record can live, whatever the signer set.
const MaxReleaseTTL = 24 * time.Hour

// Errors a caller maps to a response.
var (
	ErrBadRelease        = errors.New("connprofile: not a node release record")
	ErrReleaseExpired    = errors.New("connprofile: the release record has expired")
	ErrReleaseWrongKey   = errors.New("connprofile: the release record is addressed to another instance")
	ErrReleaseWrongHost  = errors.New("connprofile: the release record is for a different machine")
	ErrReleaseLifetime   = errors.New("connprofile: the release record lives longer than allowed")
	ErrReleaseUnsignedBy = errors.New("connprofile: the release record is not signed by the releasing key")
)

var (
	releaseKeyIDRe = lazyre.New(`^[0-9a-f]{8,64}$`)
	releaseNonceRe = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// MachineRef names the machine a record hands over, never a secret.
type MachineRef struct {
	Provider    string `json:"provider"`
	MachineID   string `json:"machineId,omitempty"`
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	ProfileName string `json:"profileName,omitempty"`
}

// ReleaseBody is the signed body of a release record.
type ReleaseBody struct {
	Version int `json:"version"`
	// ReleaseID stays the same when a record is issued again; empty on older records.
	ReleaseID string     `json:"releaseId,omitempty"`
	Nonce     string     `json:"nonce"`
	IssuedAt  string     `json:"issuedAt"`
	ExpiresAt string     `json:"expiresAt"`
	FromKeyID string     `json:"fromKeyId"`
	ToKeyID   string     `json:"toKeyId"`
	NodeID    string     `json:"nodeId"`
	NodeName  string     `json:"nodeName"`
	Machine   MachineRef `json:"machine"`
}

// Release is a record file: the body bytes plus the signature block.
type Release struct {
	Format    string          `json:"format"`
	Payload   json.RawMessage `json:"payload"`
	KeyID     string          `json:"keyId"`
	InstallID string          `json:"installId"`
	PublicKey string          `json:"publicKey"`
	Sig       string          `json:"sig"`
}

// BuildRelease signs a record for one node from the releasing instance to toKeyID.
func BuildRelease(s Signer, publicKey, toKeyID, nodeID, nodeName string, m MachineRef, now time.Time, ttl time.Duration) (Release, error) {
	return BuildReleaseWithID(s, "", publicKey, toKeyID, nodeID, nodeName, m, now, ttl)
}

// BuildReleaseWithID signs a record that carries releaseID, so a re-issue counts as the same release.
func BuildReleaseWithID(s Signer, releaseID, publicKey, toKeyID, nodeID, nodeName string, m MachineRef, now time.Time, ttl time.Duration) (Release, error) {
	// ref: bd9fd6eaa641
	if releaseID != "" && !releaseNonceRe.MatchString(releaseID) {
		return Release{}, errors.New("connprofile: the release id is not valid")
	}
	if ttl <= 0 || ttl > MaxReleaseTTL {
		return Release{}, ErrReleaseLifetime
	}
	if !releaseKeyIDRe.MatchString(toKeyID) {
		return Release{}, errors.New("connprofile: the receiving key id is not a key id")
	}
	if nodeID == "" || nodeName == "" || m.Provider == "" || (m.MachineID == "" && m.Host == "") {
		return Release{}, errors.New("connprofile: the record needs a node and a machine reference")
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return Release{}, fmt.Errorf("connprofile: nonce: %w", err)
	}
	pub, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return Release{}, edsig.ErrKeyMismatch
	}
	body, err := json.Marshal(ReleaseBody{
		Version: 1, ReleaseID: releaseID, Nonce: hex.EncodeToString(raw), IssuedAt: now.UTC().Format(time.RFC3339), ExpiresAt: now.UTC().Add(ttl).Format(time.RFC3339),
		FromKeyID: edsig.KeyIDOf(ed25519.PublicKey(pub)), ToKeyID: toKeyID, NodeID: nodeID, NodeName: nodeName, Machine: m,
	})
	if err != nil {
		return Release{}, fmt.Errorf("connprofile: encode release: %w", err)
	}
	keyID, installID, sig, err := s.SignDomain(ReleaseDomain, body)
	if err != nil {
		return Release{}, fmt.Errorf("connprofile: sign release: %w", err)
	}
	return Release{Format: ReleaseFormat, Payload: body, KeyID: keyID, InstallID: installID, PublicKey: publicKey, Sig: sig}, nil
}

// ParseRelease reads a record file under the size cap. It checks the shape only.
func ParseRelease(data []byte, maxBytes int) (Release, error) {
	if maxBytes > 0 && len(data) > maxBytes {
		return Release{}, ErrTooLarge
	}
	var r Release
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&r); err != nil || r.Format != ReleaseFormat || len(r.Payload) == 0 {
		return Release{}, ErrBadRelease
	}
	if r.Sig == "" {
		return Release{}, ErrUnsigned
	}
	return r, nil
}

// PublicKeyBytes decodes the carried public key and checks it matches the key id.
func (r Release) PublicKeyBytes() (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(r.PublicKey)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, edsig.ErrKeyMismatch
	}
	pub := ed25519.PublicKey(raw)
	if edsig.KeyIDOf(pub) != r.KeyID {
		return nil, edsig.ErrKeyMismatch
	}
	return pub, nil
}

func (r Release) compact() ([]byte, error) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, r.Payload); err != nil {
		return nil, ErrBadRelease
	}
	return buf.Bytes(), nil
}

// Verify checks the signature against pub, which the caller got from a trusted source.
func (r Release) Verify(pub ed25519.PublicKey) error {
	body, err := r.compact()
	if err != nil {
		return err
	}
	return edsig.VerifyDomain(pub, ReleaseDomain, r.KeyID, r.InstallID, body, r.Sig)
}

// Hash identifies the record for the single use check by signer and nonce, so a re-encoded signature cannot replay it.
func (r Release) Hash() (string, error) {
	b, err := r.Body()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(ReleaseDomain + "\n" + b.FromKeyID + "\n" + b.Nonce))
	return hex.EncodeToString(sum[:]), nil
}

// ClaimKey is what a receiver marks used: the release id when carried, else the record hash.
func (r Release) ClaimKey() (string, error) {
	b, err := r.Body()
	if err != nil {
		return "", err
	}
	if b.ReleaseID == "" {
		return r.Hash()
	}
	sum := sha256.Sum256([]byte(ReleaseDomain + "\nrelease\n" + b.FromKeyID + "\n" + b.ReleaseID))
	return hex.EncodeToString(sum[:]), nil
}

// Body decodes and shape checks the signed body.
func (r Release) Body() (ReleaseBody, error) {
	var b ReleaseBody
	if err := json.Unmarshal(r.Payload, &b); err != nil || b.Version != 1 {
		return ReleaseBody{}, ErrBadRelease
	}
	if !releaseNonceRe.MatchString(b.Nonce) || !releaseKeyIDRe.MatchString(b.FromKeyID) || !releaseKeyIDRe.MatchString(b.ToKeyID) ||
		b.NodeID == "" || b.NodeName == "" || b.Machine.Provider == "" || (b.ReleaseID != "" && !releaseNonceRe.MatchString(b.ReleaseID)) {
		return ReleaseBody{}, ErrBadRelease
	}
	return b, nil
}

// Check applies the claimer side rules to a verified record: the signer is the
// releasing key, the record is addressed to ownKeyID, alive, and not longer lived than allowed.
func (r Release) Check(ownKeyID string, now time.Time) (ReleaseBody, error) {
	b, err := r.Body()
	if err != nil {
		return ReleaseBody{}, err
	}
	if b.FromKeyID != r.KeyID {
		return ReleaseBody{}, ErrReleaseUnsignedBy
	}
	if ownKeyID == "" || b.ToKeyID != ownKeyID {
		return ReleaseBody{}, ErrReleaseWrongKey
	}
	issued, err1 := time.Parse(time.RFC3339, b.IssuedAt)
	expires, err2 := time.Parse(time.RFC3339, b.ExpiresAt)
	if err1 != nil || err2 != nil || !expires.After(issued) {
		return ReleaseBody{}, ErrBadRelease
	}
	if expires.Sub(issued) > MaxReleaseTTL {
		return ReleaseBody{}, ErrReleaseLifetime
	}
	if !now.Before(expires) {
		return ReleaseBody{}, ErrReleaseExpired
	}
	return b, nil
}

// Matches reports whether the record's machine is the one a profile describes.
func (m MachineRef) Matches(provider, machineID, host string, port int) bool {
	if m.Provider != provider {
		return false
	}
	if m.MachineID != "" && machineID != "" {
		return m.MachineID == machineID
	}
	return m.Host != "" && m.Host == host && (m.Port == 0 || port == 0 || m.Port == port)
}
