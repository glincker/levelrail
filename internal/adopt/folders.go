package adopt

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/bindmount"
)

const (
	envFolderMaxDepth   = "APP_ADOPT_FOLDER_MAX_DEPTH"
	envFolderMaxEntries = "APP_ADOPT_FOLDER_MAX_ENTRIES"
	envFolderMaxBytes   = "APP_ADOPT_FOLDER_MAX_FILE_BYTES"

	defaultFolderMaxDepth   = 3
	defaultFolderMaxEntries = 2000
	defaultFolderMaxBytes   = 512 << 10
)

var composeFileNames = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// ErrFolderRefused marks a folder or project the scan will not read.
var ErrFolderRefused = errors.New("adopt: folder refused")

// FolderLimits bounds how much of the host a folder scan may read.
type FolderLimits struct {
	MaxDepth     int
	MaxEntries   int
	MaxFileBytes int64
}

// FolderLimitsFromEnv reads the operator's scan bounds.
func FolderLimitsFromEnv() FolderLimits {
	// ref: 7c71b1298490
	get := func(name string, def int) int {
		if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name))); err == nil && n > 0 {
			return n
		}
		return def
	}
	return FolderLimits{
		MaxDepth:     get(envFolderMaxDepth, defaultFolderMaxDepth),
		MaxEntries:   get(envFolderMaxEntries, defaultFolderMaxEntries),
		MaxFileBytes: int64(get(envFolderMaxBytes, defaultFolderMaxBytes)),
	}
}

// FolderScan is the list of compose projects found under one folder.
type FolderScan struct {
	Root      string          `json:"root"`
	Projects  []FolderProject `json:"projects"`
	Truncated bool            `json:"truncated"`
}

type refusedError string

func (e refusedError) Error() string { return string(e) }
func (e refusedError) Unwrap() error { return ErrFolderRefused }

func refuse(msg string) error { return refusedError(msg) }

// resolveRoot follows symlinks first so the system path check sees the real target.
func resolveRoot(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", refuse("the folder must be an absolute path")
	}
	if err := bindmount.ValidateHostPath(root); err != nil {
		return "", refuse(err.Error())
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", refuse("the folder does not exist or cannot be read")
	}
	if err := bindmount.ValidateHostPath(resolved); err != nil {
		return "", refuse(err.Error())
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", refuse("the path is not a folder")
	}
	return resolved, nil
}

// ScanFolder lists the compose projects under root. It only reads, never follows
// symlinked or hidden directories, and does not descend into a project.
func ScanFolder(root string, lim FolderLimits) (FolderScan, error) {
	resolved, err := resolveRoot(root)
	if err != nil {
		return FolderScan{}, err
	}
	out := FolderScan{Root: resolved, Projects: []FolderProject{}}
	seen := 0
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, truncated := readDirBounded(dir, lim.MaxEntries-seen)
		seen += len(entries)
		out.Truncated = out.Truncated || truncated
		if name := composeFileIn(entries); name != "" {
			out.Projects = append(out.Projects, prepareProject(resolved, dir, name, "", lim).Report)
			return
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || depth >= lim.MaxDepth {
				continue
			}
			if seen >= lim.MaxEntries {
				out.Truncated = true
				return
			}
			walk(filepath.Join(dir, e.Name()), depth+1)
		}
	}
	walk(resolved, 0)
	sort.Slice(out.Projects, func(i, j int) bool { return out.Projects[i].Path < out.Projects[j].Path })
	return out, nil
}

func readDirBounded(dir string, n int) ([]fs.DirEntry, bool) {
	if n <= 0 {
		return nil, true
	}
	f, err := os.Open(dir) //nolint:gosec // dir is inside the validated scan root
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	entries, err := f.ReadDir(n)
	if err != nil {
		return entries, false
	}
	more, _ := f.ReadDir(1)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries, len(more) > 0
}

func composeFileIn(entries []fs.DirEntry) string {
	have := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() {
			have[e.Name()] = true
		}
	}
	for _, name := range composeFileNames {
		if have[name] {
			return name
		}
	}
	return ""
}

func within(root, path string) bool {
	return path == root || strings.HasPrefix(path, strings.TrimSuffix(root, "/")+"/")
}

// readInside reads a regular file whose real location is inside root.
func readInside(root, path string, maxBytes int64) ([]byte, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if !within(root, resolved) {
		return nil, refuse(filepath.Base(path) + " points outside the scanned folder")
	}
	f, err := openInside(root, resolved)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, refuse(filepath.Base(path) + " is larger than " + envFolderMaxBytes + " allows")
	}
	return data, nil
}

// openInside opens an already resolved path, then checks that what was opened is
// still a regular file inside root: the path can be swapped after resolving.
func openInside(root, resolved string) (*os.File, error) {
	name := filepath.Base(resolved)
	f, err := os.OpenFile(resolved, os.O_RDONLY|openFlags, 0) //nolint:gosec // resolved by the caller and verified below
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err == nil && !opened.Mode().IsRegular() {
		err = refuse(name + " is not a regular file")
	}
	if err == nil {
		var now string
		var current os.FileInfo
		if now, err = filepath.EvalSymlinks(resolved); err == nil {
			current, err = os.Stat(now)
		}
		if err == nil && (!within(root, now) || !os.SameFile(opened, current)) {
			err = refuse(name + " points outside the scanned folder")
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
