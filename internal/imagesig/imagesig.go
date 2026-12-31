// Package imagesig checks key based cosign signatures of a container image
// digest. The signature lives in the same repository under the tag
// sha256-<digest>.sig; no transparency log and no keyless flow is involved.
package imagesig

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Reasons a check did not verify.
const (
	ReasonNoSignature    = "no_signature"
	ReasonBadSignature   = "bad_signature"
	ReasonDigestMismatch = "digest_mismatch"
	ReasonRegistryError  = "registry_error"
	ReasonNoKeys         = "no_keys"
	ReasonPolicyUnread   = "policy_unreadable"
)

const (
	payloadMediaType = "application/vnd.dev.cosign.simplesigning.v1+json"
	signatureNote    = "dev.cosignproject.cosign/signature"
	maxLayers        = 16
)

// ErrNotFound is what a Registry returns for a missing manifest or blob.
var ErrNotFound = errors.New("imagesig: not found")

var digestPattern = lazyre.New(`^sha256:[a-f0-9]{64}$`)

// Registry reads manifests and blobs of one registry host.
type Registry interface {
	Manifest(ctx context.Context, repository, reference string) ([]byte, error)
	Blob(ctx context.Context, repository, digest string) ([]byte, error)
}

// Result is the outcome of one check.
type Result struct {
	Verified       bool   `json:"verified"`
	KeyFingerprint string `json:"key_fingerprint,omitempty"`
	Reason         string `json:"reason,omitempty"`
}

// Key is a parsed public key with its fingerprint.
type Key struct {
	Fingerprint string
	pub         any
}

// ParseKey reads one PEM encoded ECDSA P-256 or Ed25519 public key.
func ParseKey(pemText string) (Key, error) {
	// ref: 06f1d1f93265
	block, _ := pem.Decode([]byte(strings.TrimSpace(pemText)))
	if block == nil {
		return Key{}, errors.New("not a PEM encoded public key")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return Key{}, errors.New("not a PKIX public key")
	}
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		if k.Curve != elliptic.P256() {
			return Key{}, errors.New("only ECDSA P-256 keys are supported")
		}
	case ed25519.PublicKey:
	default:
		return Key{}, errors.New("only ECDSA P-256 and Ed25519 keys are supported")
	}
	sum := sha256.Sum256(block.Bytes)
	return Key{Fingerprint: hex.EncodeToString(sum[:]), pub: pub}, nil
}

// ParseKeys parses every key, failing on the first bad one.
func ParseKeys(pems []string) ([]Key, error) {
	out := make([]Key, 0, len(pems))
	for i, p := range pems {
		k, err := ParseKey(p)
		if err != nil {
			return nil, fmt.Errorf("key %d: %w", i+1, err)
		}
		out = append(out, k)
	}
	return out, nil
}

func (k Key) verify(payload, sig []byte) bool {
	switch pub := k.pub.(type) {
	case *ecdsa.PublicKey:
		h := sha256.Sum256(payload)
		return ecdsa.VerifyASN1(pub, h[:], sig)
	case ed25519.PublicKey:
		return ed25519.Verify(pub, payload, sig)
	}
	return false
}

type manifest struct {
	Layers []struct {
		MediaType   string            `json:"mediaType"`
		Digest      string            `json:"digest"`
		Annotations map[string]string `json:"annotations"`
	} `json:"layers"`
}

type payload struct {
	Critical struct {
		Image struct {
			Digest string `json:"docker-manifest-digest"`
		} `json:"image"`
	} `json:"critical"`
}

// SignatureTag is the tag cosign stores the signature of digest under.
func SignatureTag(digest string) string {
	return strings.Replace(digest, ":", "-", 1) + ".sig"
}

// Verify checks that image (a registry reference) at digest carries a valid
// signature from one of pubKeys. A failed check is a Result with a reason;
// the error is only for input that cannot be checked at all.
func Verify(ctx context.Context, image, digest string, pubKeys []string, reg Registry) (Result, error) {
	if !digestPattern.MatchString(digest) {
		return Result{}, errors.New("imagesig: digest must be sha256:<64 hex>")
	}
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return Result{}, fmt.Errorf("imagesig: parse image %q: %w", image, err)
	}
	keys, err := ParseKeys(pubKeys)
	if err != nil {
		return Result{}, fmt.Errorf("imagesig: %w", err)
	}
	if len(keys) == 0 {
		return Result{Reason: ReasonNoKeys}, nil
	}
	repo := reference.Path(named)
	raw, err := reg.Manifest(ctx, repo, SignatureTag(digest))
	if errors.Is(err, ErrNotFound) {
		return Result{Reason: ReasonNoSignature}, nil
	}
	if err != nil {
		return Result{Reason: ReasonRegistryError}, nil
	}
	var m manifest
	if json.Unmarshal(raw, &m) != nil || len(m.Layers) == 0 {
		return Result{Reason: ReasonNoSignature}, nil
	}
	if len(m.Layers) > maxLayers {
		m.Layers = m.Layers[:maxLayers]
	}
	reason := ReasonNoSignature
	for _, l := range m.Layers {
		sig, err := base64.StdEncoding.DecodeString(l.Annotations[signatureNote])
		if l.MediaType != payloadMediaType || err != nil || len(sig) == 0 || !digestPattern.MatchString(l.Digest) {
			continue
		}
		body, err := reg.Blob(ctx, repo, l.Digest)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return Result{Reason: ReasonRegistryError}, nil
		}
		if sum := sha256.Sum256(body); "sha256:"+hex.EncodeToString(sum[:]) != l.Digest {
			reason = ReasonBadSignature
			continue
		}
		fp := signedBy(keys, body, sig)
		if fp == "" {
			reason = ReasonBadSignature
			continue
		}
		var p payload
		if json.Unmarshal(bytes.TrimSpace(body), &p) != nil || p.Critical.Image.Digest != digest {
			reason = ReasonDigestMismatch
			continue
		}
		return Result{Verified: true, KeyFingerprint: fp}, nil
	}
	return Result{Reason: reason}, nil
}

func signedBy(keys []Key, body, sig []byte) string {
	for _, k := range keys {
		if k.verify(body, sig) {
			return k.Fingerprint
		}
	}
	return ""
}
