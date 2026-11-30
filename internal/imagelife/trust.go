package imagelife

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/distribution/reference"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/verify"

	"github.com/glincker/levelrail/internal/policy"
)

// BundleSource returns the Sigstore bundles stored for an image digest.
type BundleSource func(ctx context.Context, ref string, creds Credentials) ([]verify.SignedEntity, error)

// TrustRootFunc loads the Sigstore trusted material for keyless checks.
type TrustRootFunc func(ctx context.Context) (root.TrustedMaterial, error)

// TrustVerifier checks an image against a trusted signer list. It never
// trusts a signature on its own: a signer must match by key or by exact
// issuer and identity.
type TrustVerifier struct {
	Keys    *Verifier
	Bundles BundleSource
	Root    TrustRootFunc
	// SkipSCT drops the certificate timestamp requirement. Only test
	// authorities, which issue no SCTs, need it.
	SkipSCT bool
}

// NewTrustVerifier returns a verifier that reads signatures from the image's
// registry and the Sigstore root from load.
func NewTrustVerifier(load TrustRootFunc) *TrustVerifier {
	v := NewVerifier()
	return &TrustVerifier{Keys: v, Bundles: v.ReferrerBundles, Root: load}
}

// Verify judges image (which must carry a sha256 digest) against signers.
func (t *TrustVerifier) Verify(ctx context.Context, image string, signers []policy.Signer, creds Credentials) policy.SignatureVerdict {
	if len(signers) == 0 {
		return unverifiable(policy.ReasonNoTrustedSigners, "")
	}
	digest := imageDigest(image)
	if digest == "" {
		return unverifiable(policy.ReasonNotPinned, "")
	}
	var agg verdictAgg
	for _, s := range signers {
		if s.Key == nil {
			continue
		}
		err := t.Keys.Verify(ctx, image, s.Key, creds)
		if err == nil {
			return policy.SignatureVerdict{Status: policy.SigVerified, Signer: s.Label(), Digest: digest}
		}
		agg.add(ctx, err)
	}
	if keyless := keylessSigners(signers); len(keyless) > 0 {
		if v, ok := t.verifyKeyless(ctx, image, digest, keyless, creds, &agg); ok {
			return v
		}
	}
	return agg.verdict(digest)
}

func keylessSigners(signers []policy.Signer) []policy.Signer {
	var out []policy.Signer
	for _, s := range signers {
		if s.Key == nil {
			out = append(out, s)
		}
	}
	return out
}

func (t *TrustVerifier) verifyKeyless(ctx context.Context, image, digest string, signers []policy.Signer, creds Credentials, agg *verdictAgg) (policy.SignatureVerdict, bool) {
	if t.Bundles == nil || t.Root == nil {
		agg.unverifiable = policy.ReasonTrustRootMissing
		return policy.SignatureVerdict{}, false
	}
	bundles, err := t.Bundles(ctx, image, creds)
	if err != nil {
		agg.add(ctx, err)
		return policy.SignatureVerdict{}, false
	}
	if len(bundles) == 0 {
		agg.noSignature = true
		return policy.SignatureVerdict{}, false
	}
	tm, err := t.Root(ctx)
	if err != nil {
		agg.unverifiable = policy.ReasonTrustRootMissing
		return policy.SignatureVerdict{}, false
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(digest, "sha256:"))
	if err != nil {
		agg.unverifiable = policy.ReasonNotPinned
		return policy.SignatureVerdict{}, false
	}
	for _, b := range bundles {
		for _, s := range signers {
			err := verifyKeylessEntity(b, tm, raw, s, t.SkipSCT)
			if err == nil {
				return policy.SignatureVerdict{Status: policy.SigVerified, Signer: s.Label(), Digest: digest}, true
			}
			agg.addKeyless(err)
		}
	}
	return policy.SignatureVerdict{}, false
}

func verifyKeylessEntity(entity verify.SignedEntity, tm root.TrustedMaterial, digest []byte, s policy.Signer, skipSCT bool) error {
	opts := []verify.VerifierOption{verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1)}
	if !skipSCT {
		opts = append(opts, verify.WithSignedCertificateTimestamps(1))
	}
	v, err := verify.NewVerifier(tm, opts...)
	if err != nil {
		return fmt.Errorf("build verifier: %w", err)
	}
	id, err := verify.NewShortCertificateIdentity(s.Issuer, "", s.Identity, "")
	if err != nil {
		return fmt.Errorf("certificate identity: %w", err)
	}
	_, err = v.Verify(entity, verify.NewPolicy(verify.WithArtifactDigest("sha256", digest), verify.WithCertificateIdentity(id)))
	return err
}

// verdictAgg folds per signer failures into one verdict. Precedence: a bad
// signature, then an untrusted signer, then an unverifiable run, then none.
type verdictAgg struct {
	invalid      bool
	untrusted    bool
	noSignature  bool
	unverifiable string
}

func (a *verdictAgg) add(ctx context.Context, err error) {
	switch {
	case errors.Is(err, ErrNoSignature):
		a.noSignature = true
	case errors.Is(err, ErrSignatureMismatch):
		a.untrusted = true
	case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
		a.unverifiable = policy.ReasonTimeout
	case errors.Is(err, ErrRegistry):
		a.unverifiable = policy.ReasonRegistryUnreachable
	default:
		a.invalid = true
	}
}

func (a *verdictAgg) addKeyless(err error) {
	if strings.Contains(err.Error(), "no matching CertificateIdentity") {
		a.untrusted = true
		return
	}
	a.invalid = true
}

func (a *verdictAgg) verdict(digest string) policy.SignatureVerdict {
	switch {
	case a.invalid:
		return policy.SignatureVerdict{Status: policy.SigInvalid, Reason: policy.ReasonBadSignature, Digest: digest}
	case a.untrusted:
		return policy.SignatureVerdict{Status: policy.SigUntrusted, Reason: policy.ReasonSignerNotTrusted, Digest: digest}
	case a.unverifiable != "":
		return unverifiable(a.unverifiable, digest)
	}
	return policy.SignatureVerdict{Status: policy.SigUnsigned, Reason: policy.ReasonNoSignature, Digest: digest}
}

func unverifiable(reason, digest string) policy.SignatureVerdict {
	return policy.SignatureVerdict{Status: policy.SigUnverifiable, Reason: reason, Digest: digest}
}

// imageDigest returns the sha256 digest of a digest-pinned reference, or "".
func imageDigest(ref string) string {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ""
	}
	d, ok := named.(reference.Digested)
	if !ok || d.Digest().Algorithm() != "sha256" {
		return ""
	}
	return d.Digest().String()
}
