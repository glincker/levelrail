// Package hwhealth reads the signs of failing hardware that Linux exposes to
// an unprivileged process: degraded RAID, filesystems forced read only,
// memory errors, temperatures and, through smartctl, disk SMART data.
package hwhealth

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Zone is one temperature sensor.
type Zone struct {
	Name    string
	Celsius float64
}

// Report is what one read of the host found. Sources counts the places that
// could be read, so zero means nothing is known rather than all is well.
type Report struct {
	Sources         int
	DegradedArrays  []string
	ReadOnlyMounts  []string
	UncorrectedMem  int
	CorrectedMem    int
	HottestZone     Zone
	TemperatureRead bool
	SMART           SMART
}

// diskFilesystems excludes images and virtual filesystems that are read only by design.
var diskFilesystems = []string{"ext2", "ext3", "ext4", "xfs", "btrfs", "f2fs"}

var mdMembers = regexp.MustCompile(`\[[U_]*_[U_]*\]`)

// Collect reads below root, which is "/" outside tests.
func Collect(root string) Report {
	// ref: 8941c67fc1ad
	var r Report
	if raw, err := os.ReadFile(filepath.Join(root, "proc/mdstat")); err == nil { // #nosec G304 -- fixed kernel paths below the given root
		r.Sources++
		r.DegradedArrays = degradedArrays(string(raw))
	}
	if raw, err := os.ReadFile(filepath.Join(root, "proc/self/mountinfo")); err == nil { // #nosec G304 -- fixed kernel paths below the given root
		r.Sources++
		r.ReadOnlyMounts = readOnlyMounts(string(raw))
	}
	r.readMemoryErrors(root)
	r.readTemperatures(root)
	return r
}

func degradedArrays(mdstat string) []string {
	var out []string
	current := ""
	for _, line := range strings.Split(mdstat, "\n") {
		if name, _, ok := strings.Cut(line, " : "); ok && strings.HasPrefix(name, "md") {
			current = name
			continue
		}
		if current != "" && mdMembers.MatchString(line) {
			out = append(out, current)
			current = ""
		}
	}
	return out
}

// readOnlyMounts looks at the superblock options only: a service sandbox makes
// its own view of a healthy disk read only through the per mount options.
func readOnlyMounts(mountinfo string) []string {
	seen := map[string]string{}
	for _, line := range strings.Split(mountinfo, "\n") {
		before, after, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		mount, super := strings.Fields(before), strings.Fields(after)
		if len(mount) < 5 || len(super) < 3 || !slices.Contains(diskFilesystems, super[0]) {
			continue
		}
		opts := strings.Split(super[2], ",")
		if !slices.Contains(opts, "ro") && !slices.Contains(opts, "emergency_ro") && !slices.Contains(opts, "shutdown") {
			continue
		}
		device, point := super[1], mount[4]
		if prev, dup := seen[device]; !dup || len(point) < len(prev) {
			seen[device] = point
		}
	}
	var out []string
	for _, point := range seen {
		out = append(out, point)
	}
	sort.Strings(out)
	return out
}

func (r *Report) readMemoryErrors(root string) {
	controllers, _ := filepath.Glob(filepath.Join(root, "sys/devices/system/edac/mc/mc*"))
	for _, dir := range controllers {
		ue, ueOK := readInt(filepath.Join(dir, "ue_count"))
		ce, ceOK := readInt(filepath.Join(dir, "ce_count"))
		if ueOK || ceOK {
			r.Sources++
		}
		r.UncorrectedMem += ue
		r.CorrectedMem += ce
	}
}

func (r *Report) readTemperatures(root string) {
	zones, _ := filepath.Glob(filepath.Join(root, "sys/class/thermal/thermal_zone*"))
	for _, dir := range zones {
		milli, ok := readInt(filepath.Join(dir, "temp"))
		// Virtual machines report zero or nonsense for absent sensors.
		if !ok || milli <= 0 || milli > 200_000 {
			continue
		}
		name := filepath.Base(dir)
		if raw, err := os.ReadFile(filepath.Join(dir, "type")); err == nil { // #nosec G304 -- fixed kernel paths below the given root
			name = strings.TrimSpace(string(raw))
		}
		r.Sources++
		if c := float64(milli) / 1000; !r.TemperatureRead || c > r.HottestZone.Celsius {
			r.HottestZone, r.TemperatureRead = Zone{Name: name, Celsius: c}, true
		}
	}
}

func readInt(path string) (int, bool) {
	raw, err := os.ReadFile(path) // #nosec G304 -- fixed kernel paths below the given root
	if err != nil {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	return n, err == nil
}
