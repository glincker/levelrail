package buildahdriver

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"

	"github.com/glincker/levelrail/internal/build"
)

// SolveRemote runs a dispatched Dockerfile build and writes the image as a docker-save tar to out, or pushes it when the request carries a grant.
func (d *Driver) SolveRemote(ctx context.Context, req build.RemoteRequest, out io.Writer, progress func(build.ProgressEvent)) (*build.Result, error) {
	if req.Kind != build.RemoteKindDockerfile {
		return nil, fmt.Errorf("%w: %s builds", build.ErrDriverUnsupported, req.Kind)
	}
	if req.Platform != "" && !slices.Contains(d.platforms, req.Platform) {
		return nil, fmt.Errorf("%w: platform %s, this node builds %v", build.ErrDriverUnsupported, req.Platform, d.platforms)
	}
	dockerfile := ""
	if req.DockerfilePath != "" {
		dockerfile = filepath.Join(req.ContextDir, filepath.FromSlash(req.DockerfilePath))
	}
	return d.run(ctx, build.Request{
		ContextDir: req.ContextDir, DockerfilePath: dockerfile, RootDir: req.ContextDir,
		Tag: req.Tag, Target: req.Target, BuildArgs: req.BuildArgs, NoCache: req.NoCache,
		// The wire has no pull flag: a pulling build is sent as a fresh one.
		PullBase: req.NoCache,
		Network:  req.Network, Push: req.Push,
	}, req.Platform, out, progress)
}
