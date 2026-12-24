package offlinedrive

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const mountInfoPath = "/proc/self/mountinfo"

type mount struct{ point, source string }

func parseMounts(raw string) []mount {
	// ref: d085e9bb2052
	var out []mount
	for _, line := range strings.Split(raw, "\n") {
		before, after, ok := strings.Cut(line, " - ")
		head, tail := strings.Fields(before), strings.Fields(after)
		if ok && len(head) > 4 && len(tail) > 1 {
			out = append(out, mount{point: unescapeMount(head[4]), source: unescapeMount(tail[1])})
		}
	}
	return out
}

// unescapeMount decodes the octal escapes the kernel uses for spaces and the like.
func unescapeMount(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// mountOf is the mount holding path: the deepest point, the latest one on a tie.
func mountOf(mounts []mount, path string) (mount, bool) {
	var best mount
	found := false
	for _, m := range mounts {
		inside := m.point == path || m.point == "/" || strings.HasPrefix(path, m.point+"/")
		if inside && (!found || len(m.point) >= len(best.point)) {
			best, found = m, true
		}
	}
	return best, found
}

// checkMounts requires dir to be a mount point whose source none of others shares.
func checkMounts(raw, dir string, others []string) error {
	mounts := parseMounts(raw)
	m, ok := mountOf(mounts, dir)
	if !ok || m.point != dir {
		return ErrSameDisk
	}
	for _, other := range others {
		om, ok := mountOf(mounts, other)
		if !ok || om.source == m.source {
			return ErrSameDisk
		}
	}
	return nil
}

func resolvedPath(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	return path
}

func checkSystemMounts(dir string, others []string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	raw, err := os.ReadFile(mountInfoPath)
	if err != nil {
		return fmt.Errorf("read mounts: %w", err)
	}
	resolved := make([]string, len(others))
	for i, o := range others {
		resolved[i] = resolvedPath(o)
	}
	return checkMounts(string(raw), resolvedPath(dir), resolved)
}

// MountSource names what is mounted at dir, empty where that cannot be read.
func MountSource(dir string) string {
	raw, err := os.ReadFile(mountInfoPath)
	if err != nil {
		return ""
	}
	m, ok := mountOf(parseMounts(string(raw)), resolvedPath(dir))
	if !ok {
		return ""
	}
	return m.source
}
