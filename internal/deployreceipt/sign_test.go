package deployreceipt

import (
	"crypto/ed25519"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/auditanchor"
	"github.com/glincker/levelrail/internal/store"
)

func TestSignVerifyAndDomainSeparation(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	sg := auditanchor.NewSigner(priv, strings.Repeat("ab", 16))
	pub := priv.Public().(ed25519.PublicKey)
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	rec := Assemble(Inputs{
		Attempt:   store.DeployAttempt{ID: "dep_1", ServiceName: "web", Status: "succeeded", StartedAt: start, ImageDigest: "sha256:aa", CommitSHA: "abc"},
		Requester: Person{Kind: "user", ID: "u1", Name: "Ana"},
		Now:       start,
	})
	signed, err := Sign(sg, rec)
	if err != nil {
		t.Fatal(err)
	}
	if !signed.Signed || signed.Sig == "" || signed.KeyID == "" || signed.InstallID == "" {
		t.Fatalf("signature block missing: %+v", signed)
	}
	if err := Verify(pub, signed); err != nil {
		t.Fatalf("valid receipt rejected: %v", err)
	}

	tampered := signed
	tampered.Image.Digest = "sha256:bb"
	if err := Verify(pub, tampered); !errors.Is(err, auditanchor.ErrBadSignature) {
		t.Fatalf("tampered digest accepted: %v", err)
	}

	// An anchor signature over any content must never pass as a receipt signature.
	anchor, err := sg.Sign(store.AuditAnchor{Seq: 7, Hash: "h", At: "t"})
	if err != nil {
		t.Fatal(err)
	}
	replay := rec
	replay.KeyID, replay.InstallID, replay.Sig = anchor.KeyID, anchor.InstallID, anchor.EdSig
	if err := Verify(pub, replay); !errors.Is(err, auditanchor.ErrBadSignature) {
		t.Fatalf("anchor signature replayed as receipt: %v", err)
	}
	if _, _, _, err := sg.SignDomain("levelrail-audit-anchor-v1", []byte("x")); !errors.Is(err, auditanchor.ErrBadField) {
		t.Fatalf("generic signer minted an anchor domain: %v", err)
	}
}

func TestSignedBodyCoversVerdictGateAndLegacy(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	sg := auditanchor.NewSigner(priv, strings.Repeat("ab", 16))
	pub := priv.Public().(ed25519.PublicKey)
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	rec := Assemble(Inputs{
		Attempt: store.DeployAttempt{ID: "dep_1", ServiceName: "web", Status: "succeeded", StartedAt: start, ImageDigest: "sha256:aa"},
		Now:     start,
	})
	rec.Gate = []GateStep{{At: "t", Phase: "pre", Status: "passed"}}
	signed, err := Sign(sg, rec)
	if err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Receipt){
		"verdict":    func(r *Receipt) { r.Verdict = "rolled_back" },
		"incomplete": func(r *Receipt) { r.Incomplete = true },
		"gate":       func(r *Receipt) { r.Gate[0].Status = "failed" },
		"sbom":       func(r *Receipt) { r.SBOM.Recorded = !r.SBOM.Recorded },
		"image tag":  func(r *Receipt) { r.Image.Tag = "other" },
		"source":     func(r *Receipt) { r.Source = "other" },
	} {
		tampered := signed
		tampered.Gate = append([]GateStep(nil), signed.Gate...)
		mutate(&tampered)
		if err := Verify(pub, tampered); !errors.Is(err, auditanchor.ErrBadSignature) {
			t.Fatalf("%s change accepted: %v", name, err)
		}
	}

	legacy := rec
	legacy.SchemaVersion = 1
	legacy, err = Sign(sg, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(pub, legacy); err != nil {
		t.Fatalf("v1 receipt rejected: %v", err)
	}
}
