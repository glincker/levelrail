package addons

import "fmt"

// checkPackFiles holds the pack files to the manifest: same count, every listed path present and hash-correct.
// Server install and offline verify share it so neither accepts a pack the other rejects.
func checkPackFiles(m Manifest, pkg Package) error {
	if len(pkg.Files) != len(m.Files) {
		return fmt.Errorf("%w: pack has %d files, manifest lists %d", ErrHash, len(pkg.Files), len(m.Files))
	}
	for _, f := range m.Files {
		data, ok := pkg.Files[f.Path]
		if !ok {
			return fmt.Errorf("%w: %s is missing", ErrHash, f.Path)
		}
		if err := m.VerifyFile(f, data); err != nil {
			return err
		}
	}
	return nil
}
