package deploy

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/glincker/levelrail/internal/build"
)

// BuildOnlyRequest builds one image without touching desired state.
type BuildOnlyRequest struct {
	// Type is "dockerfile" (default) or "railpack".
	Type string
	// App places the build under its environment policy, not the image name.
	App           string
	SourceDir     string
	BaseDirectory string
	Dockerfile    string
	Tag           string
	Args          map[string]string
	// CheckBaseImage vets every image the build reads, see Request.CheckBaseImage.
	CheckBaseImage func(ctx context.Context, image string) error
	// PullBase resolves base images at their registry. Always on with CheckBaseImage.
	PullBase bool
}

// BuildOnly runs the same builder deploys use and returns the built tag,
// leaving desired state alone so a pipeline can build, test, and deploy as
// separate steps.
func (p *Pipeline) BuildOnly(ctx context.Context, req BuildOnlyRequest, progress func(build.ProgressEvent)) (string, error) {
	root, err := resolveBuildRoot(req.SourceDir, req.BaseDirectory)
	if err != nil {
		return "", fmt.Errorf("deploy: build only: %w", err)
	}
	ctx = build.WithApp(ctx, req.App)
	guard := Request{CheckBaseImage: req.CheckBaseImage, PullBase: req.PullBase}
	var res *build.Result
	switch req.Type {
	case "", "dockerfile":
		dockerfile := ""
		if req.Dockerfile != "" {
			dockerfile = filepath.Join(root, req.Dockerfile)
			if err := build.EnsureWithin(req.SourceDir, dockerfile); err != nil {
				return "", fmt.Errorf("deploy: build only: dockerfile %q: %w", req.Dockerfile, err)
			}
		}
		if err := guard.checkDockerfile(ctx, dockerfilePathOrDefault(root, dockerfile), req.Args); err != nil {
			return "", fmt.Errorf("deploy: build only: %w", err)
		}
		res, err = p.builder.Build(ctx, build.Request{ContextDir: root, DockerfilePath: dockerfile, RootDir: req.SourceDir, Tag: req.Tag, BuildArgs: req.Args, PullBase: guard.pullBase()}, progress)
	case "railpack":
		res, err = p.buildRailpack(ctx, guard, build.RailpackRequest{SourceDir: root, Tag: req.Tag, CacheID: build.SanitizeCacheID(build.AppFromTag(req.Tag), req.Tag), PullBase: guard.pullBase()}, progress)
		var unsupported *build.UnsupportedProviderError
		if errors.As(err, &unsupported) {
			return "", fmt.Errorf("deploy: build only: railpack detected unsupported provider %q", unsupported.Provider)
		}
	default:
		return "", fmt.Errorf("deploy: build only: unknown build type %q", req.Type)
	}
	if err != nil {
		return "", fmt.Errorf("deploy: build only: %w", err)
	}
	return res.Tag, nil
}
