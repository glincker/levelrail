package docker

import (
	"context"
	"errors"
	"fmt"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/registrypin"

	"github.com/moby/moby/api/pkg/authconfig"
	dockerclient "github.com/moby/moby/client"
)

// ImageSource says where ResolveImage got an image's content identity.
type ImageSource string

const (
	// ImageSourcePinned means the reference already carried a digest.
	ImageSourcePinned ImageSource = "pinned"
	// ImageSourceRegistry means the registry answered for the tag.
	ImageSourceRegistry ImageSource = "registry"
	// ImageSourceCache means the registry failed and the local image was used.
	ImageSourceCache ImageSource = "cache"
	// ImageSourceNone means neither the registry nor the local cache knew the tag.
	ImageSourceNone ImageSource = "none"
)

// ErrImageNotFound means the registry has no such tag and no copy is cached.
var ErrImageNotFound = errors.New("image not found")

// ResolvedImage is a floating reference turned into content.
type ResolvedImage struct {
	// Ref is what to create containers from: the input pinned to Digest
	// when a registry digest is known, otherwise the input unchanged.
	Ref string
	// Digest is the registry digest (a manifest list digest for a
	// multi-arch image), empty when only a local image ID is known.
	Digest string
	// LocalID is the local image ID when the image was found only locally.
	LocalID string
	Source  ImageSource
	// RegistryErr is why the registry lookup failed, for Cache and None.
	RegistryErr error
}

// ImageResolver resolves a tag to content at deploy time. requireFresh
// turns a registry failure into an error instead of a cache fallback.
type ImageResolver interface {
	ResolveImage(ctx context.Context, ref string, auth *RegistryAuth, requireFresh bool) (ResolvedImage, error)
}

// ImageInspector reports the local image ID a reference resolves to on the
// node, empty when the image is not present there.
type ImageInspector interface {
	InspectImageID(ctx context.Context, ref string) (string, error)
}

// ImageLayerInspector reports the rootfs layer diff IDs of a local image,
// which are identical across image stores for the same content (unlike the
// image ID). It returns nil when the image is not present.
type ImageLayerInspector interface {
	InspectImageLayers(ctx context.Context, ref string) ([]string, error)
}

// PinImageRef appends digest to ref unless ref already carries one.
func PinImageRef(ref, digest string) string {
	if digest == "" || strings.Contains(ref, "@") {
		return ref
	}
	return ref + "@" + digest
}

// UnpinImageRef strips a trailing "@digest" so a pinned reference can be
// re-resolved (deploy --pull) or shown as its tag.
func UnpinImageRef(ref string) string {
	if i := strings.LastIndex(ref, "@"); i > 0 {
		return ref[:i]
	}
	return ref
}

// ImageDigestOf returns the digest a pinned reference carries, or "".
func ImageDigestOf(ref string) string {
	if i := strings.LastIndex(ref, "@"); i > 0 {
		return ref[i+1:]
	}
	return ""
}

// ResolveImage implements ImageResolver.
func (c *Client) ResolveImage(ctx context.Context, ref string, auth *RegistryAuth, requireFresh bool) (ResolvedImage, error) {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ResolvedImage{}, fmt.Errorf("docker: resolve image %q: %w", ref, err)
	}
	if canonical, ok := named.(reference.Canonical); ok {
		return ResolvedImage{Ref: ref, Digest: canonical.Digest().String(), Source: ImageSourcePinned}, nil
	}

	encoded := ""
	if auth != nil {
		encoded, err = authconfig.Encode(auth.authConfig())
		if err != nil {
			return ResolvedImage{}, fmt.Errorf("docker: resolve image %q: encode auth: %w", ref, err)
		}
	}
	from, mirrored := mirrorFrom(ctx, ref, auth)
	if mirrored {
		encoded = ""
		if a := mirrorAuth(ctx, from); a != nil {
			if encoded, err = authconfig.Encode(a.authConfig()); err != nil {
				return ResolvedImage{}, fmt.Errorf("docker: resolve image %q: encode auth: %w", ref, err)
			}
		}
	}
	info, regErr := c.cli.DistributionInspect(ctx, from, dockerclient.DistributionInspectOptions{EncodedRegistryAuth: encoded})
	if regErr == nil && info.Descriptor.Digest != "" {
		d := info.Descriptor.Digest.String()
		return ResolvedImage{Ref: PinImageRef(ref, d), Digest: d, Source: ImageSourceRegistry}, nil
	}
	if regErr == nil {
		regErr = fmt.Errorf("registry returned no digest")
	}
	if requireFresh && engineLacksDistribution(regErr) {
		// Podman has no /distribution endpoint, so a fresh resolve is the engine's own pull.
		d, perr := c.pullForDigest(ctx, named, ref, auth)
		if perr != nil {
			return ResolvedImage{}, fmt.Errorf("docker: resolve image %q from registry: %w", ref, perr)
		}
		return ResolvedImage{Ref: PinImageRef(ref, d), Digest: d, Source: ImageSourceRegistry}, nil
	}
	if requireFresh {
		return ResolvedImage{}, fmt.Errorf("docker: resolve image %q from registry: %w", ref, regErr)
	}

	local, err := c.inspectImage(ctx, ref)
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			if registrySaysMissing(regErr) {
				return ResolvedImage{}, fmt.Errorf("docker: %w: %q is not in its registry and not cached locally: %w", ErrImageNotFound, ref, regErr)
			}
			return ResolvedImage{Ref: ref, Source: ImageSourceNone, RegistryErr: regErr}, nil
		}
		return ResolvedImage{}, fmt.Errorf("docker: resolve image %q: inspect local: %w", ref, err)
	}
	if d := localDigest(ctx, named, local.RepoDigests); d != "" {
		return ResolvedImage{Ref: PinImageRef(ref, d), Digest: d, Source: ImageSourceCache, RegistryErr: regErr}, nil
	}
	return ResolvedImage{Ref: ref, LocalID: local.ID, Source: ImageSourceCache, RegistryErr: regErr}, nil
}

// engineLacksDistribution is true when the engine answered that the
// distribution endpoint does not exist, as Podman does.
func engineLacksDistribution(err error) bool {
	m := strings.ToLower(err.Error())
	if strings.Contains(m, "not supported") || strings.Contains(m, "page not found") {
		return true
	}
	// Podman 5 answers a bare text/plain "Not Found" for every /distribution path.
	return bareNotFound(m)
}

// bareNotFound is true for the daemon's contentless 404 text.
func bareNotFound(lowerMsg string) bool {
	m := strings.TrimSpace(strings.TrimPrefix(lowerMsg, "error response from daemon:"))
	return m == "not found"
}

// pullForDigest pulls ref through the engine and returns the digest it landed with.
func (c *Client) pullForDigest(ctx context.Context, named reference.Named, ref string, auth *RegistryAuth) (string, error) {
	if err := c.ensureImage(ctx, ref, auth, true, nil); err != nil {
		if cerrdefs.IsNotFound(err) || registrySaysMissing(err) {
			return "", fmt.Errorf("%w: %q: %w", ErrImageNotFound, ref, err)
		}
		return "", err
	}
	local, err := c.inspectImage(ctx, ref)
	if err != nil {
		return "", fmt.Errorf("inspect pulled image: %w", err)
	}
	d := localDigest(ctx, named, local.RepoDigests)
	if d == "" {
		return "", errors.New("the engine reported no repo digest for the pulled image")
	}
	return d, nil
}

// registrySaysMissing reports a definitive "no such tag" answer, as opposed
// to an unreachable registry or an engine that lacks the distribution
// endpoint (Podman answers 404 "not supported"), which a node can still pull from.
func registrySaysMissing(err error) bool {
	m := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.ToLower(err.Error()), "error response from daemon:")))
	if strings.Contains(m, "not supported") || strings.Contains(m, "page not found") || bareNotFound(m) {
		return false
	}
	// A private registry answers a credential-less lookup with 401 or a masked
	// "not found"; that says nothing about the manifest.
	for _, w := range []string{"unauthorized", "denied", "authentication required", "authorization", "forbidden"} {
		if strings.Contains(m, w) {
			return false
		}
	}
	if cerrdefs.IsNotFound(err) {
		return true
	}
	return strings.Contains(m, "manifest unknown") || strings.Contains(m, "not found")
}

// localDigest also accepts the repo digest recorded under the mirror name.
func localDigest(ctx context.Context, named reference.Named, repoDigests []string) string {
	if d := repoDigestFor(named, repoDigests); d != "" {
		return d
	}
	if to, ok := registrypin.Current(ctx).Rewrite(named.String()); ok {
		if m, err := reference.ParseNormalizedNamed(to); err == nil {
			return repoDigestFor(m, repoDigests)
		}
	}
	return ""
}

// RepoDigestFor returns the repo@digest entry of the repository ref names, "" when none does:
// one image id can carry other repositories' entries, such as another app's rollback copy.
func RepoDigestFor(ref string, repoDigests []string) string {
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return ""
	}
	for _, rd := range repoDigests {
		repo, _, ok := strings.Cut(rd, "@")
		if !ok {
			continue
		}
		if other, err := reference.ParseNormalizedNamed(repo); err == nil && other.Name() == named.Name() {
			return rd
		}
	}
	return ""
}

// repoDigestFor picks the digest of the repo digest entry matching named.
func repoDigestFor(named reference.Named, repoDigests []string) string {
	for _, rd := range repoDigests {
		parsed, err := reference.ParseNormalizedNamed(rd)
		if err != nil {
			continue
		}
		canonical, ok := parsed.(reference.Canonical)
		if ok && parsed.Name() == named.Name() {
			return canonical.Digest().String()
		}
	}
	return ""
}

// InspectImageID implements ImageInspector.
func (c *Client) InspectImageID(ctx context.Context, ref string) (string, error) {
	resp, err := c.inspectImage(ctx, ref)
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return "", nil
		}
		return "", fmt.Errorf("docker: inspect image %q: %w", ref, err)
	}
	return resp.ID, nil
}

// ImageConfigInspector reports a local image's Env entries and the build
// commands from its history. found is false when the image is not local.
type ImageConfigInspector interface {
	InspectImageConfig(ctx context.Context, ref string) (env, history []string, found bool, err error)
}

// InspectImageConfig implements ImageConfigInspector.
func (c *Client) InspectImageConfig(ctx context.Context, ref string) (env, history []string, found bool, err error) {
	resp, err := c.inspectImage(ctx, ref)
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return nil, nil, false, nil
		}
		return nil, nil, false, fmt.Errorf("docker: inspect image config %q: %w", ref, err)
	}
	if resp.Config != nil {
		env = resp.Config.Env
	}
	items, err := c.cli.ImageHistory(ctx, ref)
	if err != nil {
		return nil, nil, false, fmt.Errorf("docker: image history %q: %w", ref, err)
	}
	for _, it := range items.Items {
		history = append(history, it.CreatedBy)
	}
	return env, history, true, nil
}

// InspectImageLayers implements ImageLayerInspector.
func (c *Client) InspectImageLayers(ctx context.Context, ref string) ([]string, error) {
	resp, err := c.inspectImage(ctx, ref)
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("docker: inspect image layers %q: %w", ref, err)
	}
	return resp.RootFS.Layers, nil
}

// ImageIdentityMatches reports whether requested names the same image source as
// current: same repository, no conflicting tag or digest. A moving digest behind an
// unchanged floating reference still matches; a different repository never does.
func ImageIdentityMatches(current, requested string) bool {
	if current == requested {
		return true
	}
	c, cerr := reference.ParseNormalizedNamed(current)
	r, rerr := reference.ParseNormalizedNamed(requested)
	if cerr != nil || rerr != nil || c.Name() != r.Name() {
		return false
	}
	ct, rt := tagOf(c), tagOf(r)
	if ct != "" && rt != "" && ct != rt {
		return false
	}
	cd, rd := ImageDigestOf(current), ImageDigestOf(requested)
	return cd == "" || rd == "" || cd == rd
}

func tagOf(n reference.Named) string {
	if t, ok := n.(reference.Tagged); ok {
		return t.Tag()
	}
	return ""
}

// ErrImageSignature is wrapped by every image signature refusal (imagesig.ErrInvalid).
var ErrImageSignature = errors.New("image_signature_invalid")

type imageProjectKey struct{}

// WithImageProject names the project whose image policy applies to a check.
func WithImageProject(ctx context.Context, projectID string) context.Context {
	if projectID == "" {
		return ctx
	}
	return context.WithValue(ctx, imageProjectKey{}, projectID)
}

// ImageProjectFrom returns the project set by WithImageProject, or "".
func ImageProjectFrom(ctx context.Context) string {
	id, _ := ctx.Value(imageProjectKey{}).(string)
	return id
}
