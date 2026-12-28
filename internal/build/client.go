package build

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"

	bkclient "github.com/moby/buildkit/client"
	dockerclient "github.com/moby/moby/client"

	"github.com/glincker/levelrail/internal/build/buildkitd"
)

// Client drives builds against the BuildKit instance embedded in a local
// Docker Engine daemon.
//
// Docker Desktop (and any dockerd using the default "docker" buildx
// driver, as opposed to the "docker-container" driver) does not expose a
// bare buildkitd gRPC endpoint of its own. BuildKit runs inside dockerd
// and is only reachable by hijacking the daemon's HTTP connection at the
// /grpc endpoint, exactly the way `docker buildx build` reaches it when
// using the default driver. That is what engineBuildKitOpts wires
// up below, using the same *dockerclient.Client already used to talk to
// the Engine API elsewhere in this codebase (see internal/docker).
//
// This hijacking approach is the one that actually works in this
// environment; a standalone buildkitd endpoint is not an option here.
type Client struct {
	bk     *bkclient.Client
	docker *dockerclient.Client
	engine engineVersioner
	cache  CacheConfig
	// managed is true when builds run in the self-managed BuildKit container.
	managed bool
	// fallbackTimeouts reads the managed builder timings live; nil uses env defaults.
	fallbackTimeouts func(context.Context) FallbackTimeouts
}

// Option configures optional Client behavior.
type Option func(*Client)

// WithCacheDir enables BuildKit's local cache backend, importing from and
// exporting to dir on every build. Empty (the default) disables cache
// import/export entirely, not an empty-but-present cache.
//
// This was the build design's "remote cache" goal scoped honestly for
// Phase 1's single-node target, before WithCacheRegistry was added: a
// cache genuinely shared across dedicated build
// nodes needs a registry
// or object-store backend and dedicated build nodes to share it with.
// WithCacheDir is still useful on its own (fast incremental rebuilds on
// one node with no registry round trip) and composes with
// WithCacheRegistry rather than being replaced by it: both may be set
// on the same Client, see CacheConfig.
func WithCacheDir(dir string) Option {
	return func(c *Client) { c.cache.Dir = dir }
}

// WithCacheRegistry enables BuildKit's registry cache backend
// (CacheConfig.RegistryRef): this is the actual remote cache the
// build design asks for, shared by every build node with network access to ref's
// registry, unlike WithCacheDir's per-machine directory. Empty ref
// disables the registry backend, the same "empty disables this backend"
// convention WithCacheDir already establishes.
func WithCacheRegistry(ref string) Option {
	return func(c *Client) { c.cache.RegistryRef = ref }
}

// WithCacheRegistryInsecure allows the registry cache backend
// (WithCacheRegistry) to talk plain HTTP or accept a self-signed
// certificate. Only meaningful combined with WithCacheRegistry;
// NewClient returns ErrCacheRegistryRefRequired if this is set without
// a registry ref configured, rather than silently ignoring it.
func WithCacheRegistryInsecure() Option {
	return func(c *Client) { c.cache.RegistryInsecure = true }
}

// NewClient builds a Client that reaches BuildKit through docker's
// hijacked connection, and reuses the same Docker Engine API client to
// load the finished image back into the local image store.
//
// docker must already be a working *dockerclient.Client (e.g. from
// dockerclient.New(dockerclient.FromEnv)). NewClient does not create
// one itself so callers control the daemon connection lifecycle.
func NewClient(ctx context.Context, docker *dockerclient.Client, opts ...Option) (*Client, error) {
	if docker == nil {
		return nil, fmt.Errorf("build: new client: docker client is required")
	}

	bk, err := bkclient.New(ctx, "", engineBuildKitOpts(docker)...)
	if err != nil {
		return nil, fmt.Errorf("build: connect to buildkit via docker daemon: %w", err)
	}

	pre := &Client{}
	for _, opt := range opts {
		opt(pre)
	}
	ft := resolveTimeouts(ctx, pre.fallbackTimeouts)
	managed := false
	// A transient probe error keeps the lazy embedded client, as before the probe
	// existed, so a briefly slow daemon never creates a builder or drops builds.
	if perr := probeEmbeddedBuildkit(ctx, bk, ft.Probe); definitiveNoGRPC(perr) {
		// Nothing is created unless a pinned builder image is configured.
		_ = bk.Close()
		bk, err = maybeFallback(ctx, perr, os.Getenv, isPodman(ctx, docker), func(sctx context.Context, cfg buildkitd.Config) (*bkclient.Client, error) {
			return newManagedBuilderClient(sctx, docker, cfg, ft)
		})
		if err != nil {
			return nil, err
		}
		managed = true
	}

	c := &Client{bk: bk, docker: docker, managed: managed}
	for _, opt := range opts {
		opt(c)
	}
	if err := c.cache.validate(); err != nil {
		return nil, fmt.Errorf("build: new client: %w", err)
	}
	return c, nil
}

// Close releases the underlying BuildKit connection. It does not close
// the Docker Engine API client passed to NewClient, since the caller owns
// that client's lifecycle.
func (c *Client) Close() error {
	if err := c.bk.Close(); err != nil {
		return fmt.Errorf("build: close buildkit client: %w", err)
	}
	return nil
}

// engineBuildKitOpts dials the BuildKit embedded in the engine over its own API connection.
func engineBuildKitOpts(docker *dockerclient.Client) []bkclient.ClientOpt {
	return []bkclient.ClientOpt{
		bkclient.WithSessionDialer(func(ctx context.Context, proto string, meta map[string][]string) (net.Conn, error) {
			return dialUpgrade(ctx, docker, "/session", proto, meta)
		}),
		bkclient.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return dialUpgrade(ctx, docker, "/grpc", "h2c", nil)
		}),
	}
}

// dialUpgrade drops the response body the SDK appends to a refused upgrade: failure
// classification matches on error text, and a proxy's body would change the class.
func dialUpgrade(ctx context.Context, docker *dockerclient.Client, path, proto string, meta map[string][]string) (net.Conn, error) {
	conn, err := docker.DialHijack(ctx, path, proto, meta)
	if err == nil {
		return conn, nil
	}
	if refused := upgradeRefused.FindString(err.Error()); refused != "" {
		return nil, errors.New(refused)
	}
	return nil, err
}

var upgradeRefused = regexp.MustCompile(`^unable to upgrade to \S+, received \d+`)
