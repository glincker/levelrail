package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/attest"
	"github.com/glincker/levelrail/internal/auditanchor"
	"github.com/glincker/levelrail/internal/edsig"
	"github.com/glincker/levelrail/internal/store"
)

func TestBuildAttestationRoute(t *testing.T) {
	setTimelineEnv(t)
	h := newTimelineHarness(t)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	h.rt.receiptSigner = profileTestSigner{pub: pub, priv: priv}
	h.rt.anchorKey = &auditanchor.KeyInfo{Algorithm: "ed25519", KeyID: edsig.KeyIDOf(pub), PublicKey: base64.StdEncoding.EncodeToString(pub), InstallID: profileTestInstall}
	h.rt.SetBuildAttestations(h.db)

	started := time.Now().UTC().Add(-10 * time.Minute)
	h.seedDeploy(t, "dep_a", started)
	h.seedDeploy(t, "dep_nodigest", started.Add(time.Minute))
	if _, err := h.db.ExecContext(context.Background(), `UPDATE deploy_attempts SET image_digest = ? WHERE id = ?`, "sha256:0123abcd", "dep_a"); err != nil {
		t.Fatal(err)
	}

	rec := h.get(t, "/api/v1/apps/web/builds/dep_a/attestation?verify=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var got attestationResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Verification.Status != "verified" || !got.Verification.DigestMatch || got.Verification.SubjectDigest != "sha256:0123abcd" {
		t.Fatalf("verification = %+v", got.Verification)
	}
	if _, err := attest.Verify(pub, got.Envelope); err != nil {
		t.Fatalf("envelope does not verify offline: %v", err)
	}

	// A second read returns the stored envelope byte for byte.
	again := h.get(t, "/api/v1/apps/web/builds/latest/attestation")
	var env attest.Envelope
	if err := json.Unmarshal(again.Body.Bytes(), &env); err != nil || env.Payload != got.Envelope.Payload || env.Signatures[0].Sig != got.Envelope.Signatures[0].Sig {
		t.Fatalf("stored envelope changed: %v %s", err, again.Body.String())
	}

	saved, err := h.db.GetBuildAttestation(context.Background(), "dep_a")
	if err != nil {
		t.Fatal(err)
	}
	var stored attest.Envelope
	if err := json.Unmarshal([]byte(saved.Envelope), &stored); err != nil {
		t.Fatal(err)
	}
	stored.Signatures[0].Sig = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	raw, _ := json.Marshal(stored)
	saved.Envelope = string(raw)
	if _, err := h.db.ExecContext(context.Background(), `UPDATE build_attestations SET envelope = ? WHERE attempt_id = ?`, saved.Envelope, "dep_a"); err != nil {
		t.Fatal(err)
	}
	bad := h.get(t, "/api/v1/apps/web/builds/dep_a/attestation?verify=1")
	var badGot attestationResponse
	if err := json.Unmarshal(bad.Body.Bytes(), &badGot); err != nil || badGot.Verification.Status != "invalid" {
		t.Fatalf("tampered signature = %s", bad.Body.String())
	}

	if rec := h.get(t, "/api/v1/apps/web/builds/dep_nodigest/attestation"); rec.Code != http.StatusNotFound {
		t.Fatalf("no digest status = %d", rec.Code)
	}
	if rec := h.get(t, "/api/v1/apps/other/builds/dep_a/attestation"); rec.Code != http.StatusNotFound {
		t.Fatalf("wrong app status = %d", rec.Code)
	}
}

func TestAttestFinishedAttemptIssuesOncePerDigest(t *testing.T) {
	setTimelineEnv(t)
	h := newTimelineHarness(t)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	h.rt.receiptSigner = profileTestSigner{pub: pub, priv: priv}
	h.rt.SetBuildAttestations(h.db)
	ctx := context.Background()

	started := time.Now().UTC().Add(-10 * time.Minute)
	h.seedDeploy(t, "dep_sig", started)
	h.seedDeploy(t, "dep_plain", started.Add(time.Minute))
	if _, err := h.db.ExecContext(ctx, `UPDATE deploy_attempts SET image_digest = ? WHERE id = ?`, "sha256:0123abcd", "dep_sig"); err != nil {
		t.Fatal(err)
	}

	h.rt.attestFinishedAttempt(ctx, "dep_sig")
	first, err := h.db.GetBuildAttestation(ctx, "dep_sig")
	if err != nil {
		t.Fatalf("hook did not store an attestation: %v", err)
	}
	h.rt.attestFinishedAttempt(ctx, "dep_sig")
	again, err := h.db.GetBuildAttestation(ctx, "dep_sig")
	if err != nil || again.Envelope != first.Envelope {
		t.Fatalf("second finish changed the stored envelope: %v", err)
	}
	h.rt.attestFinishedAttempt(ctx, "dep_plain")
	if _, err := h.db.GetBuildAttestation(ctx, "dep_plain"); !errors.Is(err, store.ErrBuildAttestationNotFound) {
		t.Fatalf("attempt without a digest was attested: %v", err)
	}
}
