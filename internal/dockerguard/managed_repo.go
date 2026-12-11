package dockerguard

import (
	"path/filepath"
	"slices"
	"strings"
)

// managedRepoDirName is the directory internal/backup keeps a local restic repository in.
const managedRepoDirName = "restic-volumes"

// managedRepo reports whether hostPath is exactly the declared repository under the backup root,
// reached through no symlink below that root, and protected only by the data dir itself.
func (p Policy) managedRepo(hostPath, declared string) bool {
	// ref: a67a3bfa3fb2
	if declared == "" || hostPath != declared || filepath.Clean(hostPath) != hostPath ||
		filepath.Base(hostPath) != managedRepoDirName || p.ManagedRepoRoot == nil {
		return false
	}
	root := p.ManagedRepoRoot()
	if !filepath.IsAbs(root) {
		return false
	}
	rel, ok := below(filepath.Clean(root), hostPath)
	if !ok {
		return false
	}
	// Resolved even when ResolveSymlinks is off: an unverifiable repository stays denied.
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	resolved, err := filepath.EvalSymlinks(hostPath)
	if err != nil || resolved != filepath.Join(resolvedRoot, rel) {
		return false
	}
	data := []string{}
	if p.DataDir != "" {
		data = withResolved([]string{filepath.Clean(p.DataDir)})
	}
	for _, d := range data {
		// A root at or above the data dir would reach its other contents.
		if _, in := below(d, resolved); in {
			if _, strict := below(d, resolvedRoot); !strict {
				return false
			}
		}
	}
	protected := slices.DeleteFunc(withResolved(p.protectedPaths()), func(f string) bool { return slices.Contains(data, f) })
	return !overlaps([]string{hostPath, resolved}, protected)
}

// below returns p relative to base when p lies strictly inside it.
func below(base, p string) (string, bool) {
	rel, err := filepath.Rel(base, p)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}
