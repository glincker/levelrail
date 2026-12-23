// Package kodriver is a build.Driver that runs `ko build` as a child process for Go apps with no Dockerfile.
//
// ko needs no daemon and no root: it compiles the Go main package and layers it on a base image.
// A push grant pushes by digest using a 0600 auth config; without one the image is loaded into the
// local Docker daemon (only when Config.DockerDaemon is set) or, on a build node, written as a tarball.
// Anything that is not a Go module, or that carries a Dockerfile, is refused with an UnusableError.
package kodriver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/build"
)

// Name is the driver name reported by Describe and used to scope cache ids.
const Name = "ko"

// Config is how the driver finds and runs ko.
type Config struct {
	// Binary is the ko executable, looked up on PATH when it has no slash.
	Binary string
	// DockerDaemon says a Docker daemon is reachable, which enables image delivery without a push grant.
	DockerDaemon bool
	// CancelGrace is how long SIGTERM gets before the process group is killed.
	CancelGrace time.Duration
	// Platforms is the os/arch list ko may target; empty means linux/amd64 and linux/arm64, since Go cross compiles.
	Platforms []string
}

// Driver runs builds through the ko binary.
type Driver struct {
	cfg       Config
	platforms []string
	running   atomic.Int64
}

var _ build.Driver = (*Driver)(nil)

// UnusableError says ko cannot take this build or this host, and carries the FallbackKind a caller records.
type UnusableError struct {
	Kind   build.FallbackKind
	Reason string
}

func (e *UnusableError) Error() string { return "ko: " + e.Reason }

// Is makes an UnusableError match build.ErrDriverUnsupported.
func (e *UnusableError) Is(target error) bool { return target == build.ErrDriverUnsupported }

// KindOf returns the FallbackKind of err when it is an UnusableError, else FallbackNone.
func KindOf(err error) build.FallbackKind {
	var u *UnusableError
	if errors.As(err, &u) {
		return u.Kind
	}
	return build.FallbackNone
}

// New returns a driver, failing closed with an UnusableError when ko or the Go toolchain is missing or too old.
func New(ctx context.Context, cfg Config) (*Driver, error) {
	if cfg.Binary == "" {
		cfg.Binary = "ko"
	}
	if cfg.CancelGrace <= 0 {
		cfg.CancelGrace = defaultCancelGrace
	}
	if _, err := Check(ctx, cfg.Binary); err != nil {
		return nil, err
	}
	platforms := cfg.Platforms
	if platforms == nil {
		platforms = []string{"linux/amd64", "linux/arm64"}
	}
	return &Driver{cfg: cfg, platforms: platforms}, nil
}

// Describe reports what the ko driver can do: no per stage cache, platforms are the ones --platform may name.
func (d *Driver) Describe() build.DriverInfo {
	return build.DriverInfo{Name: Name, Capabilities: build.DriverCapabilities{
		StageEvents:   true,
		PerStageCache: false,
		Cancel:        true,
		Rootless:      true,
		NeedsDaemon:   false,
		Platforms:     append([]string{}, d.platforms...),
	}}
}

// CacheConfig reports no remote cache backends, the Go build cache stays on the host.
func (d *Driver) CacheConfig() build.CacheConfig { return build.CacheConfig{} }

// ImageSize is unknown without a daemon, so it reports 0.
func (d *Driver) ImageSize(context.Context, string) int64 { return 0 }

// Running reports how many builds still have a process alive.
func (d *Driver) Running() int { return int(d.running.Load()) }

// BuildRailpack is not supported: Railpack needs BuildKit.
func (d *Driver) BuildRailpack(context.Context, build.RailpackRequest, func(build.ProgressEvent)) (*build.Result, error) {
	return nil, fmt.Errorf("%w: railpack builds", build.ErrDriverUnsupported)
}

// Build compiles the Go main package of the context and delivers the image to the registry or the local Docker daemon.
func (d *Driver) Build(ctx context.Context, req build.Request, progress func(build.ProgressEvent)) (*build.Result, error) {
	return d.run(ctx, req, req.Platform, nil, progress)
}

// defaultPlatform is the host architecture when ko may target it, else the first allowed platform.
func (d *Driver) defaultPlatform() string {
	host := "linux/" + runtime.GOARCH
	if slices.Contains(d.platforms, host) || len(d.platforms) == 0 {
		return host
	}
	return d.platforms[0]
}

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
	if req.RootDir != "" {
		if err := build.EnsureWithin(req.RootDir, req.ContextDir); err != nil {
			return nil, err
		}
	}
	if err := requireGoModule(req); err != nil {
		return nil, err
	}
	if err := replaceOutsideContext(req.ContextDir); err != nil {
		return nil, err
	}
	if platform == "" {
		platform = d.defaultPlatform()
	}
	if !slices.Contains(d.platforms, platform) {
		return nil, fmt.Errorf("%w: platform %s, ko here builds %v", build.ErrDriverUnsupported, platform, d.platforms)
	}
	pkg, err := mainPackage(req.Target)
	if err != nil {
		return nil, err
	}
	if err := targetInsideContext(req.ContextDir, pkg); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "ko-build-")
	if err != nil {
		return nil, fmt.Errorf("ko: private temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	plan, err := d.plan(req, tmp, out != nil)
	if err != nil {
		return nil, err
	}
	// An empty private config dir keeps ko from reading a .ko.yaml the build context carries.
	koConfig := filepath.Join(tmp, "koconfig")
	if err := os.Mkdir(koConfig, 0o700); err != nil {
		return nil, fmt.Errorf("ko: private config dir: %w", err)
	}
	argv := buildArgv(plan, platform, pkg)
	env := append(childEnv(), plan.env...)
	// GOWORK=off and a local toolchain keep the compile inside the context and off the network.
	env = append(env, "KO_CONFIG_PATH="+koConfig, "GOFLAGS=", "GOWORK=off", "CGO_ENABLED=0", "GOTOOLCHAIN=local")
	if req.NoCache {
		env = append(env, "GOCACHE="+filepath.Join(tmp, "gocache"))
	}

	start := time.Now()
	rep := newReporter(progress)
	d.running.Add(1)
	defer d.running.Add(-1)
	if err := runProcess(ctx, d.cfg.Binary, req.ContextDir, env, argv, rep.stdout(), rep.stderr(), d.cfg.CancelGrace); err != nil {
		rep.fail(err)
		return nil, classify(ctx, err, rep.tail())
	}
	rep.done()

	res := &build.Result{Tag: req.Tag}
	if err := plan.finish(res, out); err != nil {
		return nil, err
	}
	res.Duration = time.Since(start)
	return res, nil
}

func (d *Driver) checkRequest(req build.Request, tarOut bool) error {
	switch {
	case req.Attest:
		return fmt.Errorf("%w: attestations", build.ErrDriverUnsupported)
	case req.S3Cache != nil:
		return fmt.Errorf("%w: s3 build cache", build.ErrDriverUnsupported)
	case len(req.Secrets) > 0:
		return fmt.Errorf("%w: build secrets", build.ErrDriverUnsupported)
	case len(req.BuildArgs) > 0:
		return fmt.Errorf("%w: build args", build.ErrDriverUnsupported)
	case req.Network == build.NetworkBlockPrivate:
		return build.ErrNetworkUnenforceable
	case req.Network == build.NetworkNone:
		return fmt.Errorf("%w: build network none, Go modules are fetched during the build", build.ErrDriverUnsupported)
	case req.Push == nil && !tarOut && !d.cfg.DockerDaemon:
		return fmt.Errorf("%w: no registry push grant and no docker daemon to load the image into", build.ErrDriverUnsupported)
	}
	return nil
}

// requireGoModule fails closed unless the context is a Go module with no Dockerfile.
func requireGoModule(req build.Request) error {
	if req.DockerfilePath != "" {
		return &UnusableError{Kind: build.FallbackNotGoModule, Reason: "this build names a Dockerfile, ko builds Go source only"}
	}
	if _, err := os.Stat(filepath.Join(req.ContextDir, "Dockerfile")); err == nil {
		return &UnusableError{Kind: build.FallbackNotGoModule, Reason: "the context has a Dockerfile, ko builds Go source only"}
	}
	if _, err := os.Stat(filepath.Join(req.ContextDir, "go.mod")); err != nil {
		return &UnusableError{Kind: build.FallbackNotGoModule, Reason: "the context has no go.mod, so it is not a Go module"}
	}
	for _, name := range []string{".ko.yaml", ".ko.yml"} {
		if _, err := os.Lstat(filepath.Join(req.ContextDir, name)); err == nil {
			return fmt.Errorf("ko: the build context contains %s, which is not read; remove it and set build options in the app settings", name)
		}
	}
	return nil
}

func classify(ctx context.Context, err error, tail string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	msg := strings.TrimSpace(tail)
	if msg == "" {
		return fmt.Errorf("ko: build failed: %w", err)
	}
	return fmt.Errorf("ko: build failed: %w: %s", err, msg)
}

// targetInsideContext refuses a main package whose real path leaves the context through a symlink.
func targetInsideContext(ctxDir, pkg string) error {
	if pkg == "." {
		return nil
	}
	realCtx, err := filepath.EvalSymlinks(ctxDir)
	if err != nil {
		return fmt.Errorf("ko: resolve build context: %w", err)
	}
	realPkg, err := filepath.EvalSymlinks(filepath.Join(ctxDir, pkg))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("ko: resolve main package: %w", err)
	}
	if rel, err := filepath.Rel(realCtx, realPkg); err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("%w: ko main package %q resolves outside the build context", build.ErrDriverUnsupported, pkg)
	}
	return nil
}
