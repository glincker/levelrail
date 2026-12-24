package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// RemoteKind selects which solve path a dispatched build runs, since a
// Dockerfile build and a Railpack build are genuinely different solves
// (see railpack.go) rather than one solve with a flag.
type RemoteKind string

// RemoteKindDockerfile and RemoteKindRailpack are the two dispatchable
// build kinds, matching internal/deploy's own two building build types.
const (
	RemoteKindDockerfile RemoteKind = "dockerfile"
	RemoteKindRailpack   RemoteKind = "railpack"
)

// ErrRemoteDockerfileOutsideContext is returned when a build's Dockerfile
// sits outside its own build context. A local build can read it anyway,
// since both are paths on one filesystem; a dispatched one cannot,
// because only the context is shipped to the build node.
var ErrRemoteDockerfileOutsideContext = errors.New("build: a dispatched build's dockerfile must live inside its build context")

// ErrRemoteSecretsUnsupported is returned when a build with secret mounts
// would run on a remote build node, which does not receive secrets yet.
var ErrRemoteSecretsUnsupported = errors.New("build: secret mounts (private package registries) are not supported on remote build nodes yet; build on the control plane or remove the package registry")

// RemoteRequest is one build dispatched to another node: everything the
// build node needs that is not the context's bytes.
type RemoteRequest struct {
	Kind RemoteKind

	// Push, when set, makes the builder push to a registry and report the digest.
	Push *PushGrant

	// ContextDir is the build context root on whichever side currently
	// holds it: the control plane's checkout when dispatching, the build
	// node's unpacked copy when running.
	ContextDir string

	// DockerfilePath is relative to ContextDir, since the control plane's
	// own absolute paths mean nothing on the build node. Empty means the
	// context root's own Dockerfile. Ignored for RemoteKindRailpack.
	DockerfilePath string

	Tag       string
	Target    string
	BuildArgs map[string]string
	NoCache   bool

	// Cache is the registry cache backend the build node should import
	// from and export to. CacheConfig.Dir is never carried here: it names
	// a directory on the dispatching side's own disk.
	Cache CacheConfig

	// Network is the control plane's resolved build network mode. The node
	// runs the stricter of it and its own setting, never a looser one.
	Network NetworkMode

	// RailpackProvider is the app's provider pin, re-checked on the build node.
	RailpackProvider string

	// Driver names the build driver the node must run; empty means buildkit, which is what an older agent runs.
	Driver string
	// Platform is the target os/arch, empty for the node's own.
	Platform string
	// InstanceID is the control plane the image is labelled for.
	InstanceID string
}

// NewRemoteRequest turns a local Dockerfile build into a dispatchable
// one, re-rooting DockerfilePath relative to the context.
func NewRemoteRequest(req Request, cache CacheConfig) (RemoteRequest, error) {
	if err := req.Validate(); err != nil {
		return RemoteRequest{}, err
	}

	rel := ""
	if req.DockerfilePath != "" {
		var err error
		rel, err = filepath.Rel(req.ContextDir, req.dockerfilePath())
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return RemoteRequest{}, fmt.Errorf("%w: %q is not inside %q", ErrRemoteDockerfileOutsideContext, req.dockerfilePath(), req.ContextDir)
		}
	}

	return RemoteRequest{
		Kind:           RemoteKindDockerfile,
		ContextDir:     req.ContextDir,
		DockerfilePath: filepath.ToSlash(rel),
		Tag:            req.Tag,
		Target:         req.Target,
		BuildArgs:      req.BuildArgs,
		NoCache:        req.NoCache || req.PullBase,
		Cache:          CacheConfig{RegistryRef: cache.ForApp(req.cacheID()).RegistryRef, RegistryInsecure: cache.RegistryInsecure},
		Network:        req.Network,
		Platform:       req.Platform,
		InstanceID:     req.InstanceID,
	}, nil
}

// NewRemoteRailpackRequest turns a local Railpack build into a
// dispatchable one.
func NewRemoteRailpackRequest(req RailpackRequest, cache CacheConfig) (RemoteRequest, error) {
	if err := req.Validate(); err != nil {
		return RemoteRequest{}, err
	}
	return RemoteRequest{
		Kind:             RemoteKindRailpack,
		ContextDir:       req.SourceDir,
		Tag:              req.Tag,
		BuildArgs:        req.Env,
		NoCache:          req.PullBase,
		Cache:            CacheConfig{RegistryRef: cache.RegistryRef, RegistryInsecure: cache.RegistryInsecure},
		Network:          req.Network,
		RailpackProvider: req.Provider,
		InstanceID:       req.InstanceID,
	}, nil
}

// SolveRemote runs a build dispatched from a control plane against this
// node's own BuildKit and writes the resulting docker-save tar to out,
// rather than loading it into this node's image store: the image is
// wanted by whoever asked for the build, not by the node that ran it.
//
// req.ContextDir must already hold the unpacked build context.
func (c *Client) SolveRemote(ctx context.Context, req RemoteRequest, out io.Writer, progress func(ProgressEvent)) (*Result, error) {
	if progress == nil {
		progress = func(ProgressEvent) {}
	}
	if err := c.checkEngine(ctx); err != nil {
		return nil, err
	}
	if err := checkDiskSpace(req.ContextDir); err != nil {
		return nil, err
	}

	switch req.Kind {
	case RemoteKindDockerfile:
		dockerfilePath := ""
		if req.DockerfilePath != "" {
			dockerfilePath = filepath.Join(req.ContextDir, filepath.FromSlash(req.DockerfilePath))
		}
		return c.solveDockerfile(ctx, Request{
			ContextDir:     req.ContextDir,
			DockerfilePath: dockerfilePath,
			Tag:            req.Tag,
			Target:         req.Target,
			Platform:       req.Platform,
			BuildArgs:      req.BuildArgs,
			NoCache:        req.NoCache,
			// The wire has no pull flag: a fresh build refreshes its bases, and a pulling one is sent as fresh.
			PullBase:   req.NoCache,
			Network:    req.Network,
			Push:       req.Push,
			InstanceID: req.InstanceID,
		}, req.Cache, out, progress)
	case RemoteKindRailpack:
		// Railpack ignores cache config here exactly as BuildRailpack does
		// locally: newRailpackSolveOpt wires no cache entries at all.
		return c.solveRailpack(ctx, RailpackRequest{SourceDir: req.ContextDir, Tag: req.Tag, Network: req.Network, Platform: req.Platform, Env: req.BuildArgs, Provider: req.RailpackProvider, PullBase: req.NoCache, Push: req.Push, InstanceID: req.InstanceID}, out, progress)
	default:
		return nil, fmt.Errorf("build: dispatched build has an unrecognized kind %q", req.Kind)
	}
}
