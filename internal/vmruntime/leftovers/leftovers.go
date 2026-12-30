// Package leftovers finds old downloads in the data folder and caps the Mac side logs.
package leftovers

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/vmruntime/limadist"
)

// Item is one file or folder nothing uses.
type Item struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// Keep says what an unfinished job still needs.
type Keep struct {
	// SetupUnfinished keeps the fetched server binary and partial downloads.
	SetupUnfinished bool
	// VMStopped is true only when the VM is known to be down. A running watcher keeps using the
	// Lima it started with, so older versions stay until then.
	VMStopped bool
}

// List finds Levelrail's own unused downloads under dataDir. Links are never followed.
func List(dataDir string, keep Keep) []Item {
	// ref: 1ca0af181a25
	var paths []string
	dist := filepath.Join(dataDir, "limactl-dist")
	// Older Lima stays until the pinned one is installed, since it is the fallback.
	_, err := os.Stat(limadist.PinnedPath(dataDir))
	pinned := err == nil
	entries, _ := os.ReadDir(dist)
	for _, e := range entries {
		name := e.Name()
		switch {
		case e.IsDir() && strings.HasPrefix(name, ".staging-"):
			paths = append(paths, filepath.Join(dist, name))
		case e.IsDir() && pinned && keep.VMStopped && name != limadist.Version:
			paths = append(paths, filepath.Join(dist, name))
		case e.Type().IsRegular() && strings.HasSuffix(name, ".part") && !keep.SetupUnfinished:
			paths = append(paths, filepath.Join(dist, name))
		}
	}
	if !keep.SetupUnfinished {
		fetches, _ := filepath.Glob(filepath.Join(dataDir, "fetch-*"))
		paths = append(paths, fetches...)
		paths = append(paths, filepath.Join(dataDir, "control-plane"))
	}
	return Items(paths)
}

// Items sizes the paths that exist and are not links.
func Items(paths []string) []Item {
	var out []Item
	for _, p := range paths {
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		out = append(out, Item{Path: p, Bytes: size(p)})
	}
	return out
}

func size(root string) int64 {
	var n int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, ierr := d.Info(); ierr == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// Remove deletes items returned by List.
func Remove(items []Item) error {
	for _, it := range items {
		if err := os.RemoveAll(it.Path); err != nil {
			return err
		}
	}
	return nil
}

// TrimLog keeps the newest half of maxBytes once a log is larger than maxBytes. Call it before
// the log is opened for append.
func TrimLog(path string, maxBytes int64) error {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || maxBytes <= 0 || fi.Size() <= maxBytes {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // our own log, checked to be a regular file
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(fi.Size()-maxBytes/2, io.SeekStart); err != nil {
		return err
	}
	tail, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if _, err := f.WriteAt(tail, 0); err != nil {
		return err
	}
	return f.Truncate(int64(len(tail)))
}
