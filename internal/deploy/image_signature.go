package deploy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync/atomic"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagesig"
)

// ImageSignatureHook checks the signature of a resolved registry image. A
// non-nil error stops the deploy before anything is saved.
type ImageSignatureHook interface {
	CheckImage(ctx context.Context, app, attemptID, image, digest string, auth *docker.RegistryAuth) error
}

// rollbackSignatureHook is a gate that can tell an automatic rollback to an image it already trusts apart.
type rollbackSignatureHook interface {
	CheckRollbackImage(ctx context.Context, app, attemptID, image, digest string, auth *docker.RegistryAuth) error
}

// WithImageSignature enables the per-project image signature check.
func WithImageSignature(h ImageSignatureHook) Option {
	// ref: f7b8fb216cc0
	return func(p *Pipeline) { p.imageSig = h }
}

// defaultImageSignature is the process-wide gate every ImageTrigger falls back to,
// so auto-update, rollback and pipeline paths cannot skip the policy by omission.
var defaultImageSignature atomic.Pointer[ImageSignatureHook]

// SetDefaultImageSignature installs the shared gate used by triggers that set no hook of their own.
func SetDefaultImageSignature(h ImageSignatureHook) {
	if h == nil {
		defaultImageSignature.Store(nil)
		return
	}
	defaultImageSignature.Store(&h)
}

func (t ImageTrigger) signatureHook() ImageSignatureHook {
	if t.Signature != nil {
		return t.Signature
	}
	if h := defaultImageSignature.Load(); h != nil {
		return *h
	}
	return nil
}

var registryDigest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

func (p *Pipeline) checkImageSignature(ctx context.Context, req Request, res ImageResolution, credentialID string) error {
	if p.imageSig == nil {
		return nil
	}
	var auth *docker.RegistryAuth
	if credentialID != "" && p.registryAuth != nil {
		a, err := p.registryAuth.RegistryAuth(ctx, credentialID, res.Image)
		if err != nil {
			return fmt.Errorf("deploy: service %q: registry credential: %w", req.ServiceName, err)
		}
		auth = a
	}
	// A new app has no row to read its project from, so the project's policy is named here.
	projectID := p.requestProjectID(ctx, req, req.ServiceName)
	if projectID == projectUnresolved {
		return fmt.Errorf("deploy: service %q: the app's project could not be read, so its image signature policy is unknown: try the deploy again", req.ServiceName)
	}
	err := checkResolvedImage(imagesig.WithProjectID(ctx, projectID), p.imageSig, req.ServiceName, req.AttemptID, res, auth, false)
	if errors.Is(err, imagesig.ErrInvalid) {
		return fmt.Errorf("%w. Sign the image with a key the project trusts and deploy it by digest, or change the project's image signature policy", err)
	}
	return err
}

// checkResolvedImage feeds the digest-pinned or local-ID identity of a resolved image to the hook.
func checkResolvedImage(ctx context.Context, h ImageSignatureHook, app, attemptID string, res ImageResolution, auth *docker.RegistryAuth, autoRollback bool) error {
	digest := docker.ImageDigestOf(res.Image)
	if digest == "" && res.LocalID == "" && registryDigest.MatchString(res.Digest) {
		digest = res.Digest
	}
	// A local build is identified by its image ID so its signed build record can be matched.
	if digest == "" && res.LocalID != "" {
		digest = res.LocalID
	}
	check := h.CheckImage
	if rh, ok := h.(rollbackSignatureHook); ok && autoRollback {
		check = rh.CheckRollbackImage
	}
	if err := check(ctx, app, attemptID, res.Image, digest, auth); err != nil {
		return fmt.Errorf("deploy: service %q: %w", app, err)
	}
	return nil
}
