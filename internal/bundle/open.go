package bundle

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/glincker/levelrail/internal/selfupgrade"
)

// Opened is a bundle that passed verification, extracted in Dir.
type Opened struct {
	Dir string
	M   *Manifest
	// SignatureDetail says what the signature check did, including a plain
	// notice when it could not run.
	SignatureDetail string
}

// Close removes the extraction directory.
func (o *Opened) Close() { _ = os.RemoveAll(o.Dir) }

// Open extracts a bundle and verifies it before anything is used: the
// manifest hashes, the absence of extra files, checksums.txt for the binaries
// and install.sh, and the signature over checksums.txt.
func Open(ctx context.Context, tarPath string, lim Limits, sig selfupgrade.Signer) (*Opened, error) {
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
	if err := Extract(f, dir, lim); err != nil {
		return fail(err)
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
	detail, err := sig.Verify(ctx, sums, sigPath)
	if err != nil {
		return fail(err)
	}
	o.SignatureDetail = detail
	return o, nil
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
