// Package threat spots signs of a hijacked container or host process from /proc.
package threat

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Reason codes.
const (
	ReasonMinerName    = "miner_name"
	ReasonStratum      = "stratum_url"
	ReasonPoolPort     = "pool_port"
	ReasonTmpExec      = "runs_from_tmp"
	ReasonSustainedCPU = "sustained_cpu"
)

// clockTicks is the kernel's USER_HZ, 100 on every supported architecture.
const clockTicks = 100

var containerIDPattern = regexp.MustCompile(`[0-9a-f]{64}`)

// Rules are the signals a scan uses.
type Rules struct {
	CPUPercent float64
	MinRuntime time.Duration
	MinerNames []string
	PoolPorts  []int
}

// Finding is one suspicious process. The command line is never kept: it can carry secrets.
type Finding struct {
	PID         int
	Name        string
	Path        string
	CPUPercent  float64
	Reasons     []string
	ContainerID string
}

// Scan reads every process under root ("/proc" when empty) and returns the suspicious ones.
func Scan(root string, rules Rules) ([]Finding, error) {
	// ref: 0083793aff1d
	if root == "" {
		root = "/proc"
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	uptime := readUptime(root)
	var out []Finding
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if f, ok := inspect(filepath.Join(root, e.Name()), pid, uptime, rules); ok {
			out = append(out, f)
		}
	}
	return out, nil
}

func readUptime(root string) float64 {
	b, err := os.ReadFile(filepath.Join(root, "uptime")) //nolint:gosec // fixed /proc layout, root only overridden by tests
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

// lifetimeCPU is the process's average share of one core since it started, and its age.
func lifetimeCPU(dir string, uptime float64) (float64, time.Duration) {
	b, err := os.ReadFile(filepath.Join(dir, "stat")) //nolint:gosec // see readUptime
	if err != nil {
		return 0, 0
	}
	end := strings.LastIndexByte(string(b), ')')
	if end < 0 {
		return 0, 0
	}
	f := strings.Fields(string(b[end+1:]))
	if len(f) < 20 {
		return 0, 0
	}
	utime, _ := strconv.ParseFloat(f[11], 64)
	stime, _ := strconv.ParseFloat(f[12], 64)
	start, _ := strconv.ParseFloat(f[19], 64)
	age := uptime - start/clockTicks
	if age <= 0 {
		return 0, 0
	}
	return (utime + stime) / clockTicks / age * 100, time.Duration(age * float64(time.Second))
}

func inspect(dir string, pid int, uptime float64, rules Rules) (Finding, bool) {
	comm, err := os.ReadFile(filepath.Join(dir, "comm")) //nolint:gosec // see readUptime
	if err != nil {
		return Finding{}, false
	}
	f := Finding{PID: pid, Name: strings.TrimSpace(string(comm))}
	f.Path, _ = os.Readlink(filepath.Join(dir, "exe"))
	cpu, age := lifetimeCPU(dir, uptime)
	f.CPUPercent = cpu
	busy := age >= rules.MinRuntime && rules.CPUPercent > 0 && cpu >= rules.CPUPercent

	base := filepath.Base(strings.TrimSuffix(f.Path, " (deleted)"))
	if slices.ContainsFunc(rules.MinerNames, func(n string) bool { return strings.EqualFold(n, f.Name) || strings.EqualFold(n, base) }) {
		f.Reasons = append(f.Reasons, ReasonMinerName)
	}
	if cmd, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil { //nolint:gosec // see readUptime
		if s := strings.ToLower(string(cmd)); strings.Contains(s, "stratum+tcp://") || strings.Contains(s, "stratum+ssl://") {
			f.Reasons = append(f.Reasons, ReasonStratum)
		}
	}
	// A temp directory alone is normal for builds, so it only counts for a busy process.
	if busy && (strings.HasPrefix(f.Path, "/tmp/") || strings.HasPrefix(f.Path, "/var/tmp/") || strings.HasPrefix(f.Path, "/dev/shm/")) {
		f.Reasons = append(f.Reasons, ReasonTmpExec)
	}
	if busy && connectsToPort(dir, rules.PoolPorts) {
		f.Reasons = append(f.Reasons, ReasonPoolPort)
	}
	if len(f.Reasons) == 0 {
		return Finding{}, false
	}
	if busy {
		f.Reasons = append(f.Reasons, ReasonSustainedCPU)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "cgroup")); err == nil { //nolint:gosec // see readUptime
		f.ContainerID = containerIDPattern.FindString(string(b))
	}
	return f, true
}

// connectsToPort matches the process's own sockets against established connections of its network namespace.
func connectsToPort(dir string, ports []int) bool {
	inodes := map[string]bool{}
	fds, err := os.ReadDir(filepath.Join(dir, "fd"))
	if err != nil {
		return false
	}
	for _, fd := range fds {
		if link, err := os.Readlink(filepath.Join(dir, "fd", fd.Name())); err == nil {
			if inode, ok := strings.CutPrefix(link, "socket:["); ok {
				inodes[strings.TrimSuffix(inode, "]")] = true
			}
		}
	}
	for _, table := range []string{"tcp", "tcp6"} {
		b, err := os.ReadFile(filepath.Join(dir, "net", table)) //nolint:gosec // see readUptime
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			// 01 is ESTABLISHED.
			if len(f) < 10 || f[3] != "01" || !inodes[f[9]] {
				continue
			}
			_, hex, ok := strings.Cut(f[2], ":")
			port, err := strconv.ParseUint(hex, 16, 16)
			if ok && err == nil && slices.Contains(ports, int(port)) {
				return true
			}
		}
	}
	return false
}
