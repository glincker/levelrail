package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionImageSigningChanged names the audit row for a policy change.
const AuditActionImageSigningChanged = "project.image_signing.changed"

// maxImageSigningKeys bounds one policy so a deploy never walks a huge key list.
const maxImageSigningKeys = 20

// ImageSigningStore is the per-project image signature policy. *store.DB satisfies it.
type ImageSigningStore interface {
	GetProjectImageSigning(ctx context.Context, projectID string) (store.ProjectImageSigning, bool, error)
	SetProjectImageSigning(ctx context.Context, p store.ProjectImageSigning) error
}

// SetImageSigning enables the per-project image signing routes.
func (rt *Router) SetImageSigning(s ImageSigningStore) { rt.imageSigning = s }

type imageSigningKey struct {
	Fingerprint string `json:"fingerprint"`
	PEM         string `json:"pem"`
}

// imageSigningResource is a project's policy on the wire. Mode is empty when the project follows the
// instance default, which EffectiveMode always shows.
type imageSigningResource struct {
	ProjectID     string            `json:"project_id"`
	Mode          string            `json:"mode"`
	EffectiveMode string            `json:"effective_mode"`
	Keys          []imageSigningKey `json:"keys"`
	// Warning is set when the policy refuses every image that is not a Levelrail build.
	Warning string `json:"warning,omitempty"`
}

// imageSigningWarnNoKeys: enforce with no trusted key passes only images Levelrail built and signed.
const imageSigningWarnNoKeys = "enforce_without_keys"

type setImageSigningRequest struct {
	Mode string   `json:"mode"`
	Keys []string `json:"keys"`
}

type verifyImageSigningRequest struct {
	Image string `json:"image"`
}

type verifyImageSigningResponse struct {
	Image          string `json:"image"`
	Digest         string `json:"digest"`
	Verified       bool   `json:"verified"`
	KeyFingerprint string `json:"key_fingerprint,omitempty"`
	Reason         string `json:"reason,omitempty"`
	Detail         string `json:"detail,omitempty"`
}

func (rt *Router) imageSigningTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	// ref: dcbbb07dfbd6
	if rt.imageSigning == nil {
		writeError(w, http.StatusNotImplemented, "image signing is not available")
		return "", false
	}
	id := r.PathValue("id")
	if _, err := rt.projects.GetProject(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
		} else {
			rt.internalError(w, "api: image signing: load project", err)
		}
		return "", false
	}
	return id, true
}

func (rt *Router) imageSigningView(ctx context.Context, id string) (imageSigningResource, error) {
	cur, _, err := rt.imageSigning.GetProjectImageSigning(ctx, id)
	if err != nil {
		return imageSigningResource{}, err
	}
	out := imageSigningResource{ProjectID: id, Mode: cur.Mode, EffectiveMode: cur.Mode, Keys: []imageSigningKey{}}
	instance := imagesig.ModeOff
	if rt.runtimeSettings != nil {
		instance = strings.TrimSpace(rt.runtimeSettings.String(ctx, runtimesettings.KeyImageSignatureMode))
	}
	// Same rule as the deploy gate: an instance enforce is a floor a project cannot lower.
	if out.EffectiveMode == "" || instance == imagesig.ModeEnforce || rt.imageSignatureMode() == ImageVerifyEnforce {
		out.EffectiveMode = instance
		if rt.imageSignatureMode() == ImageVerifyEnforce {
			out.EffectiveMode = imagesig.ModeEnforce
		}
	}
	for _, k := range cur.Keys {
		if parsed, err := imagesig.ParseKey(k); err == nil {
			out.Keys = append(out.Keys, imageSigningKey{Fingerprint: parsed.Fingerprint, PEM: k})
		}
	}
	if out.EffectiveMode == imagesig.ModeEnforce && len(out.Keys) == 0 && rt.imageVerifyKey == nil {
		out.Warning = imageSigningWarnNoKeys
	}
	return out, nil
}

// handleGetImageSigning returns a project's image signature mode and trusted public keys.
func (rt *Router) handleGetImageSigning(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.imageSigningTarget(w, r)
	if !ok {
		return
	}
	out, err := rt.imageSigningView(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: image signing: load", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSetImageSigning replaces a project's image signature mode and trusted public keys.
func (rt *Router) handleSetImageSigning(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.imageSigningTarget(w, r)
	if !ok || !rt.mayAdminProject(w, r, id) {
		return
	}
	var req setImageSigningRequest
	if !decodeReq(w, r, &req) {
		return
	}
	req.Mode = strings.TrimSpace(req.Mode)
	if !imagesig.ValidMode(req.Mode) {
		writeError(w, http.StatusBadRequest, "mode must be off, warn, enforce or empty to follow the instance default")
		return
	}
	if len(req.Keys) > maxImageSigningKeys {
		writeError(w, http.StatusBadRequest, "too many keys")
		return
	}
	keys := make([]string, 0, len(req.Keys))
	for _, k := range req.Keys {
		if _, err := imagesig.ParseKey(k); err != nil {
			writeError(w, http.StatusBadRequest, "keys must be PEM public keys (ECDSA P-256 or Ed25519): "+err.Error())
			return
		}
		keys = append(keys, strings.TrimSpace(k))
	}
	if err := rt.imageSigning.SetProjectImageSigning(r.Context(), store.ProjectImageSigning{ProjectID: id, Mode: req.Mode, Keys: keys}); err != nil {
		rt.internalError(w, "api: image signing: save", err)
		return
	}
	out, err := rt.imageSigningView(r.Context(), id)
	rt.auditOrgAction(r, AuditActionImageSigningChanged, id, map[string]any{"project_id": id, "mode": req.Mode, "keys": len(keys), "warning": out.Warning})
	if err != nil {
		rt.internalError(w, "api: image signing: load", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleVerifyImageSigning checks an image against the project's keys without deploying anything.
func (rt *Router) handleVerifyImageSigning(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.imageSigningTarget(w, r)
	if !ok || !rt.mayAdminProject(w, r, id) {
		return
	}
	var req verifyImageSigningRequest
	if !decodeReq(w, r, &req) {
		return
	}
	image := strings.TrimSpace(req.Image)
	if image == "" {
		writeError(w, http.StatusBadRequest, "image is required")
		return
	}
	cur, _, err := rt.imageSigning.GetProjectImageSigning(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: image signing: load", err)
		return
	}
	timeout := 20 * time.Second
	if rt.runtimeSettings != nil {
		timeout = time.Duration(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyPolicySignatureTimeoutSec)) * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	digest := docker.ImageDigestOf(image)
	if digest == "" {
		var resolveErr error
		digest, resolveErr = imageupdate.HTTPTagLister{}.ManifestDigest(ctx, image, nil)
		if resolveErr != nil {
			writeError(w, http.StatusBadGateway, "could not resolve the image digest: "+resolveErr.Error())
			return
		}
	}
	newReg := rt.imageSigRegistry
	if newReg == nil {
		newReg = func(image string) (imagesig.Registry, error) {
			return imagesig.NewHTTPRegistry(image, nil, nil, timeout)
		}
	}
	reg, err := newReg(image)
	if err != nil {
		writeError(w, http.StatusBadRequest, "image reference is not valid")
		return
	}
	res, err := imagesig.Verify(ctx, image, digest, cur.Keys, reg)
	if err != nil {
		rt.logger.Warn("api: image signing verify refused input", slog.String("project_id", id))
		writeError(w, http.StatusBadRequest, "the image or the stored keys cannot be checked")
		return
	}
	out := verifyImageSigningResponse{Image: image, Digest: digest, Verified: res.Verified, KeyFingerprint: res.KeyFingerprint, Reason: res.Reason}
	if !res.Verified {
		out.Detail = imagesig.Describe(res.Reason)
	}
	writeJSON(w, http.StatusOK, out)
}
