package hostdisk

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// readMounts maps mount points to filesystem types. It is empty where the kernel has no mountinfo.
func readMounts() map[string]string {
	// ref: 4960123291d2
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	return parseMounts(string(data))
}

// parseMounts reads mountinfo lines; a later mount on the same point hides the earlier one.
func parseMounts(info string) map[string]string {
	mounts := map[string]string{}
	for _, line := range strings.Split(info, "\n") {
		left, right, ok := strings.Cut(line, " - ")
		fields, tail := strings.Fields(left), strings.Fields(right)
		if !ok || len(fields) < 5 || len(tail) == 0 {
			continue
		}
		mounts[unescapeMount(fields[4])] = tail[0]
	}
	return mounts
}

// unescapeMount decodes the kernel's \ooo escapes for space, tab, newline and backslash.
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

// isNetworkFS reports filesystem types whose lstat can wait on a server or a user process.
func isNetworkFS(fsType string) bool {
	switch fsType {
	case "nfs", "nfs4", "cifs", "smb3", "smbfs", "ncpfs", "afs", "ceph", "glusterfs", "lustre", "9p", "autofs", "fuse":
		return true
	}
	return strings.HasPrefix(fsType, "fuse.")
}

// onNetworkMount reports whether the mount holding path is a network one.
func onNetworkMount(mounts map[string]string, path string) bool {
	for {
		if t, ok := mounts[path]; ok {
			return isNetworkFS(t)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}
