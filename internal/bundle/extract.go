package bundle

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

// Env names for the extraction caps. The shell installer reads the first one too.
const (
	EnvMaxBytes     = "LEVELRAIL_BUNDLE_MAX_BYTES"
	EnvMaxFileBytes = "LEVELRAIL_BUNDLE_MAX_FILE_BYTES"
	EnvMaxFiles     = "LEVELRAIL_BUNDLE_MAX_FILES"

	defaultMaxBytes     = int64(64) << 30
	defaultMaxFileBytes = int64(16) << 30
	defaultMaxFiles     = 4096
)

// Limits cap what extraction may write.
type Limits struct {
	MaxBytes     int64
	MaxFileBytes int64
	MaxFiles     int
}

// LimitsFromEnv reads the caps, falling back to the defaults on a bad value.
func LimitsFromEnv(getenv func(string) string) Limits {
	// ref: acf0ff8500b1
	num := func(name string, def int64) int64 {
		if v, err := strconv.ParseInt(getenv(name), 10, 64); err == nil && v > 0 {
			return v
		}
		return def
	}
	return Limits{
		MaxBytes:     num(EnvMaxBytes, defaultMaxBytes),
		MaxFileBytes: num(EnvMaxFileBytes, defaultMaxFileBytes),
		MaxFiles:     int(num(EnvMaxFiles, defaultMaxFiles)),
	}
}

// Extract unpacks r into dir. It accepts regular files only, with relative
// paths that stay inside dir, and stops at the caps.
func Extract(r io.Reader, dir string, lim Limits) error {
	tr := tar.NewReader(r)
	var total int64
	count := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read bundle: %w", err)
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("bundle entry %q is not a regular file, refusing it", hdr.Name)
		}
		if err := checkRel(hdr.Name); err != nil {
			return err
		}
		count++
		total += hdr.Size
		if count > lim.MaxFiles || total > lim.MaxBytes || hdr.Size > lim.MaxFileBytes || hdr.Size < 0 {
			return fmt.Errorf("bundle exceeds the size limits (%s, %s, %s) at %q", EnvMaxBytes, EnvMaxFileBytes, EnvMaxFiles, hdr.Name)
		}
		dest := filepath.Join(dir, filepath.FromSlash(hdr.Name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return fmt.Errorf("create bundle directory: %w", err)
		}
		f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // dest is checked relative and under dir
		if err != nil {
			return fmt.Errorf("create %s: %w", hdr.Name, err)
		}
		n, cerr := io.Copy(f, io.LimitReader(tr, hdr.Size))
		if err := f.Close(); cerr == nil {
			cerr = err
		}
		if cerr != nil || n != hdr.Size {
			return fmt.Errorf("write %s: %w", hdr.Name, cerr)
		}
	}
}
