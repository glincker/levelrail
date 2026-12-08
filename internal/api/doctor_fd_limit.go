package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// dockerdFDsPerContainer is a sizing estimate for dockerd descriptors per container (log, stdio, shim, mounts), not a tuned threshold.
const dockerdFDsPerContainer = 32

// parseMaxOpenFiles reads the soft "Max open files" value from /proc/<pid>/limits text; unlimited is -1.
func parseMaxOpenFiles(limits string) (int64, bool) {
	// ref: 9c623218687b
	for _, line := range strings.Split(limits, "\n") {
		if !strings.HasPrefix(line, "Max open files") {
			continue
		}
		f := strings.Fields(strings.TrimPrefix(line, "Max open files"))
		if len(f) == 0 {
			return 0, false
		}
		if f[0] == "unlimited" {
			return -1, true
		}
		n, err := strconv.ParseInt(f[0], 10, 64)
		return n, err == nil
	}
	return 0, false
}

type fdInputs struct {
	open, limit, goroutines int64
	warnPct                 int
	dockerLimit             int64 // 0 when unreadable
	containers              int
}

// fdVerdict is the pure decision behind the fd_headroom check.
func fdVerdict(in fdInputs) doctorCheckResource {
	const code, name = "fd_headroom", "Open file headroom"
	if in.limit <= 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK,
			Message: fmt.Sprintf("no open file limit, %d files open, %d goroutines", in.open, in.goroutines)}
	}
	pct := in.open * 100 / in.limit
	detail := fmt.Sprintf("control plane uses %d of %d open files (%d%%), %d goroutines", in.open, in.limit, pct, in.goroutines)
	fix := "Raise the limit with a systemd drop-in: sudo systemctl edit levelrail, add [Service] and LimitNOFILE=1048576, then sudo systemctl restart levelrail."
	if pct >= int64(in.warnPct) {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn, Evidence: detail,
			Message: fmt.Sprintf("the control plane is over %d%% of its open file limit", in.warnPct), Fix: fix}
	}
	if in.dockerLimit > 0 && int64(in.containers)*dockerdFDsPerContainer > in.dockerLimit {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn, Evidence: detail,
			Message: fmt.Sprintf("the Docker daemon open file limit (%d) looks low for %d containers", in.dockerLimit, in.containers),
			Fix:     "Raise it with a drop-in: sudo systemctl edit docker, add [Service] and LimitNOFILE=1048576, then sudo systemctl restart docker (live-restore keeps containers running when it is on)."}
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: detail}
}

func (rt *Router) doctorCheckFDHeadroom(ctx context.Context) doctorCheckResource {
	const code, name = "fd_headroom", "Open file headroom"
	unknown := func(msg string) doctorCheckResource {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: msg}
	}
	if runtime.GOOS != "linux" {
		return unknown("open file limits are read on Linux only")
	}
	raw, err := os.ReadFile("/proc/self/limits")
	if err != nil {
		return unknown("process limits could not be read")
	}
	limit, ok := parseMaxOpenFiles(string(raw))
	if !ok {
		return unknown("process limits could not be read")
	}
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return unknown("open files could not be counted")
	}
	in := fdInputs{open: int64(len(entries)), limit: limit, goroutines: int64(runtime.NumGoroutine()), warnPct: 70}
	if rt.runtimeSettings != nil {
		in.warnPct = rt.runtimeSettings.Int(ctx, runtimesettings.KeyDoctorFDWarnPct)
	}
	if pid := dockerdPID("/proc"); pid != "" {
		if b, err := os.ReadFile(filepath.Join("/proc", pid, "limits")); err == nil { //nolint:gosec // fixed /proc path, numeric pid
			in.dockerLimit, _ = parseMaxOpenFiles(string(b))
		}
	}
	if lister, ok := rt.dockerPinger.(LocalContainerLister); ok {
		if all, err := lister.ListLocalContainers(ctx); err == nil {
			in.containers = len(all)
		}
	}
	return fdVerdict(in)
}

// dockerdPID finds the daemon by process name; empty when it is not visible.
func dockerdPID(root string) string {
	dirs, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	for _, d := range dirs {
		if _, err := strconv.Atoi(d.Name()); err != nil {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(root, d.Name(), "comm")); err == nil && strings.TrimSpace(string(b)) == "dockerd" { //nolint:gosec // fixed /proc path, numeric pid
			return d.Name()
		}
	}
	return ""
}
