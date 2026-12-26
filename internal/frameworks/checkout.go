package frameworks

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// maxRepoFileBytes caps one manifest or lockfile read from a checkout.
const maxRepoFileBytes = 32 << 20

// maxLinkHops matches the kernel's own limit: a longer chain cannot be opened anyway.
const maxLinkHops = 40

var (
	errNotRegularFile = errors.New("not a regular file")
	errRepoFileSize   = errors.New("file is too large to inspect")
)

// ReadRepoFile reads a regular file of a checkout, up to a fixed size.
func ReadRepoFile(path string) ([]byte, error) {
	// Checked before the open, which would block on a pipe.
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("read repository file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("read repository file %s: %w", filepath.Base(path), errNotRegularFile)
	}
	f, err := os.Open(path) //nolint:gosec // a regular file under the checkout the caller inspects
	if err != nil {
		return nil, fmt.Errorf("read repository file: %w", err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxRepoFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read repository file: %w", err)
	}
	if len(b) > maxRepoFileBytes {
		return nil, fmt.Errorf("read repository file %s: %w", filepath.Base(path), errRepoFileSize)
	}
	return b, nil
}

// DropEscapingSymlinks removes every symlink under root that resolves outside
// it and returns their paths relative to root. Links that stay inside are kept.
func DropEscapingSymlinks(root string) ([]string, error) {
	root = filepath.Clean(root)
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve checkout: %w", err)
	}
	var dropped []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Only the checkout's own metadata: a nested .git can be a build context.
		if d.IsDir() && path == filepath.Join(root, ".git") {
			return filepath.SkipDir
		}
		if d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if linkEscapes(root, realRoot, rel) {
			dropped = append(dropped, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("check checkout symlinks: %w", err)
	}
	for _, rel := range dropped {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			return nil, fmt.Errorf("remove checkout symlink: %w", err)
		}
	}
	return dropped, nil
}

// DroppedLinksNote is the build log line for DropEscapingSymlinks' result, empty when nothing was removed.
func DroppedLinksNote(dropped []string) string {
	if len(dropped) == 0 {
		return ""
	}
	return fmt.Sprintf("removed %d symlink(s) that point outside the source, first: %q", len(dropped), dropped[0])
}

// linkEscapes follows rel one path element at a time, the way the kernel does,
// so ".." after a directory link is judged from where that link really leads.
func linkEscapes(root, realRoot, rel string) bool {
	var cur []string
	pending := splitPath(rel)
	hops := 0
	for len(pending) > 0 {
		seg := pending[0]
		pending = pending[1:]
		switch seg {
		case "", ".":
			continue
		case "..":
			if len(cur) == 0 {
				return true
			}
			cur = cur[:len(cur)-1]
			continue
		}
		next := filepath.Join(root, filepath.Join(cur...), seg)
		info, err := os.Lstat(next)
		if err != nil || info.Mode()&fs.ModeSymlink == 0 {
			cur = append(cur, seg)
			continue
		}
		hops++
		target, err := os.Readlink(next)
		if err != nil || hops > maxLinkHops {
			return true
		}
		if filepath.IsAbs(target) || strings.HasPrefix(filepath.ToSlash(target), "/") {
			inside, ok := trimRoot(target, root, realRoot)
			if !ok {
				return true
			}
			cur, target = nil, inside
		}
		pending = append(splitPath(target), pending...)
	}
	return false
}

func splitPath(p string) []string { return strings.Split(filepath.ToSlash(p), "/") }

// trimRoot returns an absolute target relative to the first root holding it.
func trimRoot(target string, roots ...string) (string, bool) {
	t := filepath.ToSlash(target)
	for _, r := range roots {
		if rest, ok := strings.CutPrefix(t, filepath.ToSlash(r)); ok && (rest == "" || rest[0] == '/') {
			return rest, true
		}
	}
	return "", false
}
