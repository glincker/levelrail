package bindmount

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	selfMountInfo = "/proc/self/mountinfo"
	hostMountInfo = "/proc/1/mountinfo"
	selfMountNS   = "/proc/self/ns/mnt"
	hostMountNS   = "/proc/1/ns/mnt"
	// hostRoot is the host's filesystem as seen from another mount namespace.
	hostRoot = "/proc/1/root"
)

// ErrNotMounted means a require-mount bind path is not on a mounted disk.
var ErrNotMounted = errors.New("not a mounted disk")

// MountPoints parses mountinfo and returns each mount point with its octal
// escapes (\040 for a space and so on) decoded. Only the mount point field is
// read, never file contents.
func MountPoints(r io.Reader) []string {
	// ref: 2ae4cb4b51ae
	var out []string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		// Field 5 (index 4) is the mount point.
		if len(fields) < 5 {
			continue
		}
		out = append(out, unescapeMountField(fields[4]))
	}
	return out
}

// unescapeMountField decodes the \NNN octal escapes the kernel writes.
func unescapeMountField(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isOctal(s[i+1]) && isOctal(s[i+2]) && isOctal(s[i+3]) {
			b.WriteByte((s[i+1]-'0')<<6 | (s[i+2]-'0')<<3 | (s[i+3] - '0'))
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isOctal(c byte) bool { return c >= '0' && c <= '7' }

// onMountedDisk reports whether clean sits on a mount other than the root
// filesystem: the longest matching mount point must not be "/". The match is
// textual, so a symlink is never followed to decide the answer.
func onMountedDisk(clean string, mounts []string) bool {
	best := ""
	for _, m := range mounts {
		m = filepath.Clean(m)
		if m == clean || m == "/" || strings.HasPrefix(clean, m+"/") {
			if len(m) > len(best) {
				best = m
			}
		}
	}
	return best != "" && best != "/"
}

// nsReader is the process view the check reads, injected for tests.
type nsReader struct {
	readlink func(string) (string, error)
	open     func(string) (io.ReadCloser, error)
}

// hostView loads the host's mount points and the prefix that reaches the host
// filesystem. When this process shares the host mount namespace the plain paths
// are used; under a private namespace (PrivateTmp, a container) the host table
// and root are read through PID 1, and an unreadable table fails closed.
func hostView(r nsReader, shown string) (mounts []string, prefix string, err error) {
	self, e1 := r.readlink(selfMountNS)
	host, e2 := r.readlink(hostMountNS)
	table, root := hostMountInfo, hostRoot
	if e1 == nil && e2 == nil && self == host {
		table, root = selfMountInfo, ""
	}
	f, err := r.open(table)
	if err != nil {
		return nil, "", fmt.Errorf("cannot read the host mount table to check %s, so the app is held back; run Levelrail with access to the host mounts or turn off require_mount: %w", shown, ErrNotMounted)
	}
	defer func() { _ = f.Close() }()
	return MountPoints(f), root, nil
}

// noSymlinkParts lstats every component of clean under prefix and rejects any
// symlink, so a link anywhere in the path cannot point the check at another disk.
func noSymlinkParts(clean, prefix string, lstat func(string) (fs.FileInfo, error)) error {
	cur := ""
	for _, part := range strings.Split(strings.TrimPrefix(clean, "/"), "/") {
		cur += "/" + part
		fi, err := lstat(prefix + cur)
		if err != nil {
			return fmt.Errorf("path %s is not a mounted disk, mount it or turn off require_mount: %w", clean, ErrNotMounted)
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("path %s contains a symlink, so its mount status is not checked; use the real mount path or turn off require_mount: %w", clean, ErrNotMounted)
		}
	}
	return nil
}

// checkMounted is CheckMounted with the mount table and lstat injected. prefix
// is "" or the host root when reading another mount namespace.
func checkMounted(hostPath string, mounts []string, prefix string, lstat func(string) (fs.FileInfo, error)) error {
	if err := ValidateHostPath(hostPath); err != nil {
		return err
	}
	clean := filepath.Clean(hostPath)
	if err := noSymlinkParts(clean, prefix, lstat); err != nil {
		return err
	}
	if !onMountedDisk(clean, mounts) {
		return fmt.Errorf("path %s is not a mounted disk, mount it or turn off require_mount: %w", clean, ErrNotMounted)
	}
	return nil
}

// CheckMounted returns an error unless hostPath passes the bind mount rules and
// lies on a mounted filesystem other than the root one, judged in the host
// mount namespace. It is a no-op outside Linux, where no mount table is read.
func CheckMounted(hostPath string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	r := nsReader{
		readlink: os.Readlink,
		open:     func(p string) (io.ReadCloser, error) { return os.Open(p) }, // #nosec G304 -- fixed /proc paths only
	}
	mounts, prefix, err := hostView(r, filepath.Clean(hostPath))
	if err != nil {
		return err
	}
	return checkMounted(hostPath, mounts, prefix, os.Lstat)
}
