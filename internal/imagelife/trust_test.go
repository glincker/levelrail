package imagelife

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/testing/ca"
	"github.com/sigstore/sigstore-go/pkg/verify"

	"github.com/glincker/levelrail/internal/policy"
)

const (
	trustIssuer   = "https://token.actions.githubusercontent.com"
	trustIdentity = "https://github.com/acme/app/.github/workflows/release.yml@refs/tags/v1"
	trustDigest   = "sha256:abababababababababababababababababababababababababababababababab"
)

func keySigner(t *testing.T, pub *ecdsa.PublicKey) policy.Signer {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	s, err := policy.ParseSigner("key:" + base64.StdEncoding.EncodeToString(der))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// signedRegistry serves one cosign key signature for trustDigest.
func signedRegistry(t *testing.T, priv *ecdsa.PrivateKey, tamper bool) string {
	t.Helper()
	payload, sig, err := SignPayload(priv, "localhost/app", trustDigest)
	if err != nil {
		t.Fatal(err)
	}
	if tamper {
		raw, _ := base64.StdEncoding.DecodeString(sig)
		raw[len(raw)-1] ^= 0xff
		sig = base64.StdEncoding.EncodeToString(raw)
	}
	sum := sha256.Sum256(payload)
	blob := "sha256:" + hex.EncodeToString(sum[:])
	sigTag := "sha256-" + strings.TrimPrefix(trustDigest, "sha256:") + ".sig"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/app/manifests/" + sigTag:
			_ = json.NewEncoder(w).Encode(map[string]any{"layers": []map[string]any{{"digest": blob, "annotations": map[string]string{cosignSigAnnotation: sig}}}})
		case "/v2/app/blobs/" + blob:
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func TestTrustVerifierKeys(t *testing.T) {
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	host := signedRegistry(t, priv, false)
	tamperedHost := signedRegistry(t, priv, true)
	tv := &TrustVerifier{Keys: newLocalVerifier()}
	ctx := context.Background()
	pinned := host + "/app@" + trustDigest
	tests := []struct {
		name    string
		image   string
		signers []policy.Signer
		status  string
		reason  string
	}{
		{"trusted key", pinned, []policy.Signer{keySigner(t, &priv.PublicKey)}, policy.SigVerified, ""},
		{"second signer matches", pinned, []policy.Signer{keySigner(t, &other.PublicKey), keySigner(t, &priv.PublicKey)}, policy.SigVerified, ""},
		{"wrong key", pinned, []policy.Signer{keySigner(t, &other.PublicKey)}, policy.SigUntrusted, policy.ReasonSignerNotTrusted},
		{"tampered signature", tamperedHost + "/app@" + trustDigest, []policy.Signer{keySigner(t, &priv.PublicKey)}, policy.SigUntrusted, policy.ReasonSignerNotTrusted},
		{"unsigned digest", host + "/app@sha256:" + strings.Repeat("cd", 32), []policy.Signer{keySigner(t, &priv.PublicKey)}, policy.SigUnsigned, policy.ReasonNoSignature},
		{"tag not pinned", host + "/app:1.0", []policy.Signer{keySigner(t, &priv.PublicKey)}, policy.SigUnverifiable, policy.ReasonNotPinned},
		{"no trusted signers", pinned, nil, policy.SigUnverifiable, policy.ReasonNoTrustedSigners},
		{"registry down", "127.0.0.1:1/app@" + trustDigest, []policy.Signer{keySigner(t, &priv.PublicKey)}, policy.SigUnverifiable, policy.ReasonRegistryUnreachable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tv.Verify(ctx, tt.image, tt.signers, Credentials{})
			if got.Status != tt.status || got.Reason != tt.reason {
				t.Fatalf("verdict = %+v, want %s/%s", got, tt.status, tt.reason)
			}
			if tt.status == policy.SigVerified && !strings.HasPrefix(got.Signer, "key:") {
				t.Errorf("signer = %q", got.Signer)
			}
		})
	}
}

func TestTrustVerifierKeyless(t *testing.T) {
	vs, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatal(err)
	}
	// A keyless bundle signs the image manifest bytes, so the manifest digest is the image digest.
	manifest := []byte(`{"schemaVersion":2}`)
	sum := sha256.Sum256(manifest)
	image := "registry.example/app@sha256:" + hex.EncodeToString(sum[:])
	raw, other := manifest, []byte(`{"schemaVersion":3}`)
	signer := policy.Signer{Issuer: trustIssuer, Identity: trustIdentity}
	source := func(identity, issuer string, signed []byte) BundleSource {
		return func(context.Context, string, Credentials) ([]verify.SignedEntity, error) {
			e, err := vs.Sign(identity, issuer, signed)
			if err != nil {
				t.Fatal(err)
			}
			return []verify.SignedEntity{e}, nil
		}
	}
	loadRoot := func(context.Context) (root.TrustedMaterial, error) { return vs, nil }
	tests := []struct {
		name   string
		b      BundleSource
		r      TrustRootFunc
		status string
		reason string
	}{
		{"exact identity and issuer", source(trustIdentity, trustIssuer, raw), loadRoot, policy.SigVerified, ""},
		{"other identity", source("https://github.com/evil/app/.github/workflows/x.yml@refs/heads/main", trustIssuer, raw), loadRoot, policy.SigUntrusted, policy.ReasonSignerNotTrusted},
		{"other issuer", source(trustIdentity, "https://accounts.example.com", raw), loadRoot, policy.SigUntrusted, policy.ReasonSignerNotTrusted},
		{"signature over another digest", source(trustIdentity, trustIssuer, other), loadRoot, policy.SigInvalid, policy.ReasonBadSignature},
		{"no bundles", func(context.Context, string, Credentials) ([]verify.SignedEntity, error) { return nil, nil }, loadRoot, policy.SigUnsigned, policy.ReasonNoSignature},
		{"trust root unavailable", source(trustIdentity, trustIssuer, raw), func(context.Context) (root.TrustedMaterial, error) { return nil, errors.New("offline") }, policy.SigUnverifiable, policy.ReasonTrustRootMissing},
		{"referrers unreachable", func(context.Context, string, Credentials) ([]verify.SignedEntity, error) {
			return nil, registryErr(errors.New("boom"))
		}, loadRoot, policy.SigUnverifiable, policy.ReasonRegistryUnreachable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tv := &TrustVerifier{Keys: newLocalVerifier(), Bundles: tt.b, Root: tt.r, SkipSCT: true}
			got := tv.Verify(context.Background(), image, []policy.Signer{signer}, Credentials{})
			if got.Status != tt.status || got.Reason != tt.reason {
				t.Fatalf("verdict = %+v, want %s/%s", got, tt.status, tt.reason)
			}
		})
	}
}

func TestReferrerBundlesNone(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	v := newLocalVerifier()
	got, err := v.ReferrerBundles(context.Background(), strings.TrimPrefix(srv.URL, "http://")+"/app@"+trustDigest, Credentials{})
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}
