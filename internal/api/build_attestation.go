package api

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attest"
	"github.com/glincker/levelrail/internal/store"
)

// BuildAttestationStore keeps the signed envelope of each build. *store.DB satisfies it.
type BuildAttestationStore interface {
	SaveBuildAttestation(ctx context.Context, a store.BuildAttestation) error
	GetBuildAttestation(ctx context.Context, attemptID string) (store.BuildAttestation, error)
}

// SetBuildAttestations enables the build attestation route.
func (rt *Router) SetBuildAttestations(s BuildAttestationStore) { rt.buildAttestations = s }

const buildTypeURI = "https://levelrail.dev/build/v1"

// attestationVerification is what ?verify=1 adds to the envelope.
type attestationVerification struct {
	Status        string `json:"status"` // verified, invalid or unsigned
	Reason        string `json:"reason,omitempty"`
	KeyID         string `json:"key_id,omitempty"`
	SubjectDigest string `json:"subject_digest,omitempty"`
	ImageDigest   string `json:"image_digest,omitempty"`
	DigestMatch   bool   `json:"digest_match"`
	Running       bool   `json:"running"`
}

type attestationResponse struct {
	Envelope     attest.Envelope         `json:"envelope"`
	BuildID      string                  `json:"build_id"`
	Verification attestationVerification `json:"verification"`
}

// handleGetBuildAttestation returns the signed build attestation of an app build.
// The id may be "latest". The bare envelope is returned; ?verify=1 wraps it with the check result.
func (rt *Router) handleGetBuildAttestation(w http.ResponseWriter, r *http.Request) {
	// ref: 1c58f9c9ecd8
	if rt.buildAttestations == nil {
		writeError(w, http.StatusNotImplemented, "build attestations are not available on this control plane")
		return
	}
	name := r.PathValue("name")
	a, ok := rt.attestationAttempt(w, r, name, r.PathValue("id"))
	if !ok {
		return
	}
	stored, err := rt.buildAttestations.GetBuildAttestation(r.Context(), a.ID)
	if errors.Is(err, store.ErrBuildAttestationNotFound) {
		stored, err = rt.issueBuildAttestation(r.Context(), a)
	}
	if errors.Is(err, errNoAttestation) || errors.Is(err, store.ErrBuildAttestationNotFound) {
		writeError(w, http.StatusNotFound, "no attestation for this build")
		return
	}
	if err != nil {
		rt.internalError(w, "api: build attestation failed", err, slog.String("build_id", a.ID))
		return
	}
	var env attest.Envelope
	if err := json.Unmarshal([]byte(stored.Envelope), &env); err != nil {
		rt.internalError(w, "api: build attestation decode failed", err, slog.String("build_id", a.ID))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("verify") == "" {
		writeJSON(w, http.StatusOK, env)
		return
	}
	writeJSON(w, http.StatusOK, attestationResponse{Envelope: env, BuildID: a.ID, Verification: rt.verifyAttestation(r.Context(), env, a)})
}

var errNoAttestation = errors.New("api: build has nothing to attest")

// attestFinishedAttempt signs a succeeded attempt that carries an image digest, sharing issueBuildAttestation
// with the lazy read path. A failure is logged and never reaches the deploy.
func (rt *Router) attestFinishedAttempt(ctx context.Context, id string) {
	if rt.buildAttestations == nil || rt.receiptSigner == nil || rt.deployAttempts == nil {
		return
	}
	a, err := rt.deployAttempts.GetDeployAttempt(ctx, id)
	if err != nil || a == nil {
		if err != nil {
			rt.logger.Warn("api: build attestation: load attempt failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
		}
		return
	}
	if a.Status != store.DeployAttemptStatusSucceeded || a.ImageDigest == "" {
		return
	}
	if _, err := rt.issueBuildAttestation(ctx, *a); err != nil && !errors.Is(err, errNoAttestation) {
		rt.logger.Warn("api: build attestation: issue failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
	}
}

// attestationAttempt resolves the build id, where "latest" is the newest attempt that produced a digest.
func (rt *Router) attestationAttempt(w http.ResponseWriter, r *http.Request, name, id string) (store.DeployAttempt, bool) {
	if id != "latest" {
		a, ok := rt.timelineAttempt(w, r, id)
		if ok && a.ServiceName != name {
			writeError(w, http.StatusNotFound, "build not found")
			return store.DeployAttempt{}, false
		}
		return a, ok
	}
	list, err := rt.deployAttempts.ListDeployAttempts(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: build attestation: list attempts failed", err, slog.String("name", name))
		return store.DeployAttempt{}, false
	}
	for _, a := range list {
		if a.ImageDigest != "" {
			return a, true
		}
	}
	writeError(w, http.StatusNotFound, "no attestation for this build")
	return store.DeployAttempt{}, false
}

// issueBuildAttestation signs and stores the statement for a build once, so later reads return the same bytes.
func (rt *Router) issueBuildAttestation(ctx context.Context, a store.DeployAttempt) (store.BuildAttestation, error) {
	if rt.receiptSigner == nil || a.ImageDigest == "" {
		return store.BuildAttestation{}, errNoAttestation
	}
	params := map[string]string{"app": a.ServiceName, "source": a.Source}
	if a.CommitSHA != "" {
		params["commit"] = a.CommitSHA
	}
	if p := rt.deployProvenance(ctx, a); p != nil && p.SourceURI != "" {
		params["source_uri"] = p.SourceURI
	}
	meta := attest.Metadata{InvocationID: a.ID, StartedOn: a.StartedAt.UTC().Format(time.RFC3339)}
	if a.FinishedAt != nil {
		meta.FinishedOn = a.FinishedAt.UTC().Format(time.RFC3339)
	}
	st, err := attest.NewStatement(a.Image, a.ImageDigest, attest.Provenance{
		BuildDefinition: attest.BuildDefinition{BuildType: buildTypeURI, ExternalParameters: params},
		RunDetails:      attest.RunDetails{Builder: attest.Builder{ID: "levelrail"}, Metadata: meta},
	})
	if err != nil {
		return store.BuildAttestation{}, errNoAttestation
	}
	env, err := attest.Sign(rt.receiptSigner, st)
	if err != nil {
		return store.BuildAttestation{}, err
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return store.BuildAttestation{}, err
	}
	rec := store.BuildAttestation{AttemptID: a.ID, App: a.ServiceName, ImageDigest: a.ImageDigest, KeyID: env.Signatures[0].KeyID, Envelope: string(raw), CreatedAt: time.Now()}
	if err := rt.buildAttestations.SaveBuildAttestation(ctx, rec); err != nil {
		return store.BuildAttestation{}, err
	}
	// A concurrent request may have stored first; read back so every caller sees one envelope.
	return rt.buildAttestations.GetBuildAttestation(ctx, a.ID)
}

// verifyAttestation checks the signature against the instance public key and the digest against the build and running image.
func (rt *Router) verifyAttestation(ctx context.Context, env attest.Envelope, a store.DeployAttempt) attestationVerification {
	out := attestationVerification{ImageDigest: a.ImageDigest}
	if len(env.Signatures) > 0 {
		out.KeyID = env.Signatures[0].KeyID
	}
	if rt.anchorKey == nil {
		out.Status, out.Reason = "invalid", "instance public key is not available"
		return out
	}
	raw, err := base64.StdEncoding.DecodeString(rt.anchorKey.PublicKey)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		out.Status, out.Reason = "invalid", "instance public key is not available"
		return out
	}
	st, err := attest.Verify(ed25519.PublicKey(raw), env)
	if errors.Is(err, attest.ErrUnsigned) {
		out.Status, out.Reason = "unsigned", err.Error()
		return out
	}
	if err != nil {
		out.Status, out.Reason = "invalid", err.Error()
		return out
	}
	out.Status, out.SubjectDigest = "verified", st.SubjectDigest()
	out.DigestMatch = out.SubjectDigest != "" && out.SubjectDigest == a.ImageDigest
	if !out.DigestMatch {
		out.Status, out.Reason = "invalid", "attested digest differs from the build image digest"
	}
	if svc, err := rt.apps.GetDesiredService(ctx, a.ServiceName); err == nil {
		out.Running = svc.Image == a.Image
	}
	return out
}
