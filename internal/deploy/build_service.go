package deploy

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/glincker/levelrail/internal/build"
)

// BuildService builds one Dockerfile service through the same scan, builder,
// record and supply chain gates as Deploy, but saves no desired state: the
// compose deploy applies the returned image itself.
func (p *Pipeline) BuildService(ctx context.Context, req Request, progress func(build.ProgressEvent)) (ImageResolution, error) {
	// ref: abf46076ff45
	fail := func(err error) (ImageResolution, error) {
		return ImageResolution{}, fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	if err := p.checkSpendGuard(ctx, req); err != nil {
		return ImageResolution{}, err
	}
	root, err := resolveBuildRoot(req.SourceDir, req.Service.Build.BaseDirectory)
	if err != nil {
		return fail(err)
	}
	dockerfile := ""
	if req.Service.Build.Path != "" {
		dockerfile = filepath.Join(root, req.Service.Build.Path)
	}
	if err := build.EnsureWithin(req.SourceDir, dockerfilePathOrDefault(root, dockerfile)); err != nil {
		return fail(fmt.Errorf("dockerfile: %w", err))
	}
	if err := p.scanSecrets(ctx, req); err != nil {
		return ImageResolution{}, err
	}
	if err := req.checkDockerfile(ctx, dockerfilePathOrDefault(root, dockerfile), req.Service.Build.Args); err != nil {
		return fail(err)
	}
	ctx = build.WithApp(build.WithAttempt(ctx, req.AttemptID), req.ServiceName)
	if r := req.Service.Runtime; r != nil {
		if err := r.Validate(); err != nil {
			return fail(err)
		}
		ctx = build.WithPlatform(ctx, r.Platform)
	}
	tag := req.ImageRepo + ":" + req.CommitSHA
	args := req.Service.Build.Args
	emitBuildEnvKeys(progress, "dockerfile", args, 0)
	settings := buildSettingsHash("dockerfile", filepath.Join(req.Service.Build.BaseDirectory, req.Service.Build.Path), req.Target, sortedPairs(args), p.platformKey(ctx, req.ServiceName))
	res, reused := p.reusableBuild(ctx, tag, settings, req.NoCache, false)
	if !reused {
		cache, cacheProgress, cacheDone := p.prepareBuildCache(ctx, req.ServiceName, progress)
		res, err = p.builder.Build(ctx, build.Request{
			ContextDir: root, DockerfilePath: dockerfile, RootDir: req.SourceDir, Tag: tag, BuildArgs: args,
			S3Cache: cache, Attest: p.attest, NoCache: req.NoCache, Target: req.Target, CacheID: railpackCacheID(ctx, req, tag),
			PullBase: req.pullBase(),
		}, cacheProgress)
		cacheDone()
		if err != nil {
			return ImageResolution{}, buildFailure(req.ServiceName, err)
		}
		p.rememberBuild(ctx, res, settings)
	}
	if p.buildGate != nil {
		if err := p.buildGate.CheckBuild(ctx, req.ServiceName, req.AttemptID, res.RecordID, res.Digest, res.BuilderTrust, res.BuilderNodeID); err != nil {
			return fail(err)
		}
	}
	if p.supplyChain != nil {
		if err := p.supplyChain.AfterBuild(ctx, req.ServiceName, req.AttemptID, res.Attestations); err != nil {
			return fail(err)
		}
	}
	out := p.buildResolution(ctx, res.Tag, res.ExporterResponse)
	p.recordLocalBuild(ctx, req.ServiceName, res.Tag, out.Digest, res)
	return out, nil
}

// checkDockerfile vets every image a Dockerfile this server does not trust reads. It is a no-op without CheckBaseImage.
func (r Request) checkDockerfile(ctx context.Context, dockerfile string, args map[string]string) error {
	if r.CheckBaseImage == nil {
		return nil
	}
	images, err := build.ExternalImages(dockerfile, args)
	if err != nil {
		return err
	}
	return r.checkImages(ctx, images)
}

func (r Request) checkImages(ctx context.Context, images []string) error {
	for _, image := range images {
		if err := r.CheckBaseImage(ctx, image); err != nil {
			return err
		}
	}
	return nil
}

// pullBase forces the registry for untrusted source: a base image can carry ONBUILD triggers
// that name local images, which no check here sees.
func (r Request) pullBase() bool { return r.PullBase || r.CheckBaseImage != nil }
