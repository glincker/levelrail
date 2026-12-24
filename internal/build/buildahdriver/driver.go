// Package buildahdriver is a build.Driver that runs `buildah build` as a child process, for nodes without a Docker daemon.
//
// With a push grant the image is pushed by digest using a 0600 auth file. Without one it is
// copied into the local Docker daemon, only when Config.DockerDaemon is set, else the request
// is refused with build.ErrDriverUnsupported. On a build node (SolveRemote) the image is written as a docker-save tar instead. Railpack, attestations and S3 cache are refused.
// Cancel is SIGTERM to the process group, then SIGKILL after Config.CancelGrace.
package buildahdriver

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/build"
)

// Name is the driver name reported by Describe and used to scope cache ids.
const Name = "buildah"

// Config is how the driver finds and runs Buildah.
type Config struct {
	// Binary is the buildah executable, looked up on PATH when it has no slash.
	Binary string
	// DockerDaemon says a Docker daemon is reachable, which enables image delivery without a push grant.
	DockerDaemon bool
	// Isolation is passed to --isolation when set (chroot, oci or rootless); empty keeps Buildah's default.
	Isolation string
	// CancelGrace is how long SIGTERM gets before the process group is killed.
	CancelGrace time.Duration
	// Platforms overrides the probed host platform list, for tests.
	Platforms []string
}

// Driver runs builds through the buildah binary.
type Driver struct {
	cfg       Config
	platforms []string
	running   atomic.Int64
	// mu is read-held for a whole build and write-held by a prune, so a prune never overlaps a build.
	mu sync.RWMutex
}

var _ build.Driver = (*Driver)(nil)

// New returns a driver, probing the host platform from `buildah info` unless Config.Platforms is set.
func New(ctx context.Context, cfg Config) (*Driver, error) {
	if cfg.Binary == "" {
		cfg.Binary = "buildah"
	}
	if cfg.CancelGrace <= 0 {
		cfg.CancelGrace = defaultCancelGrace
	}
	if err := checkIsolation(cfg.Isolation); err != nil {
		return nil, err
	}
	sweepLoginDirs()
	d := &Driver{cfg: cfg, platforms: cfg.Platforms}
	if d.platforms == nil {
		p, err := probePlatform(ctx, cfg.Binary)
		if err != nil {
			return nil, err
		}
		d.platforms = p
	}
	return d, nil
}

// Describe reports what the Buildah driver can do.
func (d *Driver) Describe() build.DriverInfo {
	return build.DriverInfo{Name: Name, Capabilities: build.DriverCapabilities{
		StageEvents:   true,
		PerStageCache: true,
		Cancel:        true,
		Rootless:      true,
		NeedsDaemon:   false,
		Platforms:     append([]string{}, d.platforms...),
	}}
}

// CacheConfig reports no remote cache backends, layer caching stays in Buildah's own storage.
func (d *Driver) CacheConfig() build.CacheConfig { return build.CacheConfig{} }

// ImageSize is unknown for Buildah storage, so it reports 0.
func (d *Driver) ImageSize(context.Context, string) int64 { return 0 }

// Running reports how many builds still have a process alive.
func (d *Driver) Running() int { return int(d.running.Load()) }

// BuildRailpack is not supported: Railpack needs BuildKit.
func (d *Driver) BuildRailpack(context.Context, build.RailpackRequest, func(build.ProgressEvent)) (*build.Result, error) {
	return nil, fmt.Errorf("%w: railpack builds", build.ErrDriverUnsupported)
}

// Build runs a Dockerfile build and delivers the image to the registry or the local Docker daemon.
func (d *Driver) Build(ctx context.Context, req build.Request, progress func(build.ProgressEvent)) (*build.Result, error) {
	return d.run(ctx, req, req.Platform, nil, progress)
}

// run is Build plus the node path: a non-nil out receives the image as a docker-save tar when there is no push grant.
func (d *Driver) run(ctx context.Context, req build.Request, platform string, out io.Writer, progress func(build.ProgressEvent)) (*build.Result, error) {
	if progress == nil {
		progress = func(build.ProgressEvent) {}
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if err := d.checkRequest(req, out != nil); err != nil {
		return nil, err
	}
	dockerfile := req.DockerfilePath
	if dockerfile == "" {
		dockerfile = filepath.Join(req.ContextDir, "Dockerfile")
	}
	if req.RootDir != "" {
		for _, p := range []string{req.ContextDir, dockerfile} {
			if err := build.EnsureWithin(req.RootDir, p); err != nil {
				return nil, err
			}
		}
	}
	tmp, err := os.MkdirTemp("", "buildah-build-")
	if err != nil {
		return nil, fmt.Errorf("buildah: private temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	secretArgs, err := writeSecrets(tmp, req.Secrets)
	if err != nil {
		return nil, err
	}
	argv, err := buildArgv(req, dockerfile, d.cfg.Isolation, platform, secretArgs)
	if err != nil {
		return nil, err
	}

	mirrorGlobal, mirrorBuild, cleanup, err := mirrorArgs(ctx, d.cfg.Isolation, tmp, progress)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	argv = append(mirrorGlobal, append([]string{argv[0]}, append(mirrorBuild, argv[1:]...)...)...)

	d.mu.RLock()
	defer d.mu.RUnlock()
	start := time.Now()
	rep := newReporter(progress)
	d.running.Add(1)
	defer d.running.Add(-1)
	probeCtx, probeCancel := context.WithTimeout(context.Background(), probeTimeout)
	before := containerIDs(probeCtx, d.cfg.Binary)
	probeCancel()
	err = runProcess(ctx, d.cfg.Binary, argv, rep.stdout(), rep.stderr(), d.cfg.CancelGrace)
	if err != nil {
		rep.fail(err)
		d.removeNewContainers(before)
		return nil, classify(ctx, err, rep.tail())
	}
	rep.exportDone()

	res := &build.Result{Tag: req.Tag}
	if err := d.deliver(ctx, req, tmp, rep, res, out); err != nil {
		return nil, err
	}
	res.Duration = time.Since(start)
	return res, nil
}

func (d *Driver) checkRequest(req build.Request, tarOut bool) error {
	if req.Attest {
		return fmt.Errorf("%w: attestations", build.ErrDriverUnsupported)
	}
	if req.S3Cache != nil {
		return fmt.Errorf("%w: s3 build cache", build.ErrDriverUnsupported)
	}
	if req.Network == build.NetworkBlockPrivate {
		return build.ErrNetworkUnenforceable
	}
	if req.Network == build.NetworkNone && d.cfg.Isolation == "chroot" {
		return fmt.Errorf("%w: build network none needs a namespace isolation, not chroot", build.ErrDriverUnsupported)
	}
	if req.Push == nil && !tarOut && !d.cfg.DockerDaemon {
		return fmt.Errorf("%w: no registry push grant and no docker daemon to load the image into", build.ErrDriverUnsupported)
	}
	return nil
}

func classify(ctx context.Context, err error, tail string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	msg := strings.TrimSpace(tail)
	if msg == "" {
		return fmt.Errorf("buildah: build failed: %w", err)
	}
	return fmt.Errorf("buildah: build failed: %w: %s", err, msg)
}
