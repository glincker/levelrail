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
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// Runner runs one container CLI command and returns its combined output.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// ExecDocker runs the docker found on PATH, or podman on a Mac without docker.
func ExecDocker(ctx context.Context, args ...string) ([]byte, error) {
	// ref: d16d7ee6e3d2
	return exec.CommandContext(ctx, containerCLI(runtime.GOOS, exec.LookPath), args...).CombinedOutput() //nolint:gosec // fixed binaries, argv only, refs validated
}

// containerCLI keeps servers on docker: only a Mac falls back to podman.
func containerCLI(goos string, lookPath func(string) (string, error)) string {
	if goos == "darwin" {
		if _, err := lookPath("docker"); err != nil {
			if _, perr := lookPath("podman"); perr == nil {
				return "podman"
			}
		}
	}
	return "docker"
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
		if err := checkConfigDigest(o.Index, im, tarPath); err != nil {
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

// checkConfigDigest holds an image whose signed index row pins a config digest
// to that digest before docker load reads the tar. Images the index does not
// list are covered by the bundle sha256 alone.
func checkConfigDigest(idx *ImagesIndex, im Image, tarPath string) error {
	if idx == nil {
		return nil
	}
	want, ok := idx.config(im.Ref, im.Arch)
	if !ok {
		return nil
	}
	got, err := ImageConfigDigest(tarPath)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("image %s has config %s in the bundle but the signed index pins %s, refusing to load it", im.Ref, got, want)
	}
	return nil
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
	_, err := inspectImageTar(tarPath, want)
	return err
}

// ImageConfigDigest returns the sha256 of the image config blob a tar carries,
// computed from the blob itself, never from its file name.
func ImageConfigDigest(tarPath string) (string, error) {
	return inspectImageTar(tarPath, "")
}

// inspectImageTar checks the tar's single manifest.json against want (skipped
// when empty) and returns the digest of its config blob. A tar with a second
// manifest entry or a ./ spelling of it is refused: docker load and this check
// could otherwise read different entries.
func inspectImageTar(tarPath, want string) (string, error) {
	base := filepath.Base(tarPath)
	raw, err := readTarManifest(tarPath, base)
	if err != nil {
		return "", err
	}
	var entries []struct {
		Config   string   `json:"Config"`
		RepoTags []string `json:"RepoTags"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil || len(entries) != 1 {
		return "", fmt.Errorf("image file %s needs exactly one image in its manifest.json, refusing to load it", base)
	}
	e := entries[0]
	if want != "" {
		if len(e.RepoTags) == 0 {
			return "", fmt.Errorf("image file %s carries no RepoTag, refusing to load it", base)
		}
		for _, t := range e.RepoTags {
			if normalizeRef(t) != normalizeRef(want) {
				return "", fmt.Errorf("image file %s would tag %q, expected only %q, refusing to load it", base, t, want)
			}
		}
		return "", nil
	}
	return configBlobDigest(tarPath, e.Config, base)
}

func readTarManifest(tarPath, base string) ([]byte, error) {
	f, err := os.Open(tarPath) //nolint:gosec // path is inside the bundle extraction directory
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	tr := tar.NewReader(f)
	var raw []byte
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read image file %s: %w", base, err)
		}
		if path.Clean(hdr.Name) != "manifest.json" {
			continue
		}
		if hdr.Name != "manifest.json" || hdr.Typeflag != tar.TypeReg || raw != nil {
			return nil, fmt.Errorf("image file %s has an ambiguous manifest.json entry, refusing to load it", base)
		}
		raw, err = io.ReadAll(io.LimitReader(tr, maxImageManifestBytes))
		if err != nil {
			return nil, fmt.Errorf("read manifest.json in %s: %w", base, err)
		}
	}
	if raw == nil {
		return nil, fmt.Errorf("image file %s has no manifest.json, refusing to load it", base)
	}
	return raw, nil
}

func configBlobDigest(tarPath, name, base string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("image file %s names no config blob, refusing to load it", base)
	}
	f, err := os.Open(tarPath) //nolint:gosec // path is inside the bundle extraction directory
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return "", fmt.Errorf("image file %s has no config blob %s, refusing to load it", base, name)
		}
		if err != nil {
			return "", fmt.Errorf("read image file %s: %w", base, err)
		}
		if hdr.Typeflag != tar.TypeReg || path.Clean(hdr.Name) != path.Clean(name) {
			continue
		}
		h := sha256.New()
		if _, err := io.Copy(h, io.LimitReader(tr, maxImageManifestBytes)); err != nil {
			return "", fmt.Errorf("read config blob in %s: %w", base, err)
		}
		return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
	}
}
