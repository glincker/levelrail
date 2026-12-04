package limadist

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// The pinned release unpacks to well under this; it bounds a broken archive.
const maxUnpacked = 1 << 30

// Only what limactl needs at run time: itself, its drivers, the guest agents and templates.
var wanted = []string{"bin/limactl", "libexec/lima", "share/lima"}

func isWanted(name string) bool {
	// ref: 1b339d0f0225
	for _, w := range wanted {
		if name == w || strings.HasPrefix(name, w+"/") {
			return true
		}
	}
	return false
}

// extract writes the wanted entries below dir. Every write goes through an os.Root, and links
// and special files are refused, so nothing can land outside it.
func extract(dir string, r io.Reader) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	tr := tar.NewReader(gz)
	var total int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		if name == "." {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return fmt.Errorf("entry %q points outside the archive", h.Name)
		}
		if !isWanted(name) {
			continue
		}
		local := filepath.FromSlash(name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(local, dirMode); err != nil {
				return err
			}
		case tar.TypeReg:
			if total += h.Size; h.Size < 0 || total > maxUnpacked {
				return errors.New("the archive unpacks to far more than expected")
			}
			if err := writeEntry(root, local, h, tr); err != nil {
				return err
			}
		default:
			return fmt.Errorf("entry %q is a link or special file", h.Name)
		}
	}
}

func writeEntry(root *os.Root, name string, h *tar.Header, r io.Reader) error {
	if err := root.MkdirAll(filepath.Dir(name), dirMode); err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if h.Mode&0o111 != 0 {
		mode = 0o700
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, cerr := io.CopyN(f, r, h.Size)
	return errors.Join(cerr, f.Sync(), f.Close())
}
