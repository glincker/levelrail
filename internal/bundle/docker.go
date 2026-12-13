package bundle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// Runner runs one container CLI command and returns its combined output.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// ExecDocker runs the docker found on PATH.
func ExecDocker(ctx context.Context, args ...string) ([]byte, error) {
	// ref: d16d7ee6e3d2
	return exec.CommandContext(ctx, "docker", args...).CombinedOutput() //nolint:gosec // fixed binary, argv only, refs validated
}

// imageID is a store independent id: a hash of the layer diff ids, so the
// creating host and the installing host agree whichever image store they use.
func imageID(ctx context.Context, run Runner, ref string) (string, error) {
	out, err := run(ctx, "image", "inspect", "--format", "{{json .RootFS.Layers}}", ref)
	if err != nil {
		return "", fmt.Errorf("inspect %s: %w: %s", ref, err, strings.TrimSpace(string(out)))
	}
	var layers []string
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &layers); err != nil || len(layers) == 0 {
		return "", fmt.Errorf("image %s reports no layers", ref)
	}
	sum := sha256.Sum256([]byte(strings.Join(layers, ",")))
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// Load loads the images of arch from a verified bundle and checks each one
// against the manifest. It takes *Opened so nothing loads before verification.
func Load(ctx context.Context, run Runner, o *Opened, arch string) (int, error) {
	n := 0
	for _, im := range o.M.Images {
		if im.Arch != arch {
			continue
		}
		if out, err := run(ctx, "load", "-i", filepath.Join(o.Dir, filepath.FromSlash(im.File))); err != nil {
			return n, fmt.Errorf("docker load %s: %w: %s", im.File, err, strings.TrimSpace(string(out)))
		}
		got, err := imageID(ctx, run, im.Ref)
		if err != nil {
			return n, err
		}
		if got != im.ID {
			return n, fmt.Errorf("image %s loaded as %s, the manifest pins %s", im.Ref, got, im.ID)
		}
		n++
	}
	if n == 0 {
		return 0, fmt.Errorf("the bundle holds no images for architecture %s", arch)
	}
	return n, nil
}

// Push retags the loaded images of arch under registry and pushes them. The
// returned prefix is the registry.mirror_prefix value that makes hosts pull
// from it. One tag holds one architecture, so a registry serves one arch.
func Push(ctx context.Context, run Runner, o *Opened, arch, registry string) (string, error) {
	if registry == "" || strings.ContainsAny(registry, " \t@") || strings.Contains(registry, "://") || strings.HasSuffix(registry, "/") {
		return "", fmt.Errorf("registry %q must be a host with an optional path, no scheme", registry)
	}
	if _, err := Load(ctx, run, o, arch); err != nil {
		return "", err
	}
	for _, im := range o.M.Images {
		if im.Arch != arch {
			continue
		}
		target := registry + "/" + im.Ref
		if out, err := run(ctx, "tag", im.Ref, target); err != nil {
			return "", fmt.Errorf("docker tag %s: %w: %s", target, err, strings.TrimSpace(string(out)))
		}
		if out, err := run(ctx, "push", target); err != nil {
			return "", fmt.Errorf("docker push %s: %w: %s", target, err, strings.TrimSpace(string(out)))
		}
	}
	return registry, nil
}
