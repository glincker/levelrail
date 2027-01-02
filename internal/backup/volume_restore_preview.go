package backup

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

var (
	// ErrNotVolumeArchive means the backup is not a file archive, such as a single database copy.
	ErrNotVolumeArchive = errNotAVolumeArchive
	// ErrVolumeUnchecked means the node cannot say whether the volume exists, so it is not mounted.
	ErrVolumeUnchecked = errors.New("backup: the node cannot check this volume")
	// ErrTooManyFiles means a side of the comparison holds more files than the cap.
	ErrTooManyFiles = errors.New("backup: too many files to compare")
)

// What a full volume restore does to one file.
const (
	RestoreChangeAdd       = "add"
	RestoreChangeOverwrite = "overwrite"
	RestoreChangeDelete    = "delete"
)

type fileKind byte

const (
	kindOther fileKind = iota
	kindRegular
	kindSymlink
)

// volumeFile is what one file looks like on either side of the comparison.
type volumeFile struct {
	kind  fileKind
	size  int64
	mtime int64
}

// VolumeListing is every file of a live volume by path; folders are not listed.
type VolumeListing struct {
	files map[string]volumeFile
	// Incomplete is set when files changed or vanished during the walk.
	Incomplete bool
}

// ListVolume reads the names, sizes and times of a live volume's files through a read only
// helper. A volume that does not exist yet is empty; it is never created by looking at it.
func ListVolume(ctx context.Context, rt docker.Runtime, volume string, maxFiles int) (VolumeListing, error) {
	// ref: 376bdbe17a97
	listing := VolumeListing{files: map[string]volumeFile{}}
	exists, err := volumePresent(ctx, rt, volume)
	if err != nil {
		return listing, err
	}
	if !exists {
		return listing, nil
	}
	id, err := createVolumeHelper(ctx, rt, volume, "volpreview", true)
	if err != nil {
		return listing, fmt.Errorf("backup: list volume %q: %w", volume, err)
	}
	defer func() { _ = docker.RemoveDetached(context.Background(), rt, id) }()

	// A file name may hold a newline, so records start with a marker no file can guess.
	marker, err := randomHelperSuffix()
	if err != nil {
		return listing, err
	}
	rc, err := rt.Exec(ctx, id, []string{"find", volumeMountPath, "!", "-type", "d", "-exec", "stat", "-c", marker + " %f %s %Y %n", "{}", "+"})
	if err != nil {
		return listing, fmt.Errorf("backup: list volume %q: %w", volume, err)
	}
	defer func() { _ = rc.Close() }()
	err = readListing(rc, marker+" ", maxFiles, listing.files)
	var exit *docker.ExecExitError
	if errors.As(err, &exit) && exit.ExitCode == 1 {
		// find exits 1 when a running app removed a file under it.
		listing.Incomplete = true
		err = nil
	}
	if err != nil {
		return listing, fmt.Errorf("backup: list volume %q: %w", volume, err)
	}
	return listing, nil
}

// VolumeEmpty reports whether a volume is missing or holds no files. It stops at the first file.
func VolumeEmpty(ctx context.Context, rt docker.Runtime, volume string) (bool, error) {
	listing, err := ListVolume(ctx, rt, volume, 0)
	if errors.Is(err, ErrTooManyFiles) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Files that vanished during the walk mean something is using the volume.
	return !listing.Incomplete, nil
}

// volumePresent asks this server's engine directly and a remote node through its volume list.
func volumePresent(ctx context.Context, rt docker.Runtime, volume string) (bool, error) {
	if checker, ok := rt.(interface {
		VolumeExists(ctx context.Context, name string) (bool, error)
	}); ok {
		exists, err := checker.VolumeExists(ctx, volume)
		if err == nil {
			return exists, nil
		}
		if !errors.Is(err, docker.ErrVolumeExistsUnsupported) {
			return false, fmt.Errorf("backup: check volume %q: %w", volume, err)
		}
	}
	lister, ok := rt.(nodeVolumeLister)
	if !ok {
		return false, ErrVolumeUnchecked
	}
	vols, err := lister.ListNodeVolumes(ctx)
	if err != nil {
		return false, fmt.Errorf("backup: check volume %q: %w", volume, err)
	}
	return slices.ContainsFunc(vols, func(v docker.NamedVolume) bool { return v.Name == volume }), nil
}

func readListing(r io.Reader, marker string, maxFiles int, into map[string]volumeFile) error {
	br := bufio.NewReader(r)
	record := ""
	flush := func() error {
		if record == "" {
			return nil
		}
		name, f, err := parseListingRecord(record)
		if err != nil {
			return err
		}
		into[name] = f
		if len(into) > maxFiles {
			return ErrTooManyFiles
		}
		return nil
	}
	for {
		line, err := br.ReadString('\n')
		text := strings.TrimSuffix(line, "\n")
		if rest, ok := strings.CutPrefix(text, marker); ok {
			if ferr := flush(); ferr != nil {
				return ferr
			}
			record = rest
		} else if line != "" {
			record += "\n" + text
		}
		if err != nil {
			if ferr := flush(); ferr != nil {
				return ferr
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

// parseListingRecord reads "<hex mode> <size> <mtime> <path>".
func parseListingRecord(record string) (string, volumeFile, error) {
	bad := errors.New("unexpected file listing")
	parts := strings.SplitN(record, " ", 4)
	if len(parts) != 4 {
		return "", volumeFile{}, bad
	}
	mode, merr := strconv.ParseUint(parts[0], 16, 32)
	size, serr := strconv.ParseInt(parts[1], 10, 64)
	mtime, terr := strconv.ParseInt(parts[2], 10, 64)
	name, ok := strings.CutPrefix(parts[3], volumeMountPath+"/")
	if merr != nil || serr != nil || terr != nil || !ok {
		return "", volumeFile{}, bad
	}
	f := volumeFile{size: size, mtime: mtime}
	switch mode & 0xf000 {
	case 0x8000:
		f.kind = kindRegular
	case 0xa000:
		f.kind = kindSymlink
	}
	return name, f, nil
}

// readArchiveFiles lists a backup's files. It reads to the end, so a damaged or
// truncated backup fails the preview instead of looking like a set of deletes.
func readArchiveFiles(archive io.Reader, maxFiles int) (map[string]volumeFile, error) {
	in, err := requireTar(archive)
	if err != nil {
		return nil, err
	}
	br := bufio.NewReader(in)
	var src io.Reader = br
	if magic, perr := br.Peek(2); perr == nil && magic[0] == 0x1f && magic[1] == 0x8b {
		if src, err = gzip.NewReader(br); err != nil {
			return nil, ErrNotVolumeArchive
		}
	}
	files := map[string]volumeFile{}
	var read byteCount
	counted := io.TeeReader(src, &read)
	tr := tar.NewReader(counted)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read backup: %w", err)
		}
		name := archivePath(hdr.Name)
		f := volumeFile{size: hdr.Size, mtime: hdr.ModTime.Unix()}
		switch hdr.Typeflag {
		case tar.TypeDir, tar.TypeXGlobalHeader:
			continue
		case tar.TypeReg:
			f.kind = kindRegular
		case tar.TypeSymlink:
			f.kind, f.size = kindSymlink, int64(len(hdr.Linkname))
		case tar.TypeLink:
			f = files[archivePath(hdr.Linkname)]
		}
		files[name] = f
		if len(files) > maxFiles {
			return nil, ErrTooManyFiles
		}
	}
	if _, err := io.Copy(io.Discard, counted); err != nil { //nolint:gosec // drained to io.Discard so the checksum is verified, nothing is kept
		return nil, fmt.Errorf("read backup: %w", err)
	}
	// The reader takes an archive cut inside a file's padding for a complete one.
	if read%tarBlockBytes != 0 {
		return nil, fmt.Errorf("read backup: %w", io.ErrUnexpectedEOF)
	}
	return files, nil
}

type byteCount int64

func (c *byteCount) Write(p []byte) (int, error) {
	*c += byteCount(len(p))
	return len(p), nil
}

func archivePath(name string) string { return strings.TrimPrefix(path.Clean("/"+name), "/") }

// FileTotals counts files and their size.
type FileTotals struct {
	Files int64 `json:"files"`
	Bytes int64 `json:"bytes"`
}

func (t *FileTotals) add(size int64) {
	t.Files++
	t.Bytes += size
}

// RestoreChange is one file a restore would change.
type RestoreChange struct {
	Path   string `json:"path"`
	Change string `json:"change"`
	// SizeBytes is the size in the backup, or the live size of a file to delete.
	SizeBytes int64 `json:"size_bytes"`
	// LeftOut marks a live file the backup was told to leave out.
	LeftOut bool `json:"left_out,omitempty"`
}

// VolumeRestorePreview is what a full restore would do to a volume's files.
type VolumeRestorePreview struct {
	Add       FileTotals `json:"add"`
	Overwrite FileTotals `json:"overwrite"`
	Delete    FileTotals `json:"delete"`
	Unchanged FileTotals `json:"unchanged"`
	// LeftOut is the part of Delete that the backup's exclude paths cover.
	LeftOut FileTotals      `json:"left_out"`
	Changes []RestoreChange `json:"changes"`
	// Truncated is set when a kind has more files than Changes lists; the totals stay exact.
	Truncated  bool `json:"truncated"`
	Incomplete bool `json:"incomplete"`
}

// PreviewVolumeRestore compares a backup with the live files. A file with the same type, size
// and modification time counts as unchanged. At most perKind files of each change are listed.
func PreviewVolumeRestore(live VolumeListing, archive io.Reader, excludes []string, maxFiles, perKind int) (VolumeRestorePreview, error) {
	saved, err := readArchiveFiles(archive, maxFiles)
	if err != nil {
		return VolumeRestorePreview{}, err
	}
	res := VolumeRestorePreview{Incomplete: live.Incomplete}
	var deletes, overwrites, adds []RestoreChange
	for name, f := range saved {
		now, ok := live.files[name]
		switch {
		case !ok:
			res.Add.add(f.size)
			adds = append(adds, RestoreChange{Path: name, Change: RestoreChangeAdd, SizeBytes: f.size})
		case now == f && f.kind != kindOther:
			res.Unchanged.add(f.size)
		default:
			res.Overwrite.add(f.size)
			overwrites = append(overwrites, RestoreChange{Path: name, Change: RestoreChangeOverwrite, SizeBytes: f.size})
		}
	}
	for name, f := range live.files {
		if _, ok := saved[name]; ok {
			continue
		}
		c := RestoreChange{Path: name, Change: RestoreChangeDelete, SizeBytes: f.size, LeftOut: excludedByAny(excludes, name)}
		res.Delete.add(f.size)
		if c.LeftOut {
			res.LeftOut.add(f.size)
		}
		deletes = append(deletes, c)
	}
	res.Changes = []RestoreChange{}
	for _, kind := range [][]RestoreChange{deletes, overwrites, adds} {
		slices.SortFunc(kind, func(a, b RestoreChange) int { return strings.Compare(a.Path, b.Path) })
		if len(kind) > perKind {
			kind, res.Truncated = kind[:perKind], true
		}
		res.Changes = append(res.Changes, kind...)
	}
	return res, nil
}

// ExcludeRule is what one exclude path covers in the live volume.
type ExcludeRule struct {
	Path string `json:"path"`
	FileTotals
}

// ExcludeCheck is what a set of exclude paths would leave out of the next backup.
type ExcludeCheck struct {
	Total    FileTotals    `json:"total"`
	Excluded FileTotals    `json:"excluded"`
	Rules    []ExcludeRule `json:"rules"`
}

// CheckExcludes measures normalized exclude paths against the live files.
func CheckExcludes(live VolumeListing, paths []string) ExcludeCheck {
	res := ExcludeCheck{Rules: make([]ExcludeRule, len(paths))}
	for i, p := range paths {
		res.Rules[i].Path = p
	}
	for name, f := range live.files {
		res.Total.add(f.size)
		hit := false
		for i, p := range paths {
			if excludeMatch(p, name) {
				res.Rules[i].add(f.size)
				hit = true
			}
		}
		if hit {
			res.Excluded.add(f.size)
		}
	}
	return res
}
