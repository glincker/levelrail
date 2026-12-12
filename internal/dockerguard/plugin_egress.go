package dockerguard

import (
	"path/filepath"
	"slices"
)

// pluginEgressRel is where the plugin egress sidecar keeps its policy socket under the data dir.
const pluginEgressRel = "plugins/.egress"

// pluginEgressDir reports whether hostPath is exactly the sidecar's directory under the data dir,
// created by the egress sidecar itself and reached through no symlink, so the rest of the data dir stays protected.
func (p Policy) pluginEgressDir(hostPath, containerName string) bool {
	// Host-only: without a view of the host filesystem the path cannot be verified.
	if !p.ResolveSymlinks || p.DataDir == "" || !filepath.IsAbs(p.DataDir) {
		return false
	}
	if p.PluginEgressName == "" || normalizeName(containerName) != p.PluginEgressName {
		return false
	}
	want := filepath.Join(filepath.Clean(p.DataDir), filepath.FromSlash(pluginEgressRel))
	if hostPath != want {
		return false
	}
	// Resolved even when ResolveSymlinks is off: an unverifiable path stays denied.
	resolvedData, err := filepath.EvalSymlinks(p.DataDir)
	if err != nil {
		return false
	}
	resolved, err := filepath.EvalSymlinks(hostPath)
	if err != nil || resolved != filepath.Join(resolvedData, filepath.FromSlash(pluginEgressRel)) {
		return false
	}
	data := withResolved([]string{filepath.Clean(p.DataDir)})
	protected := slices.DeleteFunc(withResolved(p.protectedPaths()), func(f string) bool { return slices.Contains(data, f) })
	return !overlaps([]string{hostPath, resolved}, protected)
}
