package imagelife

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/distribution/reference"
	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/verify"
)

const (
	sigstoreBundleTypePrefix = "application/vnd.dev.sigstore.bundle"
	maxReferrerBundles       = 8
)

type referrerIndex struct {
	Manifests []struct {
		Digest       string `json:"digest"`
		ArtifactType string `json:"artifactType"`
	} `json:"manifests"`
}

type bundleManifest struct {
	Layers []struct {
		Digest string `json:"digest"`
	} `json:"layers"`
}

// ReferrerBundles reads the Sigstore bundles attached to ref through the
// registry's OCI referrers API. An empty result means none are attached.
// At most maxReferrerBundles are read so a hostile registry cannot make a
// deploy download without bound.
func (v *Verifier) ReferrerBundles(ctx context.Context, ref string, creds Credentials) ([]verify.SignedEntity, error) {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return nil, fmt.Errorf("parse image reference %q: %w", ref, err)
	}
	digested, ok := named.(reference.Digested)
	if !ok {
		return nil, fmt.Errorf("image %q is not pinned to a digest", ref)
	}
	host := reference.Domain(named)
	if host == "docker.io" {
		host = "registry-1.docker.io"
	}
	repo := reference.Path(named)
	c := &regClient{http: v.HTTP, host: host, repo: repo, creds: creds}
	var idx referrerIndex
	if err := c.getJSON(ctx, "/v2/"+repo+"/referrers/"+digested.Digest().String(), "application/vnd.oci.image.index.v1+json", &idx); err != nil {
		if errors.Is(err, ErrNoSignature) {
			return nil, nil
		}
		return nil, registryErr(err)
	}
	var out []verify.SignedEntity
	for _, m := range idx.Manifests {
		if !strings.HasPrefix(m.ArtifactType, sigstoreBundleTypePrefix) {
			continue
		}
		if len(out) >= maxReferrerBundles {
			break
		}
		b, err := c.readBundle(ctx, m.Digest)
		if err != nil {
			return nil, registryErr(err)
		}
		out = append(out, b)
	}
	return out, nil
}

func (c *regClient) readBundle(ctx context.Context, manifestDigest string) (verify.SignedEntity, error) {
	var m bundleManifest
	if err := c.getJSON(ctx, "/v2/"+c.repo+"/manifests/"+manifestDigest, manifestAccept, &m); err != nil {
		return nil, err
	}
	if len(m.Layers) == 0 {
		return nil, fmt.Errorf("bundle manifest %s has no layer", manifestDigest)
	}
	raw, err := c.getBlob(ctx, m.Layers[0].Digest)
	if err != nil {
		return nil, err
	}
	var b bundle.Bundle
	if err := b.UnmarshalJSON(raw); err != nil {
		return nil, fmt.Errorf("decode sigstore bundle: %w", err)
	}
	return &b, nil
}
