package bundle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/selfupgrade"
)

// Opened is a bundle that passed verification, extracted in Dir.
type Opened struct {
	Dir string
	M   *Manifest
	// SignatureDetail says what the signature check did, including a plain
	// notice when it could not run.
	SignatureDetail string
	// TarSHA256 is the hash of the whole tar as read once during Open.
	TarSHA256 string
	// SignatureVerified is true only when cosign verified checksums.txt, not
	// when the operator's sha256 pin stood in for it.
	SignatureVerified bool
	// Index is the signed image index, set only when its signature verified.
	Index *ImagesIndex
}

// Close removes the extraction directory.
func (o *Opened) Close() { _ = os.RemoveAll(o.Dir) }

// Open extracts a bundle and verifies it before anything is used: the
// manifest hashes, the absence of extra files, checksums.txt for the binaries
// and install.sh, and the signature over checksums.txt.
//
// An unsigned or unverifiable bundle is refused unless wantSHA, the sha256 of
// the whole tar from a trusted channel, matches. A pinned host never accepts one.
func Open(ctx context.Context, tarPath string, lim Limits, sig selfupgrade.Signer, wantSHA string) (*Opened, error) {
	// ref: 006405d92188
	f, err := os.Open(tarPath) //nolint:gosec // operator named this bundle
	if err != nil {
		return nil, fmt.Errorf("open bundle: %w", err)
	}
	defer func() { _ = f.Close() }()
	if st, err := f.Stat(); err != nil || st.Size() > lim.MaxBytes {
		return nil, fmt.Errorf("bundle is larger than %s allows", EnvMaxBytes)
	}
	dir, err := os.MkdirTemp("", "bundle-")
	if err != nil {
		return nil, fmt.Errorf("create bundle directory: %w", err)
	}
	o := &Opened{Dir: dir}
	fail := func(err error) (*Opened, error) { o.Close(); return nil, err }
	h := sha256.New()
	tee := io.TeeReader(f, h)
	if err := Extract(tee, dir, lim); err != nil {
		return fail(err)
	}
	if _, err := io.Copy(io.Discard, tee); err != nil {
		return fail(fmt.Errorf("read bundle: %w", err))
	}
	o.TarSHA256 = hex.EncodeToString(h.Sum(nil))
	wantSHA = strings.ToLower(strings.TrimSpace(wantSHA))
	if wantSHA != "" && wantSHA != o.TarSHA256 {
		return fail(fmt.Errorf("bundle sha256 %s does not match the value you supplied (%s)", o.TarSHA256, wantSHA))
	}
	m, err := ReadManifest(filepath.Join(dir, ManifestName))
	if err != nil {
		return fail(err)
	}
	o.M = m
	if err := verifyFiles(dir, m); err != nil {
		return fail(err)
	}
	sums := filepath.Join(dir, ChecksumsName)
	for _, a := range m.Arch {
		p := filepath.Join(dir, BinDir, BinaryAsset(a))
		if err := selfupgrade.VerifyChecksum(p, sums, BinaryAsset(a)); err != nil {
			return fail(fmt.Errorf("%s does not match checksums.txt: %w", BinaryAsset(a), err))
		}
	}
	if err := selfupgrade.VerifyChecksum(filepath.Join(dir, InstallName), sums, InstallName); err != nil {
		return fail(fmt.Errorf("install.sh does not match checksums.txt: %w", err))
	}
	sigPath := filepath.Join(dir, SigBundleName)
	if _, err := os.Stat(sigPath); err != nil {
		sigPath = ""
	}
	// A bundle must be signed on this path, so auto means require. Only an
	// explicit sha256 pin may stand in for a signature on an unpinned host.
	autoMode := sig.Mode == "" || sig.Mode == selfupgrade.VerifyAuto
	s := sig
	if autoMode {
		s.Mode = selfupgrade.VerifyRequire
	}
	prev := s.OnVerified
	s.OnVerified = func() {
		o.SignatureVerified = true
		if prev != nil {
			prev()
		}
	}
	detail, err := s.Verify(ctx, sums, sigPath)
	if err != nil {
		if !autoMode || wantSHA == "" || !errors.Is(err, selfupgrade.ErrSignatureRequired) {
			return fail(fmt.Errorf("%w. Compare the sha256 printed by bundle create and pass it as --bundle-sha256 to accept an unsigned bundle", err))
		}
		detail = "signature not verified, trusted by the bundle sha256 you supplied"
	}
	if o.SignatureVerified {
		idx, extra, err := verifyImagesIndex(ctx, dir, m, s, wantSHA != "")
		if err != nil {
			return fail(err)
		}
		o.Index = idx
		detail += extra
	}
	o.SignatureDetail = detail
	return o, nil
}

// verifyImagesIndex checks the signed image id index offline and holds every
// manifest image to it. A release that publishes the index must ship it, and
// images it does not list (templates) are accepted only with a sha256 pin.
func verifyImagesIndex(ctx context.Context, dir string, m *Manifest, s selfupgrade.Signer, pinned bool) (*ImagesIndex, string, error) {
	idxPath := filepath.Join(dir, ImagesIndexName)
	if _, err := os.Stat(idxPath); err != nil {
		if IndexRequired(m.Version) {
			return nil, "", fmt.Errorf("the bundle has no %s, which every release since %s signs, refusing the bundle", ImagesIndexName, ImagesIndexSince)
		}
		return nil, "; image ids are not signed in this bundle (older release), compare the bundle sha256", nil
	}
	sigPath := filepath.Join(dir, ImagesIndexSigName)
	if _, err := os.Stat(sigPath); err != nil {
		return nil, "", fmt.Errorf("%s has no signature bundle, refusing the bundle", ImagesIndexName)
	}
	s.OnVerified = nil
	if _, err := s.Verify(ctx, idxPath, sigPath); err != nil {
		return nil, "", fmt.Errorf("%s signature: %w", ImagesIndexName, err)
	}
	idx, err := ReadImagesIndex(idxPath)
	if err != nil {
		return nil, "", err
	}
	n, err := idx.Check(m)
	if err != nil {
		return nil, "", err
	}
	if n > 0 {
		if !pinned {
			return nil, "", fmt.Errorf("%d image(s) in the bundle are not in the signed index (template images), pass the sha256 printed by bundle create as --bundle-sha256 to accept them", n)
		}
		return idx, fmt.Sprintf("; image ids verified, %d image(s) are not in the signed index, trusted by the bundle sha256 you supplied", n), nil
	}
	return idx, "; image ids verified", nil
}

func verifyFiles(dir string, m *Manifest) error {
	listed := map[string]string{ManifestName: ""}
	for _, f := range m.Files {
		listed[f.Path] = f.SHA256
	}
	for _, im := range m.Images {
		listed[im.File] = im.SHA256
	}
	for _, need := range []string{ChecksumsName, InstallName} {
		if _, ok := listed[need]; !ok {
			return fmt.Errorf("bundle is missing %s", need)
		}
	}
	for p, want := range listed {
		if p == ManifestName {
			continue
		}
		got, err := HashFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil {
			return fmt.Errorf("bundle is missing %s: %w", p, err)
		}
		if got != want {
			return fmt.Errorf("%s was changed: sha256 %s does not match the manifest %s", p, got, want)
		}
	}
	return filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if _, ok := listed[path.Clean(filepath.ToSlash(rel))]; !ok {
			return fmt.Errorf("bundle holds %s, which the manifest does not list", rel)
		}
		return nil
	})
}
