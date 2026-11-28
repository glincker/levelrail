package kodriver

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/build"
)

// SolveRemote runs a dispatched Go build and writes the image as a tarball to out, or pushes it when the request carries a grant.
func (d *Driver) SolveRemote(ctx context.Context, req build.RemoteRequest, out io.Writer, progress func(build.ProgressEvent)) (*build.Result, error) {
	if req.Kind != build.RemoteKindDockerfile {
		return nil, fmt.Errorf("%w: %s builds", build.ErrDriverUnsupported, req.Kind)
	}
	return d.run(ctx, build.Request{
		ContextDir: req.ContextDir, RootDir: req.ContextDir, DockerfilePath: req.DockerfilePath,
		Tag: req.Tag, Target: req.Target, BuildArgs: req.BuildArgs, NoCache: req.NoCache,
		Network: req.Network, Push: req.Push,
	}, req.Platform, out, progress)
}
