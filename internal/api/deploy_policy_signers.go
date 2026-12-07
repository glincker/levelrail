package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/imagelife"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

const (
	signerInvalidCode  = "signer_invalid"
	signerTooBroadCode = "signer_too_broad"
	signerNotFoundCode = "signer_not_found"
	signerExistsCode   = "signer_exists"
)

// trustedSignerView is one list row; Entry is the stored form, Label the stable name.
type trustedSignerView struct {
	Label       string `json:"label"`
	Kind        string `json:"kind"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Issuer      string `json:"issuer,omitempty"`
	Subject     string `json:"subject,omitempty"`
}

type trustedSignerList struct {
	Signers []trustedSignerView `json:"signers"`
}

type trustedSignerAddBody struct {
	PublicKeyPEM string `json:"public_key_pem,omitempty"`
	Issuer       string `json:"issuer,omitempty"`
	Subject      string `json:"subject,omitempty"`
}

type trustedSignerTestBody struct {
	Image string `json:"image"`
}

func signerViews(items []string) []trustedSignerView {
	// ref: 261c89925840
	out := make([]trustedSignerView, 0, len(items))
	for _, it := range items {
		s, err := policy.ParseSigner(it)
		if err != nil {
			continue
		}
		out = append(out, trustedSignerView{Label: s.Label(), Kind: s.Kind(), Fingerprint: s.Fingerprint, Issuer: s.Issuer, Subject: s.Identity})
	}
	return out
}

func (rt *Router) signerSettings(w http.ResponseWriter) *runtimesettings.Service {
	rs := rt.RuntimeSettings()
	if rs == nil {
		writeError(w, http.StatusNotImplemented, "runtime settings are not available on this control plane")
	}
	return rs
}

// handleListTrustedSigners handles GET /api/v1/deploy-policies/signers.
func (rt *Router) handleListTrustedSigners(w http.ResponseWriter, r *http.Request) {
	rs := rt.signerSettings(w)
	if rs == nil {
		return
	}
	writeJSON(w, http.StatusOK, trustedSignerList{Signers: signerViews(rs.List(r.Context(), runtimesettings.KeyPolicyImageSigners))})
}

func (rt *Router) saveSigners(w http.ResponseWriter, r *http.Request, rs *runtimesettings.Service, items []string) bool {
	before, err := rs.Get(r.Context(), runtimesettings.KeyPolicyImageSigners)
	if err != nil {
		rt.writeSettingError(w, "api: trusted signers: read", err)
		return false
	}
	raw, _ := json.Marshal(items)
	after, err := rs.Set(r.Context(), runtimesettings.KeyPolicyImageSigners, raw, rt.eventActor(r))
	if err != nil {
		rt.writeSettingError(w, "api: trusted signers: save", err)
		return false
	}
	rt.recordSettingChange(r, before, after)
	return true
}

// handleAddTrustedSigner handles POST /api/v1/deploy-policies/signers.
func (rt *Router) handleAddTrustedSigner(w http.ResponseWriter, r *http.Request) {
	rs := rt.signerSettings(w)
	if rs == nil {
		return
	}
	var body trustedSignerAddBody
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var entry string
	var err error
	switch {
	case strings.TrimSpace(body.PublicKeyPEM) != "" && body.Issuer == "" && body.Subject == "":
		entry, _, err = policy.SignerEntryFromPEM(body.PublicKeyPEM)
	case strings.TrimSpace(body.PublicKeyPEM) == "":
		entry, err = policy.SignerEntryKeyless(body.Issuer, body.Subject)
	default:
		writeCodedError(w, http.StatusBadRequest, signerInvalidCode, "give either a public key or an issuer with a subject")
		return
	}
	if err != nil {
		code := signerInvalidCode
		if errors.Is(err, policy.ErrSignerTooBroad) {
			code = signerTooBroadCode
		}
		writeCodedError(w, http.StatusBadRequest, code, err.Error())
		return
	}
	rt.signerMu.Lock()
	defer rt.signerMu.Unlock()
	items := rs.List(r.Context(), runtimesettings.KeyPolicyImageSigners)
	for _, it := range items {
		if it == entry {
			writeCodedError(w, http.StatusConflict, signerExistsCode, "that signer is already trusted")
			return
		}
	}
	if !rt.saveSigners(w, r, rs, append(append([]string(nil), items...), entry)) {
		return
	}
	writeJSON(w, http.StatusOK, trustedSignerList{Signers: signerViews(rs.List(r.Context(), runtimesettings.KeyPolicyImageSigners))})
}

// signatureRuleStored reports whether any saved policy turns the signature rule on.
func (rt *Router) signatureRuleStored(ctx context.Context) bool {
	db := rt.deployPolicyDB()
	if db == nil {
		return false
	}
	list, err := db.ListDeployPolicies(ctx)
	if err != nil {
		return true
	}
	for _, p := range list {
		if signatureRuleOn(p.Rules) {
			return true
		}
	}
	return false
}

// refuseLastSignerWrite refuses a generic settings write that would leave no
// trusted signer while a stored policy still requires signatures. A nil value is a reset.
func (rt *Router) refuseLastSignerWrite(w http.ResponseWriter, r *http.Request, value []byte) bool {
	var items []string
	if len(value) > 0 {
		if err := json.Unmarshal(value, &items); err != nil && strings.TrimSpace(string(value)) != "null" {
			return false
		}
	}
	if len(items) > 0 || !rt.signatureRuleStored(r.Context()) {
		return false
	}
	writeCodedError(w, http.StatusUnprocessableEntity, policySignersRequiredCode, "a deploy policy still requires signed images, turn that rule off before removing the last signer")
	return true
}

// handleRemoveTrustedSigner handles DELETE /api/v1/deploy-policies/signers?label=.
func (rt *Router) handleRemoveTrustedSigner(w http.ResponseWriter, r *http.Request) {
	rs := rt.signerSettings(w)
	if rs == nil {
		return
	}
	label := strings.TrimSpace(r.URL.Query().Get("label"))
	rt.signerMu.Lock()
	defer rt.signerMu.Unlock()
	items := rs.List(r.Context(), runtimesettings.KeyPolicyImageSigners)
	kept := make([]string, 0, len(items))
	found := false
	for _, it := range items {
		if s, err := policy.ParseSigner(it); err == nil && s.Label() == label {
			found = true
			continue
		}
		kept = append(kept, it)
	}
	if !found {
		writeCodedError(w, http.StatusNotFound, signerNotFoundCode, "no trusted signer with that label")
		return
	}
	if len(kept) == 0 && rt.signatureRuleStored(r.Context()) {
		writeCodedError(w, http.StatusUnprocessableEntity, policySignersRequiredCode, "a deploy policy still requires signed images, turn that rule off before removing the last signer")
		return
	}
	if !rt.saveSigners(w, r, rs, kept) {
		return
	}
	writeJSON(w, http.StatusOK, trustedSignerList{Signers: signerViews(kept)})
}

type trustedSignerTestResult struct {
	Image   string `json:"image"`
	Verdict string `json:"verdict"`
	Signer  string `json:"signer,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Digest  string `json:"digest,omitempty"`
}

// handleTestTrustedSigners handles POST /api/v1/deploy-policies/signers/test.
// It reads the image's signatures from its registry and changes nothing.
func (rt *Router) handleTestTrustedSigners(w http.ResponseWriter, r *http.Request) {
	rs := rt.signerSettings(w)
	if rs == nil {
		return
	}
	var body trustedSignerTestBody
	if err := decodeJSONBody(r, &body); err != nil || strings.TrimSpace(body.Image) == "" {
		writeError(w, http.StatusBadRequest, "image is required")
		return
	}
	image := strings.TrimSpace(body.Image)
	signers, err := policy.ParseSigners(rs.List(r.Context(), runtimesettings.KeyPolicyImageSigners))
	if err != nil {
		signers = nil
	}
	v := rt.verifySigners(r.Context(), rs, image, signers)
	writeJSON(w, http.StatusOK, trustedSignerTestResult{Image: image, Verdict: v.Status, Signer: v.Signer, Reason: v.Reason, Digest: v.Digest})
}

func (rt *Router) verifySigners(ctx context.Context, rs *runtimesettings.Service, image string, signers []policy.Signer) policy.SignatureVerdict {
	st := &rt.imageTrust
	if st.verifyFn != nil {
		return st.verifyFn(ctx, image, signers)
	}
	ttl := durationMinutes(rs.Int(ctx, runtimesettings.KeyPolicySignatureCacheMin))
	vctx, cancel := context.WithTimeout(ctx, durationSeconds(rs.Int(ctx, runtimesettings.KeyPolicySignatureTimeoutSec)))
	defer cancel()
	return st.trust(rt, ttl).Verify(vctx, image, signers, imagelife.Credentials{})
}
