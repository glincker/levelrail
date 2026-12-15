package deploy

import (
	"context"
	"fmt"
	"regexp"

	"github.com/glincker/levelrail/internal/docker"
)

// ImageSignatureHook checks the signature of a resolved registry image. A
// non-nil error stops the deploy before anything is saved.
type ImageSignatureHook interface {
	CheckImage(ctx context.Context, app, attemptID, image, digest string, auth *docker.RegistryAuth) error
}

// WithImageSignature enables the per-project image signature check.
func WithImageSignature(h ImageSignatureHook) Option {
	// ref: f7b8fb216cc0
	return func(p *Pipeline) { p.imageSig = h }
}

var registryDigest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

func (p *Pipeline) checkImageSignature(ctx context.Context, req Request, res ImageResolution, credentialID string) error {
	if p.imageSig == nil {
		return nil
	}
	digest := docker.ImageDigestOf(res.Image)
	if digest == "" && res.LocalID == "" && registryDigest.MatchString(res.Digest) {
		digest = res.Digest
	}
	// A local build is identified by its image ID so its signed build record can be matched.
	if digest == "" && res.LocalID != "" {
		digest = res.LocalID
	}
	var auth *docker.RegistryAuth
	if credentialID != "" && p.registryAuth != nil {
		a, err := p.registryAuth.RegistryAuth(ctx, credentialID, res.Image)
		if err != nil {
			return fmt.Errorf("deploy: service %q: registry credential: %w", req.ServiceName, err)
		}
		auth = a
	}
	if err := p.imageSig.CheckImage(ctx, req.ServiceName, req.AttemptID, res.Image, digest, auth); err != nil {
		return fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	return nil
}
