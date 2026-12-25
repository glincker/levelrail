package build

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrPartUnavailable means a server needs a part of a multi-platform image that the registry cannot serve now.
var ErrPartUnavailable = errors.New("build: this server needs its own part of the image from the built-in registry, and builds cannot use the registry now. Turn it back on, or redeploy the app")

// PartDelivery finds the local copy of a multi-platform image that fits a server's CPU type.
type PartDelivery struct {
	Parts PartStore
	// ImageID is the local image id of a reference, empty when it is not here.
	ImageID func(ctx context.Context, ref string) (string, error)
	Config  func(ctx context.Context) TransferConfig
}

// Variant returns the local reference to send to a server of platform in place of ref, pulling the part
// when it is not here. It is empty when ref itself is right. When the registry cannot serve the part, the
// reference comes with the error, so a caller can tell whether a server already has that part.
// A missing ref is restored too, because desired state knows the image by the main part.
func (d PartDelivery) Variant(ctx context.Context, ref, platform string) (string, error) {
	// ref: 9c7b410936a2
	p, found, err := d.Parts.ImageParts(ctx, ref)
	if err != nil || !found || platform == "" || SamePlatform(platform, p.MainPlatform) {
		return "", err
	}
	want, digest := "", ""
	for have, dg := range p.Parts {
		if SamePlatform(have, platform) {
			want, digest = have, dg
		}
	}
	_, sum, ok := strings.Cut(digest, ":")
	if !ok || len(sum) < 12 {
		return "", nil
	}
	// The digest in the name keeps a rebuild of the same commit from reusing an old part.
	local := PartTag(ref, want) + "-" + sum[:12]
	if err := d.ensure(ctx, p.Ref, digest, local, want); err != nil {
		return local, err
	}
	return local, d.ensure(ctx, p.Ref, p.Parts[p.MainPlatform], ref, p.MainPlatform)
}

// ensure pulls one part by digest under the local reference tag, unless tag is already here.
func (d PartDelivery) ensure(ctx context.Context, registryRef, digest, tag, platform string) error {
	id, err := d.ImageID(ctx, tag)
	if err != nil {
		return fmt.Errorf("build: look up the %s part: %w", platform, err)
	}
	if id != "" {
		return nil
	}
	cfg := d.Config(ctx)
	if digest == "" || !cfg.ready() || cfg.PullPlatform == nil {
		return ErrPartUnavailable
	}
	if err := cfg.PullPlatform(ctx, registryRef, digest, tag, platform); err != nil {
		return fmt.Errorf("build: pull the %s part: %w", platform, err)
	}
	return nil
}
