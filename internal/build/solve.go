package build

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	bkclient "github.com/moby/buildkit/client"
	"github.com/moby/buildkit/session/secrets/secretsprovider"
	"github.com/tonistiigi/fsutil"

	"github.com/glincker/levelrail/internal/docker"
)

// builtLabelValue is the docker.ImageBuiltLabel value. A build without an instance
// still sets it, so an id inherited from a base image never claims the result.
func builtLabelValue(instanceID string) string {
	if instanceID == "" {
		return "unknown"
	}
	return instanceID
}

// newSolveOpt turns a Request into the SolveOpt BuildKit's client needs.
// It uses the dockerfile.v0 frontend so any plain Dockerfile is accepted,
// per the declarative app spec's build config, and an exporter of type
// "docker", which produces a
// `docker save`-style tar stream on out. The caller is responsible for
// loading that stream into the local image store via the Docker Engine
// API's /images/load endpoint (see loadImage in build.go); this keeps the
// whole path CLI-free, in contrast to BuildKit's own
// build-using-dockerfile example, which shells out to `docker load`.
//
// cache, when non-empty (CacheConfig.empty), wires every backend it
// configures as both import and export: every build tries to reuse
// whatever the previous build left in each configured backend, then
// updates it. A zero-value cache disables caching for this build
// entirely, not an empty-but-present cache.
func newSolveOpt(ctx context.Context, req Request, cache CacheConfig, out io.WriteCloser) (*bkclient.SolveOpt, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}

	dockerfilePath := req.dockerfilePath()

	if req.RootDir != "" {
		for _, p := range []string{req.ContextDir, dockerfilePath} {
			if err := EnsureWithin(req.RootDir, p); err != nil {
				return nil, fmt.Errorf("build: %w", err)
			}
		}
	}

	contextFS, err := fsutil.NewFS(req.ContextDir)
	if err != nil {
		return nil, fmt.Errorf("build: invalid context dir %q: %w", req.ContextDir, err)
	}
	dockerfileFS, err := fsutil.NewFS(filepath.Dir(dockerfilePath))
	if err != nil {
		return nil, fmt.Errorf("build: invalid dockerfile dir for %q: %w", dockerfilePath, err)
	}

	attrs := map[string]string{
		"filename": filepath.Base(dockerfilePath),
	}
	if req.Target != "" {
		attrs["target"] = req.Target
	}
	if req.Platform != "" {
		attrs["platform"] = req.Platform
	}
	if req.NoCache {
		attrs["no-cache"] = ""
	}
	if req.PullBase {
		attrs["image-resolve-mode"] = "pull"
	}
	if req.Attest {
		attrs["attest:sbom"] = ""
		attrs["attest:provenance"] = "mode=min"
	}
	if req.CgroupParent != "" {
		attrs["cgroup-parent"] = req.CgroupParent
	}
	force, set, err := req.Network.forceNetworkAttr()
	if err != nil {
		return nil, err
	}
	if set {
		if err := req.Network.checkFrontend(dockerfilePath, req.BuildArgs); err != nil {
			return nil, err
		}
		attrs["force-network-mode"] = force
	}
	for k, v := range req.BuildArgs {
		attrs["build-arg:"+k] = v
	}
	attrs["label:"+docker.ImageBuiltLabel] = builtLabelValue(req.InstanceID)

	opt := &bkclient.SolveOpt{
		Frontend:      "dockerfile.v0",
		FrontendAttrs: attrs,
		LocalMounts: map[string]fsutil.FS{
			"context":    contextFS,
			"dockerfile": dockerfileFS,
		},
		Exports: []bkclient.ExportEntry{
			{
				Type: bkclient.ExporterDocker,
				Attrs: map[string]string{
					"name": req.Tag,
				},
				Output: func(map[string]string) (io.WriteCloser, error) {
					return out, nil
				},
			},
		},
	}

	if err := applyPush(ctx, opt, req.Push, cache); err != nil {
		return nil, err
	}
	if req.Push == nil {
		applyCacheAuth(ctx, opt, req.CacheAuth, cache)
	}
	applyImageMirror(ctx, opt, dockerfilePath, req.BuildArgs)
	if len(req.Secrets) > 0 {
		opt.Session = append(opt.Session, secretsprovider.FromMap(req.Secrets))
	}

	// cache.entries() is called unconditionally, not gated on
	// cache.empty(): an inconsistent config (e.g. RegistryInsecure set
	// with no RegistryRef) must fail loudly here even though it has no
	// Dir or RegistryRef of its own to build entries from, rather than
	// silently building without caching because "empty" and "invalid"
	// got conflated.
	imports, exports, err := cache.entries()
	if err != nil {
		return nil, fmt.Errorf("build: cache config: %w", err)
	}
	opt.CacheImports = imports
	opt.CacheExports = exports

	return opt, nil
}
