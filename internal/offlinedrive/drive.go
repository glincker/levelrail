// Package offlinedrive keeps a checked copy of backups on a drive that is only
// sometimes plugged in. It never formats or mounts, and deletes only its own
// unfinished files. The drive is not trusted: mount it nodev,nosuid,noexec.
package offlinedrive

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	// MarkerName is the file that makes a folder a backup drive. Without it nothing is written.
	MarkerName = ".levelrail-drive.json"
	// BackupsDir holds the copies, laid out by object key.
	BackupsDir = "levelrail-backups"

	manifestSuffix = ".manifest.json"
	partialSuffix  = ".partial"
	// maxMetaBytes bounds a marker or manifest read from a drive nobody trusts.
	maxMetaBytes = 64 << 10
)

var (
	// ErrNoMarker means the path holds no backup drive right now.
	ErrNoMarker = errors.New("no backup drive marker here: the drive is not plugged in, not mounted, or was never set up")
	// ErrSameDisk means the folder is on a disk it must not fill, usually an empty mount folder.
	ErrSameDisk = errors.New("this folder is not a separately mounted drive (it shares a disk with its parent folder, the system or the Levelrail data): mount the drive there first")
	// ErrUnsupported means this platform cannot tell disks apart.
	ErrUnsupported = errors.New("offline backup drives are not supported on this platform")
)

// DeviceFunc reports which disk a file is on.
type DeviceFunc func(os.FileInfo) (uint64, bool)

// Marker identifies one prepared drive.
type Marker struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
}

// Drive is an opened, verified backup drive. Writes go through its root handle, so
// an unmount during a pass can never redirect them to the folder underneath.
type Drive struct {
	Marker Marker
	root   *os.Root
	path   string
}

// Close releases the drive so it can be unmounted.
func (d *Drive) Close() error { return d.root.Close() }

func openRoot(dir string) (*os.Root, error) {
	// ref: f693ac6bee75
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("%q is not an absolute path", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open drive folder: %w", err)
	}
	return root, nil
}

// separateDisk requires dir to be a mount point on a disk none of avoid uses.
func separateDisk(root *os.Root, dir string, avoid []string, device DeviceFunc) error {
	native := device == nil
	if native {
		device = deviceOf
	}
	info, err := root.Stat(".")
	if err != nil {
		return fmt.Errorf("stat drive folder: %w", err)
	}
	dev, ok := device(info)
	if !ok {
		return ErrUnsupported
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("resolve drive folder: %w", err)
	}
	system := append([]string{string(filepath.Separator)}, avoid...)
	others := append([]string{filepath.Dir(resolved)}, system...)
	for _, other := range others {
		oi, err := os.Stat(other)
		if err != nil {
			return fmt.Errorf("stat %s: %w", other, err)
		}
		if od, ok := device(oi); ok && od == dev {
			return ErrSameDisk
		}
	}
	// A given DeviceFunc stands in for the real system, mounts included.
	if native {
		return checkSystemMounts(dir, system)
	}
	return nil
}

func readMarker(root *os.Root) (Marker, error) {
	raw, err := readSmall(root, MarkerName)
	if errors.Is(err, fs.ErrNotExist) {
		return Marker{}, ErrNoMarker
	}
	if err != nil {
		return Marker{}, fmt.Errorf("read drive marker: %w", err)
	}
	var m Marker
	if err := json.Unmarshal(raw, &m); err != nil || m.ID == "" {
		return Marker{}, fmt.Errorf("drive marker %s is damaged", MarkerName)
	}
	return m, nil
}

// openRegular opens a file on the drive without ever blocking on a pipe or device.
func openRegular(root *os.Root, name string) (*os.File, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|nonBlock, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%s on the drive is not a regular file", name)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// readSmall reads a marker or manifest, refusing anything oversized.
func readSmall(root *os.Root, name string) ([]byte, error) {
	f, err := openRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxMetaBytes+1))
	if err == nil && len(raw) > maxMetaBytes {
		err = fmt.Errorf("%s on the drive is larger than %d bytes", name, maxMetaBytes)
	}
	return raw, err
}

// Open returns the drive at dir when it carries a marker and is a separate disk.
// An unmarked folder is just an absent drive, so ErrSameDisk means a real mistake.
// avoid lists further folders whose disk the drive must not share.
func Open(dir string, avoid []string, device DeviceFunc) (*Drive, error) {
	root, err := openRoot(dir)
	if err != nil {
		return nil, err
	}
	m, err := readMarker(root)
	if err == nil {
		err = separateDisk(root, dir, avoid, device)
	}
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	return &Drive{Marker: m, root: root, path: dir}, nil
}

// Init marks dir as a backup drive. An existing marker is kept, never replaced.
func Init(dir string, avoid []string, device DeviceFunc, now time.Time) (Marker, bool, error) {
	root, err := openRoot(dir)
	if err != nil {
		return Marker{}, false, err
	}
	defer func() { _ = root.Close() }()
	if err := separateDisk(root, dir, avoid, device); err != nil {
		return Marker{}, false, err
	}
	m, err := readMarker(root)
	if err == nil {
		return m, false, nil
	}
	if !errors.Is(err, ErrNoMarker) {
		return Marker{}, false, err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return Marker{}, false, fmt.Errorf("make drive id: %w", err)
	}
	m = Marker{ID: hex.EncodeToString(b), CreatedAt: now.UTC()}
	raw, err := json.Marshal(m)
	if err != nil {
		return Marker{}, false, fmt.Errorf("encode drive marker: %w", err)
	}
	f, err := root.OpenFile(MarkerName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Marker{}, false, fmt.Errorf("write drive marker: %w", err)
	}
	_, werr := f.Write(raw)
	if err := errors.Join(werr, f.Sync(), f.Close()); err != nil {
		return Marker{}, false, fmt.Errorf("write drive marker: %w", err)
	}
	return m, true, nil
}

// Manifest sits next to each copy and is written last, so it marks a checked copy.
// The fields match the manifest written to a second backup destination.
type Manifest struct {
	HistoryID      string `json:"history_id"`
	Resource       string `json:"resource"`
	ResourceKind   string `json:"resource_kind"`
	ObjectKey      string `json:"object_key"`
	SizeBytes      int64  `json:"size_bytes"`
	ChecksumSHA256 string `json:"checksum_sha256"`
	Codec          string `json:"codec,omitempty"`
	ManifestDigest string `json:"manifest_digest,omitempty"`
	ManifestFiles  int64  `json:"manifest_files,omitempty"`
	ManifestBytes  int64  `json:"manifest_bytes,omitempty"`
	FinishedAt     string `json:"finished_at"`
}

// Inventory is what the drive's own files say is on it.
type Inventory struct {
	DriveID string `json:"drive_id"`
	Copies  int    `json:"copies"`
	Bytes   int64  `json:"bytes"`
	// Newest is when the most recent copied backup finished, empty when there is none.
	Newest string `json:"newest_backup,omitempty"`
}

// Inventory reads the manifests on the drive.
func (d *Drive) Inventory() (Inventory, error) {
	inv := Inventory{DriveID: d.Marker.ID}
	err := fs.WalkDir(d.root.FS(), BackupsDir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if p == BackupsDir && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		if e.IsDir() || !strings.HasSuffix(p, manifestSuffix) {
			return nil
		}
		m, ok := d.manifest(strings.TrimSuffix(p, manifestSuffix))
		if !ok {
			return nil
		}
		inv.Copies++
		inv.Bytes += m.SizeBytes
		inv.Newest = max(inv.Newest, m.FinishedAt)
		return nil
	})
	if err != nil {
		return inv, fmt.Errorf("list drive copies: %w", err)
	}
	return inv, nil
}

func (d *Drive) manifest(name string) (Manifest, bool) {
	raw, err := readSmall(d.root, name+manifestSuffix)
	if err != nil {
		return Manifest{}, false
	}
	var m Manifest
	if json.Unmarshal(raw, &m) != nil {
		return Manifest{}, false
	}
	return m, true
}

func objectName(key string) (string, error) {
	// A key ending like our own files could later be swept or read as a manifest.
	if !filepath.IsLocal(filepath.FromSlash(key)) || strings.HasSuffix(key, partialSuffix) || strings.HasSuffix(key, manifestSuffix) {
		return "", fmt.Errorf("unsafe object key %q", key)
	}
	return path.Join(BackupsDir, key), nil
}

// syncDir flushes directory entries so a pulled drive keeps the rename.
func (d *Drive) syncDir(name string) error {
	f, err := d.root.OpenFile(name, os.O_RDONLY|nonBlock, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// writeFile creates name's partial file afresh. Whatever sat there is removed,
// so a planted link or pipe is never written through.
func (d *Drive) writeFile(name string, src io.Reader) error {
	part := name + partialSuffix
	if err := d.root.Remove(part); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := d.root.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL|nonBlock, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%s on the drive is not a regular file", part)
	}
	if err != nil {
		return errors.Join(err, f.Close())
	}
	_, cerr := io.Copy(f, src)
	serr := f.Sync()
	if serr == nil {
		dropCache(f)
	}
	return errors.Join(cerr, serr, f.Close())
}

// removePartials deletes our own unfinished files, which would otherwise hold
// space. It is best effort: one that cannot be removed must not stop the copies.
func (d *Drive) removePartials(ctx context.Context) {
	_ = fs.WalkDir(d.root.FS(), BackupsDir, func(p string, e fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return fs.SkipAll
		case err == nil && !e.IsDir() && strings.HasSuffix(p, partialSuffix):
			_ = d.root.Remove(p)
		}
		return nil
	})
}
