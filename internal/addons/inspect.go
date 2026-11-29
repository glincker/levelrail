package addons

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// Inspect re-checks the current version of an installed add-on against its
// recorded hashes and returns its manifest. It ignores revocation on purpose, so
// a health check can tell tampering from a withdrawn release.
func (s *Store) Inspect(kind, id string) (Manifest, error) {
	base, err := s.addonDir(kind, id)
	if err != nil {
		return Manifest{}, err
	}
	p, err := loadPointer(filepath.Join(base, pointerFile))
	if err != nil {
		return Manifest{}, err
	}
	dir := filepath.Join(base, p.Version)
	raw, err := os.ReadFile(filepath.Join(dir, manifestFile)) //nolint:gosec // path built from validated ids
	if err != nil {
		return Manifest{}, storeErr("read manifest", err)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != p.ManifestSHA256 {
		return Manifest{}, fmt.Errorf("%w: manifest on disk", ErrHash)
	}
	m, err := ParseManifest(raw, s.limits)
	if err != nil {
		return Manifest{}, err
	}
	for _, f := range m.Files {
		data, err := os.ReadFile(filepath.Join(dir, filesDir, filepath.FromSlash(f.Path))) //nolint:gosec // path validated by ParseManifest
		if err != nil {
			return Manifest{}, storeErr("read file", err)
		}
		if err := m.VerifyFile(f, data); err != nil {
			return Manifest{}, err
		}
	}
	return m, nil
}
