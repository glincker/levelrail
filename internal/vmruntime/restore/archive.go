// Package restore puts a `vm export` archive back. The archive is untrusted: everything is checked
// and rewritten on the Mac before the VM is touched.
package restore

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// Entry names `vm export` writes.
const (
	dataEntry      = "vm-data.tar"
	settingsEntry  = "settings.json"
	inventoryEntry = "volumes.json"
	volumesDir     = "volumes/"

	dataRoot    = "data"
	tokenEntry  = dataRoot + "/desktop-token"
	maxJSON     = 1 << 20
	setIDBits   = 0o6000
	xattrPrefix = "SCHILY.xattr."
)

// Env names and defaults for the size limits.
const (
	EnvMaxGiB     = "APP_VM_RESTORE_MAX_GIB"
	EnvMaxEntries = "APP_VM_RESTORE_MAX_ENTRIES"
	EnvReserveGiB = "APP_VM_RESTORE_RESERVE_GIB"

	defaultMaxGiB     = 200
	defaultMaxEntries = 5_000_000
	defaultReserveGiB = 5

	sparsePrefix = "GNU.sparse."
)

// ErrUnsafe means the archive is not one `vm export` would write.
var ErrUnsafe = errors.New("refusing the archive")

func unsafef(format string, a ...any) error {
	// ref: ff3ebc2c00e0
	return fmt.Errorf("%w: "+format, append([]any{ErrUnsafe}, a...)...)
}

var volumeNameRe = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,254}$`)

// Limits bound what an archive may unpack to.
type Limits struct {
	Bytes   int64
	Entries int
	Reserve int64 // Mac disk space staging never uses
	// ReserveSet means the operator chose the reserve, so the archive's size does not change it.
	ReserveSet bool
}

// minReserve is the least left free for the running VM, whatever the archive size.
const minReserve = int64(1) << 30

// ForArchive lowers the default reserve for a small archive.
func (l Limits) ForArchive(size int64) Limits {
	if !l.ReserveSet {
		l.Reserve = min(l.Reserve, max(minReserve, size))
	}
	return l
}

func gibText(n int64) string { return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30)) }

// Within caps the limit at what the Mac can hold. A full Mac disk can damage a running VM.
func (l Limits) Within(free int64) (Limits, error) {
	if free <= l.Reserve {
		return l, fmt.Errorf("only %s are free and %s are kept in reserve (%s); free some space first", gibText(free), gibText(l.Reserve), EnvReserveGiB)
	}
	l.Bytes = min(l.Bytes, free-l.Reserve)
	return l, nil
}

// LimitsFromEnv reads the limits.
func LimitsFromEnv(lookup func(string) (string, bool)) (Limits, error) {
	get := func(name string, def int) (int, error) {
		v, ok := lookup(name)
		if !ok || strings.TrimSpace(v) == "" {
			return def, nil
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%s: %q is not a positive number", name, v)
		}
		return n, nil
	}
	gib, err := get(EnvMaxGiB, defaultMaxGiB)
	if err != nil {
		return Limits{}, err
	}
	n, err := get(EnvMaxEntries, defaultMaxEntries)
	if err != nil {
		return Limits{}, err
	}
	reserve, err := get(EnvReserveGiB, defaultReserveGiB)
	set, _ := lookup(EnvReserveGiB)
	return Limits{Bytes: int64(gib) << 30, Entries: n, Reserve: int64(reserve) << 30, ReserveSet: strings.TrimSpace(set) != ""}, err
}

// RoomForVM refuses a restore the Mac cannot hold: the upload and the unpacked copy both grow
// the VM disk, which lives on this disk.
func (l Limits) RoomForVM(free int64, s Staged) error {
	if need := 2*s.Total() + l.Reserve; free < need {
		return fmt.Errorf("the restore needs %s free on this Mac, reserve included, and there are %s; free some space first", gibText(need), gibText(free))
	}
	return nil
}

// Volume is one checked volume, staged as a tar on the Mac.
type Volume struct {
	Name string
	Tar  string
	Size int64
}

// Staged is a fully checked archive.
type Staged struct {
	DataTar  string
	DataSize int64
	Volumes  []Volume
}

// Total is the size of everything staged.
func (s Staged) Total() int64 {
	n := s.DataSize
	for _, v := range s.Volumes {
		n += v.Size
	}
	return n
}

type budget struct {
	bytes   int64
	entries int
}

func (b *budget) take(size int64) error {
	b.entries--
	if size < 0 || size > b.bytes || b.entries < 0 {
		return unsafef("it is larger than the limit (%s, %s)", EnvMaxGiB, EnvMaxEntries)
	}
	b.bytes -= size
	return nil
}

// Stage checks the plain (decrypted) archive and writes clean tars into dir. File names on the
// Mac never come from the archive.
func Stage(r io.Reader, dir string, l Limits) (Staged, error) {
	var s Staged
	b := &budget{bytes: l.Bytes, entries: l.Entries}
	var listed []string
	seen := map[string]bool{}
	in := tar.NewReader(r)
	for {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return s, unsafef("not a readable archive: %v", err)
		}
		if h.Typeflag != tar.TypeReg || sparse(h) {
			return s, unsafef("entry %q is not a plain file", h.Name)
		}
		if seen[h.Name] {
			return s, unsafef("entry %q appears twice", h.Name)
		}
		seen[h.Name] = true
		switch name, isVolume := strings.CutPrefix(h.Name, volumesDir); {
		case h.Name == dataEntry:
			s.DataTar = filepath.Join(dir, "data.tar")
			if s.DataSize, err = cleanTar(s.DataTar, in, dataRoot, b); err != nil {
				return s, fmt.Errorf("server data: %w", err)
			}
		case h.Name == settingsEntry:
			// Host settings (ports, shares, private hosts) are never taken from an archive.
			if h.Size > maxJSON {
				return s, unsafef("%s is too large", h.Name)
			}
		case h.Name == inventoryEntry:
			var inv struct {
				Volumes []struct {
					Name string `json:"name"`
				} `json:"volumes"`
			}
			if h.Size > maxJSON || json.NewDecoder(io.LimitReader(in, maxJSON)).Decode(&inv) != nil {
				return s, unsafef("%s cannot be read", h.Name)
			}
			for _, v := range inv.Volumes {
				listed = append(listed, v.Name)
			}
		case isVolume:
			vol, ok := strings.CutSuffix(name, ".tar")
			if !ok || !volumeNameRe.MatchString(vol) {
				return s, unsafef("unexpected entry %q", h.Name)
			}
			staged := filepath.Join(dir, fmt.Sprintf("volume-%d.tar", len(s.Volumes)))
			size, err := cleanTar(staged, in, "", b)
			if err != nil {
				return s, fmt.Errorf("volume %s: %w", vol, err)
			}
			s.Volumes = append(s.Volumes, Volume{Name: vol, Tar: staged, Size: size})
		default:
			return s, unsafef("unexpected entry %q", h.Name)
		}
	}
	if s.DataTar == "" {
		return s, unsafef("it has no server data")
	}
	var have []string
	for _, v := range s.Volumes {
		have = append(have, v.Name)
	}
	slices.Sort(have)
	slices.Sort(listed)
	if !slices.Equal(have, listed) {
		return s, unsafef("the volumes do not match its list, it may be cut short")
	}
	return s, nil
}

// cleanTar rewrites a tar, so the guest's tar only ever reads headers written here. root, when
// set, is the folder every entry must be under, and links may not leave it.
func cleanTar(dst string, r io.Reader, root string, b *budget) (size int64, err error) {
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // our staging folder
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	in, out := tar.NewReader(r), tar.NewWriter(f)
	links, files := map[string]bool{}, map[string]bool{}
	for {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, unsafef("not a readable tar: %v", err)
		}
		name, ok := cleanName(h.Name, root)
		if !ok {
			return 0, unsafef("path %q", h.Name)
		}
		// Writing through a link would leave the folder.
		for p := name; p != "." && p != "/"; p = path.Dir(p) {
			if links[p] {
				return 0, unsafef("path %q goes through or replaces a link", h.Name)
			}
		}
		// A few bytes of sparse entry expand to any size; export never writes one.
		if h.Typeflag == tar.TypeGNUSparse || sparse(h) {
			return 0, unsafef("%q is a sparse file", h.Name)
		}
		if err := b.take(h.Size); err != nil {
			return 0, err
		}
		// An old export must not bring its sign-in token back; the server makes a new one.
		if root == dataRoot && (name == tokenEntry || name == tokenEntry+".sha256") {
			continue
		}
		n := &tar.Header{Typeflag: h.Typeflag, Name: name, Mode: h.Mode & 0o7777, Uid: h.Uid, Gid: h.Gid, ModTime: h.ModTime, Format: tar.FormatPAX}
		// The top folder becomes a live folder, so it cannot be a link or a file.
		if (name == "." || name == root) && h.Typeflag != tar.TypeDir {
			return 0, unsafef("%q is not a folder", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeFifo:
			if root != "" {
				return 0, unsafef("%q is a special file", h.Name)
			}
		case tar.TypeDir:
			n.Name += "/"
		case tar.TypeReg:
			if root != "" && h.Mode&setIDBits != 0 {
				return 0, unsafef("%q has a set-id bit", h.Name)
			}
			n.Size = h.Size
			files[name] = true
		case tar.TypeSymlink:
			if h.Linkname == "" || (root != "" && !staysUnder(name, h.Linkname, root)) {
				return 0, unsafef("link %q points outside", h.Name)
			}
			n.Linkname = h.Linkname
			links[name] = true
			delete(files, name)
		case tar.TypeLink:
			target, ok := cleanName(h.Linkname, root)
			if !ok || !files[target] {
				return 0, unsafef("hard link %q does not point at an earlier file", h.Name)
			}
			n.Linkname = target
		default:
			return 0, unsafef("%q is a device or special file", h.Name)
		}
		for k, v := range h.PAXRecords {
			if root == "" && strings.HasPrefix(k, xattrPrefix+"user.") {
				if n.PAXRecords == nil {
					n.PAXRecords = map[string]string{}
				}
				n.PAXRecords[k] = v
			}
		}
		if err := out.WriteHeader(n); err != nil {
			return 0, err
		}
		if n.Size > 0 {
			if _, err := io.CopyN(out, in, n.Size); err != nil {
				return 0, unsafef("%q is cut short: %v", h.Name, err)
			}
			size += n.Size
		}
	}
	return size, out.Close()
}

func sparse(h *tar.Header) bool {
	for k := range h.PAXRecords {
		if strings.HasPrefix(k, sparsePrefix) {
			return true
		}
	}
	return false
}

func cleanName(raw, root string) (string, bool) {
	name := strings.TrimSuffix(strings.TrimPrefix(raw, "./"), "/")
	if name == "" {
		name = "."
	}
	if strings.ContainsRune(name, 0) || path.IsAbs(name) || name != path.Clean(name) || name == ".." || strings.HasPrefix(name, "../") {
		return "", false
	}
	if root != "" && name != root && !strings.HasPrefix(name, root+"/") {
		return "", false
	}
	return name, true
}

func staysUnder(name, target, root string) bool {
	// "a/.." reads as harmless but leaves the folder when a is itself a link.
	if path.IsAbs(target) || target != path.Clean(target) {
		return false
	}
	to := path.Join(path.Dir(name), target)
	return to == root || strings.HasPrefix(to, root+"/")
}
