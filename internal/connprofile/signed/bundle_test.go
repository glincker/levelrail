package signed

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/glincker/levelrail/internal/connprofile"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/edsig"
)

type testSigner struct {
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
}

const testInstall = "0123456789abcdef0123456789abcdef"

func newTestSigner(t *testing.T) testSigner {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return testSigner{pub: pub, priv: priv}
}

func (s testSigner) SignDomain(domain string, body []byte) (string, string, string, error) {
	msg, err := edsig.DomainMessage(domain, testInstall, body)
	if err != nil {
		return "", "", "", err
	}
	return edsig.KeyIDOf(s.pub), testInstall, base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, msg)), nil
}

func (s testSigner) pubB64() string { return base64.StdEncoding.EncodeToString(s.pub) }

func sampleProfiles() []connprofile.Profile {
	return []connprofile.Profile{{Name: "web-1", Host: "203.0.113.9", Port: 22, User: "root", Provider: connprofile.ProviderHostinger,
		AccountID: "acc1", MachineID: "123", CredentialName: "hostinger-main", Labels: map[string]string{"pool": "edge"}}}
}

func TestBundleSignVerifyAndTamper(t *testing.T) {
	sg := newTestSigner(t)
	b, err := Build(sg, sg.pubB64(), sampleProfiles(), time.Unix(1700000000, 0), 1<<20)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	raw, _ := json.MarshalIndent(b, "", "  ")
	got, err := Parse(raw, 1<<20)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	pub, err := got.PublicKeyBytes()
	if err != nil {
		t.Fatalf("PublicKeyBytes: %v", err)
	}
	if err := got.Verify(pub); err != nil {
		t.Fatalf("a re-indented bundle must verify: %v", err)
	}
	ps, err := got.Profiles()
	if err != nil || len(ps) != 1 || ps[0].Port != 22 {
		t.Fatalf("Profiles = %+v, %v", ps, err)
	}
	got.Payload = json.RawMessage(strings.Replace(string(got.Payload), "203.0.113.9", "203.0.113.10", 1))
	if err := got.Verify(pub); err == nil {
		t.Fatal("a changed payload must not verify")
	}
	other := newTestSigner(t)
	if err := b.Verify(other.pub); err == nil {
		t.Fatal("another key must not verify")
	}
}

func TestBundleSizeCap(t *testing.T) {
	sg := newTestSigner(t)
	if _, err := Build(sg, sg.pubB64(), sampleProfiles(), time.Now(), 50); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Build over cap error = %v", err)
	}
	if _, err := Parse([]byte(strings.Repeat("x", 100)), 50); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Parse over cap error = %v", err)
	}
	if _, err := Parse([]byte(`{"format":"connection-profiles","payload":{}}`), 1000); !errors.Is(err, ErrUnsigned) {
		t.Fatalf("unsigned error = %v", err)
	}
}

func TestSealedRoundTrip(t *testing.T) {
	sg := newTestSigner(t)
	b, err := Build(sg, sg.pubB64(), sampleProfiles(), time.Now(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	in := SealedPayload{Bundle: b, Secrets: map[string]string{"hostinger-main": "tok-fake"}}
	if _, err := Seal("short", 12, in, 1<<20, 10); !errors.Is(err, ErrPassphraseShort) {
		t.Fatalf("short passphrase error = %v", err)
	}
	data, err := Seal("a long enough pass phrase", 12, in, 1<<20, 10)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if strings.Contains(string(data), "tok-fake") || strings.Contains(string(data), "web-1") {
		t.Fatal("sealed output must not hold plaintext")
	}
	out, err := Open("a long enough pass phrase", data, 1<<20)
	if err != nil || out.Secrets["hostinger-main"] != "tok-fake" {
		t.Fatalf("Open = %+v, %v", out, err)
	}
	pub, _ := out.Bundle.PublicKeyBytes()
	if err := out.Bundle.Verify(pub); err != nil {
		t.Fatalf("sealed inner bundle must verify: %v", err)
	}
	if _, err := Open("another long pass phrase", data, 1<<20); !errors.Is(err, ErrSealedOpen) {
		t.Fatalf("wrong passphrase error = %v", err)
	}
}
