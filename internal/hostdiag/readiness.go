package hostdiag

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Readiness check names. The sysctl ones are also valid catalog host_requirements.
const (
	CheckMaxMapCount     = "vm.max_map_count"
	CheckInotifyWatches  = "fs.inotify.max_user_watches"
	CheckInotifyInstance = "fs.inotify.max_user_instances"
	NameClockSync        = "clock_sync"
	NameOSEOL            = "os_eol"
)

// Readiness statuses.
const (
	StatusOK      = "ok"
	StatusWarn    = "warn"
	StatusUnknown = "unknown"
	StatusNA      = "not_applicable"
)

//go:embed os_eol.json
var osEOLData []byte

// sysctlPaths maps a sysctl check to its /proc/sys file.
var sysctlPaths = map[string]string{
	CheckMaxMapCount:     "/proc/sys/vm/max_map_count",
	CheckInotifyWatches:  "/proc/sys/fs/inotify/max_user_watches",
	CheckInotifyInstance: "/proc/sys/fs/inotify/max_user_instances",
}

// ValidRequirementCheck reports whether a template may require this check with a minimum.
func ValidRequirementCheck(name string) bool {
	// ref: 13cba5fac89a
	_, ok := sysctlPaths[name]
	return ok
}

// Reader is the file seam the checks read through.
type Reader interface {
	ReadFile(name string) ([]byte, error)
}

// OSReader reads the real host.
type OSReader struct{}

// ReadFile reads a file from the host.
func (OSReader) ReadFile(name string) ([]byte, error) { return os.ReadFile(name) } //nolint:gosec // callers pass fixed /proc, /run and /etc paths

// Thresholds are the floors the doctor compares against. All come from runtime settings.
type Thresholds struct {
	MapCount, InotifyWatches, InotifyInstances int64
	EOLWarnDays                                int
}

// Result is one readiness verdict. Fix is a command to show; the sysctl ones can also be
// applied by a person through the host.sysctl.raise fix (internal/hostsysctl).
type Result struct {
	Check   string `json:"check"`
	Status  string `json:"status"`
	Value   string `json:"value,omitempty"`
	Want    string `json:"want,omitempty"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
}

// SysctlFix is the display-only command pair for a sysctl value.
func SysctlFix(check string, want int64) string {
	// One file per setting keeps the persist command idempotent when several settings are unmet.
	return fmt.Sprintf("Run now:\n  sudo sysctl -w %s=%d\nPersist (safe to re-run):\n  echo '%s=%d' | \\\n    sudo tee /etc/sysctl.d/99-zz-levelrail-%s.conf", check, want, check, want, check)
}

// CheckSysctl compares one sysctl against a minimum.
func CheckSysctl(r Reader, goos, check string, floor int64) Result {
	if goos != "linux" {
		return Result{Check: check, Status: StatusNA, Message: "kernel settings are read on Linux only"}
	}
	path, ok := sysctlPaths[check]
	if !ok {
		return Result{Check: check, Status: StatusUnknown, Message: "unknown check"}
	}
	raw, err := r.ReadFile(path)
	if err != nil {
		return Result{Check: check, Status: StatusUnknown, Message: check + " could not be read"}
	}
	got, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return Result{Check: check, Status: StatusUnknown, Message: check + " has an unreadable value"}
	}
	res := Result{Check: check, Value: strconv.FormatInt(got, 10), Want: strconv.FormatInt(floor, 10)}
	if got >= floor {
		res.Status, res.Message = StatusOK, fmt.Sprintf("%s is %d (needs at least %d)", check, got, floor)
		return res
	}
	res.Status = StatusWarn
	res.Message = fmt.Sprintf("%s is %d, below the %d that search engines and file sync apps need", check, got, floor)
	res.Fix = SysctlFix(check, floor)
	return res
}

// CheckClockSync reads the timesyncd marker; chrony and ntpd hosts report unknown, not a failure.
func CheckClockSync(r Reader, goos string) Result {
	if goos != "linux" {
		return Result{Check: NameClockSync, Status: StatusNA, Message: "clock sync is read on Linux only"}
	}
	if _, err := r.ReadFile("/run/systemd/timesync/synchronized"); err == nil {
		return Result{Check: NameClockSync, Status: StatusOK, Message: "the system clock is synchronized"}
	}
	return Result{Check: NameClockSync, Status: StatusUnknown, Message: "clock sync state not readable here",
		Fix: "Check with `timedatectl status`; enable sync with `sudo timedatectl set-ntp true`."}
}

// CheckOSEOL compares /etc/os-release against the embedded end of life table.
func CheckOSEOL(r Reader, goos string, now time.Time, warnDays int) Result {
	if goos != "linux" {
		return Result{Check: NameOSEOL, Status: StatusNA, Message: "OS support dates are read on Linux only"}
	}
	raw, err := r.ReadFile("/etc/os-release")
	if err != nil {
		return Result{Check: NameOSEOL, Status: StatusUnknown, Message: "/etc/os-release could not be read"}
	}
	id, ver, _ := ParseOSReleaseFields(string(raw))
	return JudgeOSEOL(id, ver, now, warnDays)
}

// JudgeOSEOL judges a distribution id and VERSION_ID, read here or reported by a node.
func JudgeOSEOL(id, ver string, now time.Time, warnDays int) Result {
	// Debian and RHEL families use the major number in their table.
	switch id {
	case "debian", "rhel", "centos", "rocky", "almalinux":
		ver, _, _ = strings.Cut(ver, ".")
	}
	var table map[string]map[string]string
	if json.Unmarshal(osEOLData, &table) != nil {
		return Result{Check: NameOSEOL, Status: StatusUnknown, Message: "support date table is unreadable"}
	}
	date, ok := table[id][ver]
	if !ok {
		return Result{Check: NameOSEOL, Status: StatusUnknown, Message: fmt.Sprintf("no support date known for %s %s", id, ver)}
	}
	eol, err := time.Parse("2006-01-02", date)
	if err != nil {
		return Result{Check: NameOSEOL, Status: StatusUnknown, Message: "support date table is unreadable"}
	}
	left := int(eol.Sub(now).Hours() / 24)
	res := Result{Check: NameOSEOL, Value: id + " " + ver, Want: date}
	switch {
	case left < 0:
		res.Status = StatusWarn
		res.Message = fmt.Sprintf("%s %s reached end of life on %s and no longer gets security fixes", id, ver, date)
		res.Fix = "Plan an upgrade to a supported release, then run the distribution upgrade tool."
	case left <= warnDays:
		res.Status = StatusWarn
		res.Message = fmt.Sprintf("%s %s reaches end of life on %s (%d days)", id, ver, date, left)
		res.Fix = "Plan an upgrade to a supported release before that date."
	default:
		res.Status, res.Message = StatusOK, fmt.Sprintf("%s %s is supported until %s", id, ver, date)
	}
	return res
}

// ParseOSReleaseFields reads ID, VERSION_ID and PRETTY_NAME out of an os-release file.
func ParseOSReleaseFields(s string) (id, version, name string) {
	for _, line := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "ID":
			id = strings.ToLower(v)
		case "VERSION_ID":
			version = v
		case "PRETTY_NAME":
			name = v
		}
	}
	return id, version, name
}

// Evaluate runs every readiness check against the floors in t.
func Evaluate(r Reader, goos string, now time.Time, t Thresholds) []Result {
	return []Result{
		CheckSysctl(r, goos, CheckMaxMapCount, t.MapCount),
		CheckSysctl(r, goos, CheckInotifyWatches, t.InotifyWatches),
		CheckSysctl(r, goos, CheckInotifyInstance, t.InotifyInstances),
		CheckClockSync(r, goos),
		CheckOSEOL(r, goos, now, t.EOLWarnDays),
	}
}
