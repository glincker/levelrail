package bundle

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/selfupgrade"
)

// Options drive Create.
type Options struct {
	Version string
	// AgentName is the brand agent image name, passed in so this package stays off the brand package.
	AgentName string
	Arch      []string
	Templates []string
	Out       string
	Fetcher   selfupgrade.Fetcher
	Signer    selfupgrade.Signer
	Run       Runner
	// Progress receives plain status lines.
	Progress io.Writer
}

var validArch = map[string]bool{"amd64": true, "arm64": true}

// Create downloads and verifies the release files, pulls the images by digest
// for each architecture, and writes the bundle tar. It refuses any image it
// cannot pin and writes no secret: only public release files and images.
func Create(ctx context.Context, o Options) (*Manifest, error) {
	// ref: 225c0310b55b
	tag := o.Version
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	if !selfupgrade.ValidTag(tag) {
		return nil, fmt.Errorf("%q is not a release version such as 1.7.5", o.Version)
	}
	if len(o.Arch) == 0 {
		return nil, errors.New("--arch names no architecture (amd64, arm64)")
	}
	for _, a := range o.Arch {
		if !validArch[a] {
			return nil, fmt.Errorf("unsupported architecture %q, use amd64 or arm64", a)
		}
	}
	if o.Out == "" {
		return nil, errors.New("--out is required")
	}
	o.Signer.Version = tag
	refs, err := ImageSet(o.AgentName, tag, o.Templates)
	if err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp("", "bundle-create-")
	if err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(stage) }()
	m := &Manifest{Schema: SchemaVersion, Version: tag, Arch: append([]string(nil), o.Arch...), Templates: append([]string(nil), o.Templates...)}
	say := func(format string, a ...any) {
		if o.Progress != nil {
			_, _ = fmt.Fprintf(o.Progress, format+"\n", a...)
		}
	}
	if err := fetchRelease(ctx, o, tag, stage, m, say); err != nil {
		return nil, err
	}
	for _, a := range o.Arch {
		for _, ref := range refs {
			say("pulling %s for linux/%s", ref, a)
			im, err := pullImage(ctx, o.Run, stage, ref, a)
			if err != nil {
				return nil, err
			}
			m.Images = append(m.Images, im)
		}
	}
	if err := checkCreatedImages(m, stage); err != nil {
		return nil, err
	}
	if err := m.Validate0(); err != nil {
		return nil, err
	}
	if err := writeTar(o.Out, stage, m); err != nil {
		return nil, err
	}
	return m, nil
}

// Validate0 checks a manifest before the manifest file itself is hashed.
func (m *Manifest) Validate0() error {
	sort.Strings(m.Arch)
	return m.Validate()
}

func fetchRelease(ctx context.Context, o Options, tag, stage string, m *Manifest, say func(string, ...any)) error {
	var sums, sigBundle string
	add := func(rel, src string) error {
		dst := filepath.Join(stage, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		if err := copyFile(src, dst); err != nil {
			return err
		}
		h, err := HashFile(dst)
		if err != nil {
			return err
		}
		m.Files = append(m.Files, File{Path: rel, SHA256: h})
		return nil
	}
	for _, a := range o.Arch {
		say("downloading %s %s", BinaryAsset(a), tag)
		got, err := o.Fetcher.Fetch(ctx, tag, BinaryAsset(a), filepath.Join(stage, "dl-"+a))
		if err != nil {
			return fmt.Errorf("download %s: %w", BinaryAsset(a), err)
		}
		if err := selfupgrade.VerifyChecksum(got.BinaryPath, got.ChecksumsPath, BinaryAsset(a)); err != nil {
			return fmt.Errorf("%s: %w", BinaryAsset(a), err)
		}
		if err := add(BinDir+"/"+BinaryAsset(a), got.BinaryPath); err != nil {
			return err
		}
		sums, sigBundle = got.ChecksumsPath, got.BundlePath
	}
	detail, err := o.Signer.Verify(ctx, sums, sigBundle)
	if err != nil {
		return fmt.Errorf("release signature: %w", err)
	}
	say("signature: %s", detail)
	if err := add(ChecksumsName, sums); err != nil {
		return err
	}
	if sigBundle != "" {
		if err := add(SigBundleName, sigBundle); err != nil {
			return err
		}
	}
	inst, err := o.Fetcher.Fetch(ctx, tag, InstallName, filepath.Join(stage, "dl-install"))
	if err != nil {
		return fmt.Errorf("download install.sh: %w", err)
	}
	if err := selfupgrade.VerifyChecksum(inst.BinaryPath, sums, InstallName); err != nil {
		return fmt.Errorf("install.sh: %w", err)
	}
	if err := add(InstallName, inst.BinaryPath); err != nil {
		return err
	}
	if err := addImagesIndex(ctx, o, tag, stage, add, say); err != nil {
		return err
	}
	// Older releases publish no attestation bundle; its absence is not an error.
	if att, aerr := o.Fetcher.Fetch(ctx, tag, AttestName, filepath.Join(stage, "dl-attest")); aerr == nil {
		if err := selfupgrade.VerifyChecksum(att.BinaryPath, sums, AttestName); err == nil {
			if err := add(AttestName, att.BinaryPath); err != nil {
				return err
			}
		}
	}
	return nil
}

// pullImage resolves ref to a registry digest, pulls that digest for arch and
// saves it under ref, so the bundle never carries a moving tag.
func pullImage(ctx context.Context, run Runner, stage, ref, arch string) (Image, error) {
	repo, digest, err := splitRef(ref)
	if err != nil {
		return Image{}, err
	}
	if digest == "" {
		out, err := run(ctx, "buildx", "imagetools", "inspect", ref, "--format", "{{json .Manifest}}")
		if err != nil {
			return Image{}, fmt.Errorf("resolve %s: %w: %s", ref, err, strings.TrimSpace(string(out)))
		}
		var doc struct {
			Digest string `json:"digest"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &doc); err != nil {
			return Image{}, fmt.Errorf("resolve %s: unreadable manifest: %w", ref, err)
		}
		digest = doc.Digest
	}
	if !digestRe.MatchString(digest) {
		return Image{}, fmt.Errorf("image %s has no usable sha256 digest, refusing to bundle it", ref)
	}
	pinned := repo + "@" + digest
	if out, err := run(ctx, "pull", "--platform", "linux/"+arch, pinned); err != nil {
		return Image{}, fmt.Errorf("pull %s: %w: %s", pinned, err, strings.TrimSpace(string(out)))
	}
	if out, err := run(ctx, "image", "inspect", "--format", "{{.Architecture}}", pinned); err != nil || strings.TrimSpace(string(out)) != arch {
		return Image{}, fmt.Errorf("image %s is not a %s image", pinned, arch)
	}
	id, err := imageID(ctx, run, pinned)
	if err != nil {
		return Image{}, err
	}
	if out, err := run(ctx, "tag", pinned, ref); err != nil {
		return Image{}, fmt.Errorf("tag %s: %w: %s", ref, err, strings.TrimSpace(string(out)))
	}
	rel := fmt.Sprintf("%s/%s-%s.tar", ImagesDir, arch, strings.TrimPrefix(digest, "sha256:")[:16])
	dst := filepath.Join(stage, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return Image{}, err
	}
	if out, err := run(ctx, "save", "-o", dst, ref); err != nil {
		return Image{}, fmt.Errorf("save %s: %w: %s", ref, err, strings.TrimSpace(string(out)))
	}
	sum, err := HashFile(dst)
	if err != nil {
		return Image{}, err
	}
	return Image{Ref: ref, Digest: digest, Arch: arch, ID: id, File: rel, SHA256: sum}, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // path produced by our own download step
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // inside the staging directory
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// WriteTar packs the staged payload and manifest into one tar, manifest first,
// with fixed owners and times so the same inputs give the same bytes.
func WriteTar(out, stage string, m *Manifest) error { return writeTar(out, stage, m) }

func writeTar(out, stage string, m *Manifest) error {
	body, err := m.Encode()
	if err != nil {
		return err
	}
	tmp := out + ".partial"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // operator chose --out
	if err != nil {
		return fmt.Errorf("create %s: %w", out, err)
	}
	tw := tar.NewWriter(f)
	put := func(name string, mode int64, size int64, r io.Reader) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: size, Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err := io.Copy(tw, r)
		return err
	}
	werr := put(ManifestName, 0o644, int64(len(body)), strings.NewReader(string(body)))
	names := make([]string, 0, len(m.Files)+len(m.Images))
	for _, x := range m.Files {
		names = append(names, x.Path)
	}
	for _, im := range m.Images {
		names = append(names, im.File)
	}
	sort.Strings(names)
	for _, n := range names {
		if werr != nil {
			break
		}
		werr = packOne(put, stage, n)
	}
	if cerr := tw.Close(); werr == nil {
		werr = cerr
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("write bundle: %w", werr)
	}
	return os.Rename(tmp, out)
}

func packOne(put func(string, int64, int64, io.Reader) error, stage, name string) error {
	p := filepath.Join(stage, filepath.FromSlash(name))
	in, err := os.Open(p) //nolint:gosec // staged by Create
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	return put(name, 0o644, st.Size(), in)
}

// addImagesIndex downloads the signed image id index, verifies it and stores
// both files. Older releases publish none, which is reported and allowed: the
// bundle sha256 is then the only image check.
func addImagesIndex(ctx context.Context, o Options, tag, stage string, add func(rel, src string) error, say func(string, ...any)) error {
	idx, err := o.Fetcher.Fetch(ctx, tag, ImagesIndexName, filepath.Join(stage, "dl-images"))
	if err != nil {
		if IndexRequired(tag) {
			return fmt.Errorf("release %s publishes no %s, refusing to bundle it: %w", tag, ImagesIndexName, err)
		}
		say("this release publishes no signed image index, images are checked against the bundle sha256 only")
		return nil
	}
	sig, err := o.Fetcher.Fetch(ctx, tag, ImagesIndexSigName, filepath.Join(stage, "dl-images-sig"))
	if err != nil {
		return fmt.Errorf("%s is published without %s, refusing to bundle it: %w", ImagesIndexName, ImagesIndexSigName, err)
	}
	s := o.Signer
	if s.Mode == "" || s.Mode == selfupgrade.VerifyAuto {
		s.Mode = selfupgrade.VerifyRequire
	}
	s.OnVerified = nil
	if _, err := s.Verify(ctx, idx.BinaryPath, sig.BinaryPath); err != nil {
		return fmt.Errorf("%s signature: %w", ImagesIndexName, err)
	}
	if err := add(ImagesIndexName, idx.BinaryPath); err != nil {
		return err
	}
	return add(ImagesIndexSigName, sig.BinaryPath)
}

// checkCreatedImages holds the pulled image ids to the signed index when the
// bundle carries one, so a bad pull is caught on the connected machine.
func checkCreatedImages(m *Manifest, stage string) error {
	p := filepath.Join(stage, ImagesIndexName)
	if _, err := os.Stat(p); err != nil {
		return nil
	}
	idx, err := ReadImagesIndex(p)
	if err != nil {
		return err
	}
	_, err = idx.Check(m)
	return err
}
