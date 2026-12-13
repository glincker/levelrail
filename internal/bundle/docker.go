package bundle

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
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
		tarPath := filepath.Join(o.Dir, filepath.FromSlash(im.File))
		if err := CheckRepoTags(tarPath, im.Ref); err != nil {
			return n, err
		}
		if out, err := run(ctx, "load", "-i", tarPath); err != nil {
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

const maxImageManifestBytes = 4 << 20

// normalizeRef drops the default registry and namespace docker omits when it
// saves an image, so both spellings of one ref compare equal.
func normalizeRef(ref string) string {
	return strings.TrimPrefix(strings.TrimPrefix(ref, "docker.io/"), "library/")
}

// CheckRepoTags refuses an image tar that would tag anything but want. docker
// load applies the tar's own tags, so a tar must not bring other names along.
func CheckRepoTags(tarPath, want string) error {
	f, err := os.Open(tarPath) //nolint:gosec // path is inside the bundle extraction directory
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("image file %s has no manifest.json, refusing to load it", filepath.Base(tarPath))
		}
		if err != nil {
			return fmt.Errorf("read image file %s: %w", filepath.Base(tarPath), err)
		}
		if hdr.Name != "manifest.json" {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(tr, maxImageManifestBytes))
		if err != nil {
			return fmt.Errorf("read manifest.json in %s: %w", filepath.Base(tarPath), err)
		}
		var entries []struct {
			RepoTags []string `json:"RepoTags"`
		}
		if err := json.Unmarshal(raw, &entries); err != nil || len(entries) == 0 {
			return fmt.Errorf("image file %s has an unreadable manifest.json, refusing to load it", filepath.Base(tarPath))
		}
		for _, e := range entries {
			if len(e.RepoTags) == 0 {
				return fmt.Errorf("image file %s carries no RepoTag, refusing to load it", filepath.Base(tarPath))
			}
			for _, t := range e.RepoTags {
				if normalizeRef(t) != normalizeRef(want) {
					return fmt.Errorf("image file %s would tag %q, expected only %q, refusing to load it", filepath.Base(tarPath), t, want)
				}
			}
		}
		return nil
	}
}
