package deploy

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

const (
	// EnvStaticPrecompress set to "off" or a false value stops publish from writing sidecars.
	EnvStaticPrecompress = "APP_STATIC_PRECOMPRESS"
	// EnvStaticPrecompressMinLength is the smallest file publish compresses.
	EnvStaticPrecompressMinLength = "APP_STATIC_PRECOMPRESS_MIN_LENGTH"
	// EnvStaticPrecompressBrotliQuality trades publish time for size (0 to 11).
	EnvStaticPrecompressBrotliQuality = "APP_STATIC_PRECOMPRESS_BROTLI_QUALITY"

	defaultStaticPrecompressMinBytes = 1024
	// 11 is much slower for a few percent.
	defaultStaticPrecompressBrotliQuality = 9
	// The list sits beside the tree, so it is never served and follows it on rollback.
	precompressListSuffix = ".precompressed.json"
	// Browsers refuse zstd content with a larger window.
	zstdHTTPWindow = 8 << 20
)

// Images, fonts such as woff2, media and archives are already compressed.
var compressibleExts = map[string]bool{
	".html": true, ".htm": true, ".css": true, ".js": true, ".mjs": true, ".json": true,
	".map": true, ".svg": true, ".xml": true, ".txt": true, ".csv": true, ".md": true,
	".wasm": true, ".webmanifest": true, ".ttf": true, ".otf": true,
}

type sidecarEncoder struct {
	suffix string
	wrap   func(io.Writer) (io.WriteCloser, error)
}

var sidecarEncoders = []sidecarEncoder{
	{".br", func(w io.Writer) (io.WriteCloser, error) { return brotli.NewWriterLevel(w, staticBrotliQuality()), nil }},
	{".zst", func(w io.Writer) (io.WriteCloser, error) {
		return zstd.NewWriter(w, zstd.WithEncoderLevel(zstd.SpeedBetterCompression),
			zstd.WithWindowSize(zstdHTTPWindow), zstd.WithEncoderConcurrency(1))
	}},
	{".gz", func(w io.Writer) (io.WriteCloser, error) { return gzip.NewWriterLevel(w, gzip.BestCompression) }},
}

func staticPrecompressEnabled() bool {
	// ref: ae6348dabdbb
	raw := strings.TrimSpace(os.Getenv(EnvStaticPrecompress))
	if strings.EqualFold(raw, "off") {
		return false
	}
	on, err := strconv.ParseBool(raw)
	return err != nil || on
}

func staticPrecompressMinBytes() int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(os.Getenv(EnvStaticPrecompressMinLength)), 10, 64)
	if err != nil || n < 0 {
		return defaultStaticPrecompressMinBytes
	}
	return n
}

func staticBrotliQuality() int {
	n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(EnvStaticPrecompressBrotliQuality)))
	if err != nil || n < brotli.BestSpeed || n > brotli.BestCompression {
		return defaultStaticPrecompressBrotliQuality
	}
	return n
}

func precompressListPath(dir string) string { return filepath.Clean(dir) + precompressListSuffix }

// generatedSidecars lists the files publish added to the tree at dir.
func generatedSidecars(dir string) []string {
	raw, err := os.ReadFile(precompressListPath(dir))
	if err != nil {
		return nil
	}
	var names []string
	if json.Unmarshal(raw, &names) != nil {
		return nil
	}
	return names
}

// precompressStaticTree writes sidecars beside the compressible files of dir.
// It only logs failures: an uncompressed site still serves.
func precompressStaticTree(ctx context.Context, dir string, logger *slog.Logger) {
	if err := writeStaticSidecars(ctx, dir); err != nil {
		logger.Warn("deploy: precompress static files", slog.String("dir", dir), slog.String("error", err.Error()))
	}
}

func writeStaticSidecars(ctx context.Context, dir string) (err error) {
	// A list from an earlier publish must not hide new files from the digest.
	if err := os.Remove(precompressListPath(dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("clear sidecar list: %w", err)
	}
	if !staticPrecompressEnabled() {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open tree: %w", err)
	}
	defer root.Close() //nolint:errcheck // handle only used for confined writes

	minBytes := staticPrecompressMinBytes()
	var sources, written []string
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || !compressibleExts[strings.ToLower(path.Ext(p))] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() >= minBytes {
			sources = append(sources, p)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("list files: %w", err)
	}

	// The list is written even after a failure, so it always covers what exists.
	defer func() {
		if len(written) == 0 {
			return
		}
		raw, merr := json.Marshal(written)
		if merr == nil {
			merr = os.WriteFile(precompressListPath(dir), raw, 0o600)
		}
		if merr != nil {
			// Unlisted sidecars would change the tree's digest, so take them back.
			for _, name := range written {
				_ = root.Remove(filepath.FromSlash(name))
			}
			err = errors.Join(err, fmt.Errorf("write sidecar list: %w", merr))
		}
	}()

	var errs []error
	for _, src := range sources {
		for _, enc := range sidecarEncoders {
			if cerr := ctx.Err(); cerr != nil {
				return errors.Join(append(errs, cerr)...)
			}
			ok, werr := writeSidecar(root, src, enc)
			if werr != nil {
				errs = append(errs, fmt.Errorf("%s%s: %w", src, enc.suffix, werr))
			} else if ok {
				written = append(written, src+enc.suffix)
			}
		}
	}
	return errors.Join(errs...)
}

// writeSidecar compresses src through a temporary file, so a half written
// sidecar is never served. It keeps nothing the build shipped or that does not shrink.
func writeSidecar(root *os.Root, src string, enc sidecarEncoder) (kept bool, err error) {
	name := filepath.FromSlash(src)
	dest := name + enc.suffix
	if _, err := root.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	in, err := root.Open(name)
	if err != nil {
		return false, err
	}
	defer in.Close() //nolint:errcheck // read-only handle
	tmp := dest + ".partial"
	out, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return false, err
	}
	defer func() {
		_ = out.Close()
		if !kept {
			_ = root.Remove(tmp)
		}
	}()
	w, err := enc.wrap(out)
	if err != nil {
		return false, err
	}
	n, err := io.Copy(w, in)
	if err = errors.Join(err, w.Close()); err != nil {
		return false, err
	}
	info, err := out.Stat()
	if err != nil || info.Size() >= n {
		return false, err
	}
	if err := out.Close(); err != nil {
		return false, err
	}
	if err := root.Rename(tmp, dest); err != nil {
		return false, err
	}
	return true, nil
}

// removeGeneratedSidecars deletes the listed files from the tree at dir.
func removeGeneratedSidecars(dir string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open tree: %w", err)
	}
	defer root.Close() //nolint:errcheck // handle only used for confined removal
	for _, name := range slices.Compact(names) {
		if err := root.Remove(filepath.FromSlash(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %q: %w", name, err)
		}
	}
	return nil
}
