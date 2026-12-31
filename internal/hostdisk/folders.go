//go:build unix

package hostdisk

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// Folders walks root and returns the biggest folders up to two levels below it. It reads
// names and sizes only, never file contents, does not follow links and stays on one filesystem.
// It never touches a network mount: a dead one blocks in lstat, past any timeout.
func Folders(ctx context.Context, root string, lim FolderLimits) (FolderReport, error) {
	// ref: 7fec12e1964c
	return folders(ctx, root, lim, readMounts())
}

func folders(ctx context.Context, root string, lim FolderLimits, mounts map[string]string) (FolderReport, error) {
	root = filepath.Clean(root)
	res := FolderReport{Path: root, Folders: []Folder{}}
	resolved, err := resolveParents(mounts, root)
	if err != nil {
		return res, err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return res, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() {
		return res, ErrNotFolder
	}
	dev := st.Dev
	type inode struct{ dev, ino uint64 }
	linked := map[inode]bool{}
	sizes := map[string]int64{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if ctx.Err() != nil {
			res.TimedOut = true
			return filepath.SkipAll
		}
		if werr != nil {
			res.Unreadable++
			return nil
		}
		if d.IsDir() && isNetworkFS(mounts[filepath.Join(resolved, strings.TrimPrefix(path, root))]) {
			res.OtherFilesystems++
			return filepath.SkipDir
		}
		fi, ierr := d.Info()
		if ierr != nil {
			res.Unreadable++
			return nil
		}
		s, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			return nil
		}
		if d.IsDir() && s.Dev != dev {
			res.OtherFilesystems++
			return filepath.SkipDir
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(path, root), string(filepath.Separator))
		var parts []string
		if rel != "" {
			parts = strings.Split(rel, string(filepath.Separator))
		}
		if !d.IsDir() && s.Nlink > 1 {
			key := inode{uint64(s.Dev), uint64(s.Ino)} //nolint:gosec,unconvert // field types differ by platform
			if linked[key] {
				return nil
			}
			linked[key] = true
		}
		n := int64(s.Blocks) * 512 //nolint:unconvert // field type differs by platform
		res.Bytes += n
		dirs := len(parts)
		if !d.IsDir() {
			dirs--
		}
		for i := 1; i <= min(dirs, folderLevels); i++ {
			sizes[filepath.Join(root, filepath.Join(parts[:i]...))] += n
		}
		if d.IsDir() && len(parts) >= lim.MaxDepth {
			res.DepthCapped = true
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return res, err
	}
	for p, n := range sizes {
		res.Folders = append(res.Folders, Folder{Path: p, Bytes: n})
	}
	sort.Slice(res.Folders, func(i, j int) bool {
		if res.Folders[i].Bytes != res.Folders[j].Bytes {
			return res.Folders[i].Bytes > res.Folders[j].Bytes
		}
		return res.Folders[i].Path < res.Folders[j].Path
	})
	res.Folders = res.Folders[:min(len(res.Folders), lim.Rows)]
	return res, nil
}

// maxLinkHops matches the kernel's limit on links followed in one path.
const maxLinkHops = 40

// resolveParents follows links in root's parents (never root itself), refusing a network mount
// before anything stats it.
func resolveParents(mounts map[string]string, root string) (string, error) {
	sep := string(filepath.Separator)
	done, pending := sep, strings.Split(root, sep)
	if !filepath.IsAbs(root) {
		done = "."
	}
	for hops := 0; len(pending) > 0; {
		next := filepath.Join(done, pending[0])
		pending = pending[1:]
		if onNetworkMount(mounts, next) {
			return "", ErrNetworkFS
		}
		if len(pending) == 0 {
			return next, nil
		}
		info, err := os.Lstat(next)
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			done = next
			continue
		}
		if hops++; hops > maxLinkHops {
			return "", &fs.PathError{Op: "lstat", Path: root, Err: syscall.ELOOP}
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			done = sep
		}
		pending = append(strings.Split(target, sep), pending...)
	}
	return done, nil
}
