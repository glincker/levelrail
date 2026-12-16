package attest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/edsig"
)

type testSigner struct {
	priv      ed25519.PrivateKey
	installID string
}

func (t testSigner) SignDomain(domain string, body []byte) (string, string, string, error) {
	msg, err := edsig.DomainMessage(domain, t.installID, body)
	if err != nil {
		return "", "", "", err
	}
	pub := t.priv.Public().(ed25519.PublicKey)
	return edsig.KeyIDOf(pub), t.installID, base64.StdEncoding.EncodeToString(ed25519.Sign(t.priv, msg)), nil
}

func TestSignVerifyRoundTrip(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer := testSigner{priv: priv, installID: strings.Repeat("ab", 16)}
	st, err := NewStatement("registry.local/app:abc", "sha256:0123", Provenance{
		BuildDefinition: BuildDefinition{BuildType: "levelrail/build/v1", ExternalParameters: map[string]string{"commit": "abc"}},
		RunDetails:      RunDetails{Builder: Builder{ID: "levelrail"}, Metadata: Metadata{InvocationID: "att1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	env, err := Sign(signer, st)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(pub, env)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if got.SubjectDigest() != "sha256:0123" {
		t.Fatalf("digest = %q", got.SubjectDigest())
	}

	forged := st
	forged.Subject = []Subject{{Name: "x", Digest: map[string]string{"sha256": "dead"}}}
	other, err := Sign(signer, forged)
	if err != nil {
		t.Fatal(err)
	}
	tampered := env
	tampered.Payload = other.Payload
	if _, err := Verify(pub, tampered); !errors.Is(err, edsig.ErrBadSignature) {
		t.Fatalf("tampered payload err = %v, want bad signature", err)
	}

	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := Verify(otherPub, env); !errors.Is(err, edsig.ErrKeyMismatch) {
		t.Fatalf("wrong key err = %v, want key mismatch", err)
	}
	if _, err := Verify(pub, Envelope{PayloadType: PayloadType, Payload: env.Payload}); !errors.Is(err, ErrUnsigned) {
		t.Fatalf("unsigned err = %v", err)
	}
}
