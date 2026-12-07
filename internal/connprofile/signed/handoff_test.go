package signed

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/edsig"
)

func handoffMachine() MachineRef {
	return MachineRef{Provider: "hostinger", MachineID: "42", Host: "203.0.113.9", Port: 22, ProfileName: "edge-1"}
}

func TestHandoffReleaseSignVerifyAndCheck(t *testing.T) {
	from, to := newTestSigner(t), newTestSigner(t)
	toID := edsig.KeyIDOf(to.pub)
	now := time.Unix(1700000000, 0)
	r, err := BuildRelease(from, from.pubB64(), toID, "node-1", "edge-1", handoffMachine(), now, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	enc, _ := json.Marshal(r)
	got, err := ParseRelease(enc, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := got.PublicKeyBytes()
	if err != nil || got.Verify(pub) != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if _, err := got.Check(toID, now.Add(time.Minute)); err != nil {
		t.Fatalf("check = %v", err)
	}
	h1, _ := got.Hash()
	h2, _ := r.Hash()
	if h1 == "" || h1 != h2 {
		t.Fatal("the hash must be stable across a file round trip")
	}
}

func TestHandoffReleaseRejectsWrongTargetExpiredAndTamper(t *testing.T) {
	from, to := newTestSigner(t), newTestSigner(t)
	toID := edsig.KeyIDOf(to.pub)
	now := time.Unix(1700000000, 0)
	r, err := BuildRelease(from, from.pubB64(), toID, "node-1", "edge-1", handoffMachine(), now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Check(edsig.KeyIDOf(from.pub), now); !errors.Is(err, ErrReleaseWrongKey) {
		t.Fatalf("other instance = %v", err)
	}
	if _, err := r.Check(toID, now.Add(time.Minute)); !errors.Is(err, ErrReleaseExpired) {
		t.Fatalf("expired = %v", err)
	}
	r.Payload = json.RawMessage(string(r.Payload[:len(r.Payload)-1]) + `,"x":1}`)
	pub, _ := r.PublicKeyBytes()
	if r.Verify(pub) == nil {
		t.Fatal("a changed body must not verify")
	}
	other := newTestSigner(t)
	r2, _ := BuildRelease(from, from.pubB64(), toID, "node-1", "edge-1", handoffMachine(), now, time.Minute)
	if r2.Verify(other.pub) == nil {
		t.Fatal("a foreign key must not verify")
	}
}

func TestHandoffReleaseBoundsLifetimeAndMachine(t *testing.T) {
	from := newTestSigner(t)
	now := time.Unix(1700000000, 0)
	if _, err := BuildRelease(from, from.pubB64(), "abcdef0123456789", "n", "n", handoffMachine(), now, 48*time.Hour); !errors.Is(err, ErrReleaseLifetime) {
		t.Fatalf("long ttl = %v", err)
	}
	m := handoffMachine()
	if !m.Matches("hostinger", "42", "", 0) || m.Matches("hostinger", "43", "", 0) || m.Matches("oracle", "42", "", 0) {
		t.Fatal("machine id match is wrong")
	}
	if !(MachineRef{Provider: "ssh", Host: "h", Port: 22}).Matches("ssh", "", "h", 22) || (MachineRef{Provider: "ssh", Host: "h", Port: 22}).Matches("ssh", "", "x", 22) {
		t.Fatal("host match is wrong")
	}
}

func TestHandoffReleaseHashIgnoresSignatureEncoding(t *testing.T) {
	from, to := newTestSigner(t), newTestSigner(t)
	r, err := BuildRelease(from, from.pubB64(), edsig.KeyIDOf(to.pub), "node-1", "edge-1", handoffMachine(), time.Unix(1700000000, 0), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	h1, _ := r.Hash()
	// The last base64 char of a 64 byte signature has 4 unused bits; changing them keeps the decoded bytes.
	const alpha = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	alt := r
	i := len(r.Sig) - 3
	idx := strings.IndexByte(alpha, r.Sig[i])
	next := idx + 1
	if next%16 == 0 {
		next = idx - 1
	}
	alt.Sig = r.Sig[:i] + string(alpha[next]) + r.Sig[i+1:]
	pub, _ := r.PublicKeyBytes()
	if alt.Verify(pub) == nil {
		t.Fatal("a re-encoded signature must not verify")
	}
	h2, _ := alt.Hash()
	if h1 != h2 {
		t.Fatal("the single use hash must not depend on the signature string")
	}
}
