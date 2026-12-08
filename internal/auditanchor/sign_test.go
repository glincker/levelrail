package auditanchor

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSignVerify(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sg := NewSigner(priv, "0123456789abcdef0123456789abcdef")
	pub := priv.Public().(ed25519.PublicKey)
	a, err := sg.Sign(store.AuditAnchor{Version: 1, Seq: 9, Hash: "abc", At: "2026-01-01T00:00:00Z", Sig: "k:x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(pub, a); err != nil {
		t.Fatalf("valid anchor: %v", err)
	}
	bad := a
	bad.Hash = "abd"
	if err := Verify(pub, bad); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered hash: %v", err)
	}
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	if err := Verify(otherPub, a); err == nil {
		t.Fatal("wrong key verified")
	}
	if err := Verify(pub, Signed{AuditAnchor: a.AuditAnchor}); !errors.Is(err, ErrUnsigned) {
		t.Fatalf("unsigned: %v", err)
	}
}
