package napmem

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// CgroupFS is a Host backed by cgroup v2. The zero value reads the usual paths.
type CgroupFS struct {
	Root      string
	SwapsPath string
	MountInfo string
}

var containerIDPattern = lazyre.New(`^[0-9a-f]{64}$`)

func (c CgroupFS) root() string {
	// ref: 08bcb5638814
	if c.Root != "" {
		return c.Root
	}
	return "/sys/fs/cgroup"
}

// SwapActive reports whether /proc/swaps lists a device below its header.
func (c CgroupFS) SwapActive() bool {
	path := c.SwapsPath
	if path == "" {
		path = "/proc/swaps"
	}
	b, err := os.ReadFile(path) //nolint:gosec // fixed proc path, overridden only by tests
	return err == nil && len(strings.Split(strings.TrimSpace(string(b)), "\n")) > 1
}

// Reasons Unavailable reports for a host that can never reclaim.
const (
	ReasonNoCgroupV2 = "no_cgroup_v2"
	ReasonReadOnly   = "cgroup_read_only"
	ReasonNoSwap     = "no_swap"
)

// Unavailable says why reclaim cannot work on this host, "" when it can. It only reads.
func (c CgroupFS) Unavailable() string {
	switch {
	case !isFile(filepath.Join(c.root(), "cgroup.controllers")):
		return ReasonNoCgroupV2
	case c.mountedReadOnly():
		return ReasonReadOnly
	case !c.SwapActive():
		return ReasonNoSwap
	}
	return ""
}

// mountedReadOnly reads the last mount on the cgroup root, which is the one in effect.
func (c CgroupFS) mountedReadOnly() bool {
	path := c.MountInfo
	if path == "" {
		path = "/proc/self/mountinfo"
	}
	b, err := os.ReadFile(path) //nolint:gosec // fixed proc path, overridden only by tests
	if err != nil {
		return false
	}
	readOnly := false
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) > 5 && f[4] == c.root() {
			readOnly = slices.Contains(strings.Split(f[5], ","), "ro")
		}
	}
	return readOnly
}

// Dir looks where the systemd and cgroupfs drivers put a container, and
// refuses when neither or both exist.
func (c CgroupFS) Dir(containerID string) (string, bool) {
	root := c.root()
	if !containerIDPattern.MatchString(containerID) || !isFile(filepath.Join(root, "cgroup.controllers")) {
		return "", false
	}
	var found []string
	for _, dir := range []string{
		filepath.Join(root, "system.slice", "docker-"+containerID+".scope"),
		filepath.Join(root, "docker", containerID),
	} {
		if isFile(filepath.Join(dir, "memory.current")) && isFile(filepath.Join(dir, "memory.reclaim")) {
			found = append(found, dir)
		}
	}
	if len(found) != 1 {
		return "", false
	}
	return found[0], true
}

// Frozen reads the cgroup freezer, which pausing a container sets.
func (c CgroupFS) Frozen(dir string) bool {
	s, err := readTrimmed(filepath.Join(dir, "cgroup.freeze"))
	return err == nil && s == "1"
}

// Current is the memory charged to the cgroup in bytes.
func (c CgroupFS) Current(dir string) (int64, error) {
	s, err := readTrimmed(filepath.Join(dir, "memory.current"))
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(s, 10, 64)
}

// Reclaim asks the kernel to take back up to bytes from the cgroup.
func (c CgroupFS) Reclaim(dir string, bytes int64) error {
	return writeOnce(filepath.Join(dir, "memory.reclaim"), strconv.FormatInt(bytes, 10))
}

func readTrimmed(path string) (string, error) {
	b, err := os.ReadFile(path) //nolint:gosec // path built from the cgroup root and a validated container id
	return strings.TrimSpace(string(b)), err
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
