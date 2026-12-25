package build

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// ErrPlatformUnbuildable means no builder here can produce the platform the app runs on.
var ErrPlatformUnbuildable = errors.New("build: no builder can produce the needed platform")

// ErrPlatformMismatch means the pinned build platform differs from the node the app runs on.
var ErrPlatformMismatch = errors.New("build: the pinned platform does not match the target node")

type platformKey struct{}

// WithPlatform carries the platform a user pinned for this app, which wins over the node's own.
func WithPlatform(ctx context.Context, platform string) context.Context {
	// ref: 115f60e12212
	if platform == "" {
		return ctx
	}
	return context.WithValue(ctx, platformKey{}, platform)
}

// PlatformFrom returns the pinned platform, empty when none was set.
func PlatformFrom(ctx context.Context) string {
	p, _ := ctx.Value(platformKey{}).(string)
	return p
}

// SamePlatform compares os and arch only, since nodes report no variant.
func SamePlatform(a, b string) bool {
	trim := func(p string) string {
		parts := strings.SplitN(ContainerPlatform(p), "/", 3)
		return strings.Join(parts[:min(len(parts), 2)], "/")
	}
	return trim(a) == trim(b)
}

// platformProber lists what a local builder can really produce, emulation included.
type platformProber interface {
	BuildPlatforms(ctx context.Context) ([]string, error)
}

// localCanBuild is true when the control plane builder produces want, or cannot say.
func (r *Router) localCanBuild(ctx context.Context, want string) bool {
	if SamePlatform(HostPlatform(), want) {
		return true
	}
	have := r.local.Describe().Capabilities.Platforms
	if p, ok := r.local.(platformProber); ok {
		var err error
		if have, err = p.BuildPlatforms(ctx); err != nil {
			return true
		}
	}
	return len(have) == 0 || slices.ContainsFunc(have, func(h string) bool { return SamePlatform(h, want) })
}

// wantPlatform is the platform app's image must have, refusing a pin its node cannot run.
func (r *Router) wantPlatform(ctx context.Context, app string) (string, error) {
	if part := partFrom(ctx); part != "" {
		return part, nil
	}
	var q Query
	if r.query != nil && app != "" {
		q = r.query(ctx, app)
	}
	pinned := PlatformFrom(ctx)
	if pinned == "" {
		return q.TargetArch, nil
	}
	if q.TargetArch == "" || SamePlatform(pinned, q.TargetArch) || os.Getenv("APP_PLATFORM_MISMATCH") == "warn" ||
		(q.TargetLocal && r.localCanBuild(ctx, pinned)) {
		return pinned, nil
	}
	return "", fmt.Errorf("%w: the app pins %s but its node runs %s. Remove runtime.platform or set it to %s, move the app to a %s node, or set APP_PLATFORM_MISMATCH=warn if that node has emulation",
		ErrPlatformMismatch, pinned, q.TargetArch, q.TargetArch, pinned)
}

// localPlatform is the platform to request from the local builder, empty for its own.
func (r *Router) localPlatform(ctx context.Context, want string) (string, error) {
	if want == "" || (SamePlatform(HostPlatform(), want) && PlatformFrom(ctx) == "") {
		return "", nil
	}
	if !r.localCanBuild(ctx, want) {
		_, arch, _ := strings.Cut(want, "/")
		return "", fmt.Errorf("%w: this app needs a %s image and the control plane builds %s. Add a %s server as a build node, turn on builds for one you have (levelrail-cli nodes workloads <id> --accepts-app=true --accepts-build=true), or install emulation on the build host (docker run --privileged --rm tonistiigi/binfmt --install %s)",
			ErrPlatformUnbuildable, want, ContainerPlatform(HostPlatform()), want, arch)
	}
	return want, nil
}

// BuildPlatforms asks BuildKit what its workers can build, which includes registered emulators.
func (c *Client) BuildPlatforms(ctx context.Context) ([]string, error) {
	if c == nil || c.bk == nil {
		return nil, errors.New("build: no buildkit connection")
	}
	workers, err := c.bk.ListWorkers(ctx)
	if err != nil {
		return nil, fmt.Errorf("build: list buildkit workers: %w", err)
	}
	var out []string
	for _, w := range workers {
		for _, p := range w.Platforms {
			out = append(out, p.OS+"/"+p.Architecture)
		}
	}
	return out, nil
}
