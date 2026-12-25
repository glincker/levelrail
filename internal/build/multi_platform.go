package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
)

// ErrMultiPlatformRegistry means the registry cannot take the parts of a multi-platform image.
var ErrMultiPlatformRegistry = errors.New("build: one image for Intel and ARM servers needs the built-in registry, and builds cannot push to it now. Turn the registry on under Settings, Registry and set build.transfer_mode to registry, or turn the option off in the app's build settings")

// ErrMultiPlatformEngine means the build driver cannot push a part of a multi-platform image.
var ErrMultiPlatformEngine = errors.New("build: this build engine cannot build one image for Intel and ARM servers, set build.driver to buildkit or turn the option off in the app's build settings")

// multiPlatforms are the CPU types one image can be built for.
var multiPlatforms = []string{"linux/amd64", "linux/arm64"}

// MultiPlatforms lists the os/arch values a multi-platform image may hold.
func MultiPlatforms() []string { return slices.Clone(multiPlatforms) }

// ValidatePlatforms accepts no platform (build for the app's server) or two or more supported ones.
func ValidatePlatforms(platforms []string) error {
	// ref: 3d7dcbfb4ba5
	for i, p := range platforms {
		if !slices.Contains(multiPlatforms, p) {
			return fmt.Errorf("platform %q is not supported, use %s", p, strings.Join(multiPlatforms, " and "))
		}
		if slices.Contains(platforms[:i], p) {
			return fmt.Errorf("platform %q is listed twice", p)
		}
	}
	if len(platforms) == 1 {
		return fmt.Errorf("list %s, or none to build for the app's own server; to pin one, set runtime.platform", strings.Join(multiPlatforms, " and "))
	}
	return nil
}

type partKey struct{}

// withPart marks a build as one platform of a multi-platform image: it is pushed to the registry and not loaded here.
func withPart(ctx context.Context, platform string) context.Context {
	return context.WithValue(ctx, partKey{}, platform)
}

func partFrom(ctx context.Context) string {
	p, _ := ctx.Value(partKey{}).(string)
	return p
}

// PartTag is the tag one platform of a multi-platform image is pushed under.
func PartTag(tag, platform string) string {
	return tag + "-" + strings.ReplaceAll(platform, "/", "-")
}

// ImageParts is what a finished multi-platform build left in the registry.
type ImageParts struct {
	Tag          string
	App          string
	Ref          string
	Digest       string
	MainPlatform string
	// Parts maps an os/arch to its manifest digest.
	Parts map[string]string
}

// PartStore remembers which parts an image tag holds.
type PartStore interface {
	SaveImageParts(ctx context.Context, p ImageParts) error
	ImageParts(ctx context.Context, tag string) (p ImageParts, found bool, err error)
	DeleteImageParts(ctx context.Context, tag string) error
}

// MultiPlatform builds one image for several CPU types: each part goes through inner, so it is placed,
// queued and limited like any build, then the registry gets one index over all parts.
type MultiPlatform struct {
	inner  Builder
	router *Router
	parts  PartStore
}

// NewMultiPlatform wraps inner, whose placement and pushes are done by router.
func NewMultiPlatform(inner Builder, router *Router, parts PartStore) *MultiPlatform {
	return &MultiPlatform{inner: inner, router: router, parts: parts}
}

// Build implements the deploy pipeline's ImageBuilder.
func (m *MultiPlatform) Build(ctx context.Context, req Request, progress func(ProgressEvent)) (*Result, error) {
	platforms := m.platforms(ctx, req.Platforms, progress)
	req.Platforms = nil
	if len(platforms) == 0 {
		res, err := m.inner.Build(ctx, req, progress)
		return m.forgetParts(ctx, req.Tag, res, err)
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	return m.run(ctx, req.Tag, platforms, progress, func(ctx context.Context, platform string, progress func(ProgressEvent)) (*Result, error) {
		part := req
		part.Tag = PartTag(req.Tag, platform)
		part.CacheID = partCacheID(req.cacheID(), platform)
		// A pushed part returns no tar, so there is no attestation to read back.
		part.Attest = false
		return m.inner.Build(ctx, part, progress)
	})
}

// BuildRailpack implements the deploy pipeline's ImageBuilder.
func (m *MultiPlatform) BuildRailpack(ctx context.Context, req RailpackRequest, progress func(ProgressEvent)) (*Result, error) {
	platforms := m.platforms(ctx, req.Platforms, progress)
	req.Platforms = nil
	if len(platforms) == 0 {
		res, err := m.inner.BuildRailpack(ctx, req, progress)
		return m.forgetParts(ctx, req.Tag, res, err)
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	return m.run(ctx, req.Tag, platforms, progress, func(ctx context.Context, platform string, progress func(ProgressEvent)) (*Result, error) {
		part := req
		part.Tag = PartTag(req.Tag, platform)
		part.CacheID = partCacheID(SanitizeCacheID(req.CacheID, req.Tag), platform)
		return m.inner.BuildRailpack(ctx, part, progress)
	})
}

// forgetParts drops the parts of tag once a single-type build replaced it. A failed build keeps them, since
// the running release still needs them.
func (m *MultiPlatform) forgetParts(ctx context.Context, tag string, res *Result, err error) (*Result, error) {
	if err != nil {
		return nil, err
	}
	if err := m.parts.DeleteImageParts(ctx, tag); err != nil {
		return nil, err
	}
	return res, nil
}

// partCacheID keeps the parts from overwriting each other's build cache.
func partCacheID(id, platform string) string {
	return id + "-" + strings.ReplaceAll(platform, "/", "-")
}

// platforms is what to build, nil for a normal build. A platform pinned in the app spec wins.
func (m *MultiPlatform) platforms(ctx context.Context, want []string, progress func(ProgressEvent)) []string {
	pinned := PlatformFrom(ctx)
	if len(want) == 0 || pinned == "" {
		return want
	}
	if progress != nil {
		progress(ProgressEvent{Step: "platforms", Stream: "stderr",
			Log: "runtime.platform pins " + pinned + ", so the image is built for that CPU type only"})
	}
	return nil
}

func (m *MultiPlatform) run(ctx context.Context, tag string, platforms []string, progress func(ProgressEvent), build func(context.Context, string, func(ProgressEvent)) (*Result, error)) (*Result, error) {
	if err := ValidatePlatforms(platforms); err != nil {
		return nil, fmt.Errorf("build: %w", err)
	}
	start := time.Now()
	cfg, err := m.router.publishConfig(ctx)
	if err != nil {
		return nil, err
	}
	progress = lockedProgress(progress)
	progress(ProgressEvent{Step: "platforms", Stream: "stdout", Log: "building one image for " + strings.Join(platforms, " and ")})

	results := make([]*Result, len(platforms))
	eg, egCtx := errgroup.WithContext(ctx)
	for i, p := range platforms {
		eg.Go(func() error {
			res, err := build(withPart(egCtx, p), p, partProgress(progress, p))
			if err != nil {
				return fmt.Errorf("build: %s part: %w", p, err)
			}
			results[i] = res
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return nil, err
	}

	parts := ImageParts{Tag: tag, App: AppFor(ctx, tag), Ref: cfg.RegistryHost + "/" + tag, MainPlatform: mainPlatform(platforms), Parts: map[string]string{}}
	for i, p := range platforms {
		parts.Parts[p] = results[i].Digest
	}
	if parts.Digest, err = publishIndex(ctx, cfg, parts.Ref, platforms, parts.Parts); err != nil {
		return nil, err
	}
	progress(ProgressEvent{Step: "platforms", Stream: "stdout", Log: "published " + parts.Ref + " for " + strings.Join(platforms, " and ")})
	if err := cfg.PullPlatform(ctx, parts.Ref, parts.Parts[parts.MainPlatform], tag, parts.MainPlatform); err != nil {
		return nil, fmt.Errorf("build: pull the %s part: %w", parts.MainPlatform, err)
	}
	if err := m.parts.SaveImageParts(ctx, parts); err != nil {
		return nil, err
	}

	res := &Result{Tag: tag, Duration: time.Since(start), Digest: parts.Digest, BuilderNodeID: partBuilders(results)}
	if res.BuilderNodeID != "" {
		res.BuilderTrust = TrustServer
		m.record(ctx, parts, res)
	}
	return res, nil
}

// record signs the index for the servers that built it. Parts come from server tier builders only, so a missing record is not fatal.
func (m *MultiPlatform) record(ctx context.Context, parts ImageParts, res *Result) {
	if m.router.recorder == nil {
		return
	}
	id, err := m.router.recorder(ctx, RecordInput{App: parts.App, Ref: parts.Ref, Tag: parts.Tag, Digest: parts.Digest, BuilderNode: res.BuilderNodeID, BuilderTrust: TrustServer})
	if err != nil {
		m.router.logger.Warn("build: signed record skipped", slog.String("tag", parts.Tag), slog.String("error", err.Error()))
		return
	}
	res.RecordID = id
}

// partBuilders joins the distinct remote builders, empty when the control plane built every part. A joined
// value matches no single node in an allow-list, so a policy that names nodes refuses a mixed image.
func partBuilders(results []*Result) string {
	var ids []string
	for _, r := range results {
		if r.BuilderNodeID != "" && !slices.Contains(ids, r.BuilderNodeID) {
			ids = append(ids, r.BuilderNodeID)
		}
	}
	return strings.Join(ids, ",")
}

// mainPlatform is the part the control plane keeps in its own image store: its own CPU type when listed.
func mainPlatform(platforms []string) string {
	for _, p := range platforms {
		if SamePlatform(p, HostPlatform()) {
			return p
		}
	}
	return platforms[0]
}

func lockedProgress(progress func(ProgressEvent)) func(ProgressEvent) {
	if progress == nil {
		return func(ProgressEvent) {}
	}
	var mu sync.Mutex
	return func(ev ProgressEvent) {
		mu.Lock()
		defer mu.Unlock()
		progress(ev)
	}
}

// partProgress names the platform the way BuildKit does, "[linux/arm64 builder 2/5] RUN ...", so stage parsing still works.
func partProgress(progress func(ProgressEvent), platform string) func(ProgressEvent) {
	return func(ev ProgressEvent) {
		if rest, ok := strings.CutPrefix(ev.Step, "["); ok {
			ev.Step = "[" + platform + " " + rest
		} else {
			ev.Step = strings.TrimSpace("[" + platform + "] " + ev.Step)
		}
		progress(ev)
	}
}

// partBuilder is a local driver that can push an image instead of loading it.
type partBuilder interface {
	BuildPushed(ctx context.Context, req Request, progress func(ProgressEvent)) (*Result, error)
	BuildRailpackPushed(ctx context.Context, req RailpackRequest, progress func(ProgressEvent)) (*Result, error)
}

// BuildPushed is Build for a request with a push grant: nothing is loaded into this node's image store.
func (c *Client) BuildPushed(ctx context.Context, req Request, progress func(ProgressEvent)) (*Result, error) {
	if err := c.checkEngine(ctx); err != nil {
		return nil, err
	}
	if err := checkDiskSpace(req.ContextDir, c.cache.Dir); err != nil {
		return nil, err
	}
	return c.solveDockerfile(ctx, req, c.cache, io.Discard, progress)
}

// BuildRailpackPushed is BuildRailpack for a request with a push grant.
func (c *Client) BuildRailpackPushed(ctx context.Context, req RailpackRequest, progress func(ProgressEvent)) (*Result, error) {
	if err := c.checkEngine(ctx); err != nil {
		return nil, err
	}
	if err := checkDiskSpace(req.SourceDir); err != nil {
		return nil, err
	}
	return c.solveRailpack(ctx, req, io.Discard, progress)
}

// publishConfig returns the live registry config, or ErrMultiPlatformRegistry when parts cannot be pushed.
func (r *Router) publishConfig(ctx context.Context) (TransferConfig, error) {
	if r.transfer == nil {
		return TransferConfig{}, ErrMultiPlatformRegistry
	}
	cfg := r.transfer(ctx)
	if !cfg.ready() || cfg.Exchange == nil || cfg.PullPlatform == nil {
		return TransferConfig{}, ErrMultiPlatformRegistry
	}
	return cfg, nil
}

// partNodes keeps the servers that may build a part: trusted, permanent and able to push to the registry.
func (r *Router) partNodes(nodes []NodeInfo) []NodeInfo {
	pc, canPush := r.remote.(PushCapable)
	return filterNodes(nodes, func(n NodeInfo) bool {
		return n.Local || (canPush && !n.Elastic && n.tier() == TrustServer && pc.NodeSupportsBuildPush(n.ID))
	})
}

// dispatchPart builds one platform on nodeID. There is no tar fallback, since the index needs the part in the registry.
func (r *Router) dispatchPart(ctx context.Context, nodeID string, req RemoteRequest, progress func(ProgressEvent)) (*Result, error) {
	cfg, err := r.publishConfig(ctx)
	if err != nil {
		return nil, err
	}
	return r.dispatchRegistry(ctx, nodeID, req, cfg, progress)
}

// pushLocal builds one platform on the control plane and pushes it with a token for this job only.
func (r *Router) pushLocal(ctx context.Context, tag, cacheID string, solve func(partBuilder, *PushGrant) (*Result, error)) (*Result, error) {
	b, ok := r.local.(partBuilder)
	if !ok {
		return nil, ErrMultiPlatformEngine
	}
	cfg, err := r.publishConfig(ctx)
	if err != nil {
		return nil, err
	}
	ref := cfg.RegistryHost + "/" + tag
	repo, name, err := SplitRef(ref)
	if err != nil {
		return nil, err
	}
	cacheRepo := cacheRepoFull(r.local.CacheConfig().ForApp(SanitizeCacheID(cacheID, tag)), cfg.RegistryHost)
	token, err := cfg.Issuer.IssueWithCache(repo, name, cacheRepo, cfg.TokenTTL)
	if err != nil {
		return nil, err
	}
	defer cfg.Issuer.Revoke(token)
	res, err := solve(b, &PushGrant{Ref: ref, Token: token, Insecure: cfg.Insecure})
	if err != nil {
		return nil, err
	}
	if err := VerifyPushedDigest(ctx, cfg.Verifier, ref, res.Digest); err != nil {
		return nil, err
	}
	return res, nil
}
