package selfupgrade

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// ArchiveDir is the directory under the data dir that holds data volume archives.
const ArchiveDir = "upgrade-archives"

const (
	archiveSuffix     = ".tar.gz"
	archiveSumSuffix  = ".sha256"
	asidePrefix       = ".before-rollback-"
	stagingPrefix     = ".upgrade-restore-"
	defaultArchives   = 2
	dataCopiesOnDisk  = 2
	maxArchiveEntries = 5_000_000
)

// ErrArchive marks a data archive that could not be written or does not match what was read.
var ErrArchive = errors.New("the data volume archive is not usable")

// keptInPlace are top-level entries an upgrade never rewrites: stored backups,
// caches and this package's own state. They are neither archived nor restored.
var keptInPlace = []string{
	JournalDir, WorkDirName, ArchiveDir, RestorePointDir,
	"control-plane-backups", "peer-backups", "pipeline-step-cache", "pipeline-artifacts", "lost+found",
	// The after restore marker (orphans.HoldFilename) guards the very restore this package does.
	"after-restore.json",
}

// KeptInPlace reports whether an upgrade leaves the top-level entry name alone.
func KeptInPlace(name string) bool { return isKeptInPlace(name) }

func isKeptInPlace(name string) bool {
	// ref: f902fb0fc7be
	return slices.Contains(keptInPlace, name) || strings.HasPrefix(name, asidePrefix) || strings.HasPrefix(name, stagingPrefix) ||
		strings.HasPrefix(name, ".verify-backup-") || strings.HasPrefix(name, "migrate-check-")
}

// DataSize is how many bytes an archive of dataDir reads.
func DataSize(dataDir string) (int64, error) {
	var n int64
	err := walkData(context.Background(), dataDir, func(_, _ string, fi fs.FileInfo) error {
		if fi.Mode().IsRegular() {
			n += fi.Size()
		}
		return nil
	})
	return n, err
}

// PlanContainerDisk estimates the space a container upgrade needs: the archive
// and its restored copy, the database copies and the new image.
func PlanContainerDisk(free int64, freeErr error, dataBytes, dbBytes, imageBytes int64, floorEnv string) DiskReport {
	need := dataBytes*dataCopiesOnDisk + dbBytes*dbCopiesPerUpgrade + imageBytes
	if f, err := strconv.ParseInt(floorEnv, 10, 64); err == nil && f > need {
		need = f
	}
	r := DiskReport{DBBytes: dbBytes, RequiredBytes: need}
	if freeErr == nil {
		r.Known, r.FreeBytes, r.OK = true, free, free >= need
	}
	return r
}

func walkData(ctx context.Context, dataDir string, fn func(path, rel string, fi fs.FileInfo) error) error {
	return filepath.WalkDir(dataDir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if p == dataDir {
			return nil
		}
		rel, err := filepath.Rel(dataDir, p)
		if err != nil {
			return err
		}
		if filepath.Dir(p) == filepath.Clean(dataDir) && isKeptInPlace(e.Name()) {
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return fn(p, rel, fi)
	})
}

// ArchiveInfo describes a written and verified archive.
type ArchiveInfo struct {
	Path  string
	Files int
	Bytes int64
}

// CreateArchive writes dataDir to a new archive for attempt id, reads it back
// and compares every file with what was read from disk. The service must be
// stopped. The archive holds keys, so it is owner-only like the data itself.
func CreateArchive(ctx context.Context, dataDir, id string) (ArchiveInfo, error) {
	if !validID(id) {
		return ArchiveInfo{}, fmt.Errorf("%w: invalid attempt id", ErrArchive)
	}
	dir := filepath.Join(dataDir, ArchiveDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ArchiveInfo{}, fmt.Errorf("%w: %w", ErrArchive, err)
	}
	out := ArchiveInfo{Path: filepath.Join(dir, id+archiveSuffix)}
	sums, err := writeArchive(ctx, dataDir, out.Path, &out)
	if err == nil {
		err = verifyArchive(ctx, out.Path, sums)
	}
	var sum string
	if err == nil {
		sum, err = fileSum(out.Path)
	}
	if err == nil {
		err = os.WriteFile(out.Path+archiveSumSuffix, []byte(sum+"\n"), 0o600)
	}
	if err != nil {
		_ = os.Remove(out.Path)
		return ArchiveInfo{}, fmt.Errorf("%w: %w", ErrArchive, err)
	}
	return out, nil
}

func writeArchive(ctx context.Context, dataDir, dst string, info *ArchiveInfo) (sums map[string]string, err error) {
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // validated id under the data dir
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	// The service is down while this runs, so speed matters more than size.
	gz, err := gzip.NewWriterLevel(f, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	tw := tar.NewWriter(gz)
	sums = map[string]string{}
	err = walkData(ctx, dataDir, func(p, rel string, fi fs.FileInfo) error {
		link := ""
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			var lerr error
			if link, lerr = os.Readlink(p); lerr != nil {
				return lerr
			}
		case !fi.IsDir() && !fi.Mode().IsRegular():
			return nil // sockets are recreated at start
		}
		h, err := tar.FileInfoHeader(fi, link)
		if err != nil {
			return err
		}
		h.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if !fi.Mode().IsRegular() {
			sums[h.Name] = ""
			return nil
		}
		in, err := os.Open(p) //nolint:gosec // walked from the data dir
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		sha := sha256.New()
		if _, err := io.CopyN(io.MultiWriter(tw, sha), in, h.Size); err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		sums[h.Name] = hex.EncodeToString(sha.Sum(nil))
		info.Files++
		info.Bytes += h.Size
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := errors.Join(tw.Close(), gz.Close(), f.Sync()); err != nil {
		return nil, err
	}
	return sums, nil
}

func verifyArchive(ctx context.Context, path string, want map[string]string) error {
	seen := 0
	err := readArchive(ctx, path, func(h *tar.Header, r io.Reader) error {
		sum, ok := want[strings.TrimSuffix(h.Name, "/")]
		if !ok {
			return fmt.Errorf("unexpected entry %q", h.Name)
		}
		seen++
		if h.Typeflag != tar.TypeReg {
			return nil
		}
		sha := sha256.New()
		if _, err := io.CopyN(sha, r, h.Size); err != nil {
			return err
		}
		if hex.EncodeToString(sha.Sum(nil)) != sum {
			return fmt.Errorf("%s differs from the file on disk", h.Name)
		}
		return nil
	})
	if err == nil && seen != len(want) {
		err = fmt.Errorf("holds %d of %d entries", seen, len(want))
	}
	return err
}

func readArchive(ctx context.Context, path string, fn func(h *tar.Header, r io.Reader) error) error {
	f, err := os.Open(path) //nolint:gosec // archive path recorded by the upgrade itself
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for range maxArchiveEntries {
		if err := ctx.Err(); err != nil {
			return err
		}
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			// Drain so the gzip checksum of the whole stream is checked.
			_, err = io.Copy(io.Discard, gz) //nolint:gosec // our own archive, already bounded by its entries
			return err
		}
		if err != nil {
			return err
		}
		if !filepath.IsLocal(filepath.FromSlash(h.Name)) {
			return fmt.Errorf("unsafe entry %q", h.Name)
		}
		if err := fn(h, tr); err != nil {
			return err
		}
	}
	return errors.New("too many entries")
}

// RestoreArchive makes dataDir match the archive again. It unpacks beside the
// live files first, then swaps by rename, and returns where the replaced files
// were kept. It can be repeated after an interruption.
func RestoreArchive(ctx context.Context, dataDir, archive string, now time.Time) (string, error) {
	raw, err := os.ReadFile(archive + archiveSumSuffix) //nolint:gosec // written next to the archive
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrArchive, err)
	}
	if got, err := fileSum(archive); err != nil || got != strings.TrimSpace(string(raw)) {
		return "", errors.Join(fmt.Errorf("%w: its checksum changed since it was written", ErrArchive), err)
	}
	staging, err := os.MkdirTemp(dataDir, stagingPrefix+"*")
	if err != nil {
		return "", err
	}
	first := staging
	defer func() { _ = os.RemoveAll(first) }()
	if err := readArchive(ctx, archive, func(h *tar.Header, r io.Reader) error { return unpack(first, h, r) }); err != nil {
		return "", fmt.Errorf("%w: %w", ErrArchive, err)
	}
	if err := prepareRestoredDB(ctx, filepath.Join(staging, archiveDBFile), now); err != nil {
		// The edits failed, not the archive: its checksum matched. An unedited database behind the
		// after restore marker is better than no server at all.
		plain, perr := os.MkdirTemp(dataDir, stagingPrefix+"*")
		if perr != nil {
			return "", errors.Join(err, perr)
		}
		defer func() { _ = os.RemoveAll(plain) }()
		if perr := readArchive(ctx, archive, func(h *tar.Header, r io.Reader) error { return unpack(plain, h, r) }); perr != nil {
			return "", errors.Join(err, fmt.Errorf("%w: %w", ErrArchive, perr))
		}
		staging = plain
	}
	aside := filepath.Join(dataDir, asidePrefix+now.UTC().Format("20060102T150405.000Z"))
	if err := os.Mkdir(aside, 0o700); err != nil {
		return "", err
	}
	live, err := os.ReadDir(dataDir)
	if err != nil {
		return "", err
	}
	// Everything the failed release left goes aside, so a stale database WAL
	// can never be replayed onto the restored file.
	var moved []string
	for _, e := range live {
		if isKeptInPlace(e.Name()) {
			continue
		}
		if err := os.Rename(filepath.Join(dataDir, e.Name()), filepath.Join(aside, e.Name())); err != nil {
			undoMoves(dataDir, aside, moved)
			return "", fmt.Errorf("move %s aside: %w", e.Name(), err)
		}
		moved = append(moved, e.Name())
	}
	staged, err := os.ReadDir(staging)
	if err != nil {
		undoMoves(dataDir, aside, moved)
		return "", err
	}
	for i, e := range staged {
		if err := os.Rename(filepath.Join(staging, e.Name()), filepath.Join(dataDir, e.Name())); err != nil {
			// All or nothing: a server must never start on half of its data.
			for _, p := range staged[:i] {
				_ = os.Rename(filepath.Join(dataDir, p.Name()), filepath.Join(staging, p.Name()))
			}
			undoMoves(dataDir, aside, moved)
			return "", fmt.Errorf("put %s back: %w", e.Name(), err)
		}
	}
	return aside, nil
}

// archiveDBFile is the control plane database inside a data directory archive.
const archiveDBFile = "levelrail.db"

// sqliteHeader starts every SQLite database file.
const sqliteHeader = "SQLite format 3\x00"

// prepareRestoredDB keeps an old database from deleting things on its first run. A file no server
// can open is put back untouched, because it cannot run anything either.
func prepareRestoredDB(ctx context.Context, path string, now time.Time) error {
	f, err := os.Open(path) //nolint:gosec // inside our own staging directory
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open restored database: %w", err)
	}
	head := make([]byte, len(sqliteHeader))
	n, err := io.ReadFull(f, head)
	_ = f.Close()
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("read restored database: %w", err)
	}
	if string(head[:n]) != sqliteHeader {
		return nil
	}
	if err := store.KeepRestoredAppExpiries(ctx, path); err != nil {
		return err
	}
	return store.ClearRestoredRemovals(ctx, path, now)
}

// undoMoves puts entries set aside back and drops the then empty directory.
func undoMoves(dataDir, aside string, names []string) {
	for _, n := range names {
		_ = os.Rename(filepath.Join(aside, n), filepath.Join(dataDir, n))
	}
	_ = os.Remove(aside)
}

func unpack(root string, h *tar.Header, r io.Reader) error {
	dst := filepath.Join(root, filepath.FromSlash(h.Name))
	mode := h.FileInfo().Mode().Perm()
	switch h.Typeflag {
	case tar.TypeDir:
		if err := os.MkdirAll(dst, 0o700); err != nil {
			return err
		}
		// Owner access stays so the entries below can still be written.
		mode |= 0o700
	case tar.TypeSymlink:
		if err := os.Symlink(h.Linkname, dst); err != nil {
			return err
		}
		_ = os.Lchown(dst, h.Uid, h.Gid)
		return nil
	case tar.TypeReg:
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // local name under the staging dir
		if err != nil {
			return err
		}
		_, err = io.CopyN(f, r, h.Size)
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unexpected entry type for %q", h.Name)
	}
	// Only root can give files away; as the owning user this is a no-op.
	_ = os.Lchown(dst, h.Uid, h.Gid)
	return os.Chmod(dst, mode)
}

// PruneArchives keeps the newest keep archives and, of the data set aside by
// rollbacks, only the newest.
func PruneArchives(dataDir string, keep int) {
	if keep <= 0 {
		keep = defaultArchives
	}
	type item struct {
		path string
		at   time.Time
	}
	drop := func(items []item, keep int) {
		slices.SortFunc(items, func(a, b item) int { return b.at.Compare(a.at) })
		for i := keep; i < len(items); i++ {
			_ = os.RemoveAll(items[i].path)
			_ = os.Remove(items[i].path + archiveSumSuffix)
		}
	}
	list := func(dir string, match func(string) bool) []item {
		var out []item
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if fi, err := e.Info(); err == nil && match(e.Name()) {
				out = append(out, item{filepath.Join(dir, e.Name()), fi.ModTime()})
			}
		}
		return out
	}
	drop(list(filepath.Join(dataDir, ArchiveDir), func(n string) bool { return strings.HasSuffix(n, archiveSuffix) }), keep)
	drop(list(dataDir, func(n string) bool { return strings.HasPrefix(n, asidePrefix) }), 1)
	drop(list(dataDir, func(n string) bool { return strings.HasPrefix(n, stagingPrefix) }), 0)
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // archive path recorded by the upgrade itself
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
