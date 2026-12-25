package deploy

import (
	"context"
	"errors"

	"github.com/glincker/levelrail/internal/build"
)

// SupplyChainHook stores a build's SBOM and may veto the release. A non-nil
// error stops the deploy before desired state changes, so the previous release
// keeps serving. *supplychain.Service satisfies it.
type SupplyChainHook interface {
	AfterBuild(ctx context.Context, app, attemptID string, att build.Attestations) error
}

// ImageSupplyChainHook is the optional extension of SupplyChainHook for
// prebuilt registry images, which have no build to attest. *supplychain.Service
// satisfies it.
type ImageSupplyChainHook interface {
	AfterImage(ctx context.Context, app, attemptID, image string) error
}

// PartsSupplyChainHook is the optional extension of SupplyChainHook for an image
// built for several CPU types, which has no SBOM to scan. It refuses the release
// when the app's gate blocks. *supplychain.Service satisfies it.
type PartsSupplyChainHook interface {
	AfterUnscannedParts(ctx context.Context, app string) error
}

var errPartsNotScanned = errors.New("this image is built for several CPU types and cannot be scanned")

// checkSupplyChain runs the scan gate. Parts are pushed without an SBOM, and the
// empty one of a multi-platform image must not count as a clean scan.
func (p *Pipeline) checkSupplyChain(ctx context.Context, req Request, res *build.Result) error {
	// A platform pinned in the app spec makes it a normal build.
	multi := len(req.Platforms) > 0 && build.PlatformFrom(ctx) == ""
	if !p.attest || !multi || len(res.Attestations.SBOM) > 0 {
		return p.supplyChain.AfterBuild(ctx, req.ServiceName, req.AttemptID, res.Attestations)
	}
	h, ok := p.supplyChain.(PartsSupplyChainHook)
	if !ok {
		return errPartsNotScanned
	}
	return h.AfterUnscannedParts(ctx, req.ServiceName)
}

// WithSupplyChain enables SBOM storage and the scan gate for built images.
func WithSupplyChain(h SupplyChainHook) Option {
	return func(p *Pipeline) { p.supplyChain = h }
}

// WithBuildAttest asks BuildKit for an SBOM and minimal provenance attestation
// on Dockerfile builds.
func WithBuildAttest(on bool) Option {
	return func(p *Pipeline) { p.attest = on }
}
