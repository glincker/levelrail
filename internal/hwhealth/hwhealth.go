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
	"unicode"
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

var mdMembers = regexp.MustCompile(`\[[UE_]*[E_][UE_]*\]`)

// HostOSReleasePath is where a containerized agent gets the server's os-release, mounted read only.
const HostOSReleasePath = "/host/etc/os-release"

// ReasonContained marks a report read from inside a container, which sees only part of the server.
const ReasonContained = "read from inside a container, so only part of the server is visible"

// LimitIfContained marks coverage as partial when root holds a container marker.
func (r *Report) LimitIfContained(root string) {
	if r.SMART.Unavailable != "" {
		return
	}
	for _, marker := range []string{".dockerenv", "run/.containerenv"} {
		if _, err := os.Stat(filepath.Join(root, marker)); err == nil {
			r.SMART.Unavailable = ReasonContained
			return
		}
	}
}

// Caps on a report received from another server.
const (
	maxReportItems = 32
	maxReportText  = 200
)

// Sanitized bounds and strips node-reported text before it is stored or shown.
func (r Report) Sanitized() Report {
	r.DegradedArrays = cleanList(r.DegradedArrays)
	r.ReadOnlyMounts = cleanList(r.ReadOnlyMounts)
	r.HottestZone.Name = cleanText(r.HottestZone.Name)
	r.SMART.Unavailable = cleanText(r.SMART.Unavailable)
	disks := slices.Clone(r.SMART.Disks[:min(len(r.SMART.Disks), maxReportItems)])
	for i := range disks {
		disks[i].Name, disks[i].Unavailable = cleanText(disks[i].Name), cleanText(disks[i].Unavailable)
	}
	r.SMART.Disks = disks
	return r
}

func cleanList(in []string) []string {
	var out []string
	for _, s := range in[:min(len(in), maxReportItems)] {
		out = append(out, cleanText(s))
	}
	return out
}

func cleanText(s string) string {
	s = strings.Map(func(c rune) rune {
		if !unicode.IsPrint(c) {
			return -1
		}
		return c
	}, s)
	if len(s) > maxReportText {
		s = strings.ToValidUTF8(s[:maxReportText], "")
	}
	return s
}

// Collect reads below root, which is "/" outside tests.
func Collect(root string) Report {
	// ref: 8941c67fc1ad
	var r Report
	if raw, err := os.ReadFile(filepath.Join(root, "proc/mdstat")); err == nil { // #nosec G304 -- fixed kernel paths below the given root
		r.Sources++
		r.DegradedArrays = degradedArrays(string(raw), isDSM(root))
	}
	if raw, err := os.ReadFile(filepath.Join(root, "proc/self/mountinfo")); err == nil { // #nosec G304 -- fixed kernel paths below the given root
		r.Sources++
		r.ReadOnlyMounts = readOnlyMounts(string(raw))
	}
	r.readMemoryErrors(root)
	r.readTemperatures(root)
	return r
}

type mdArray struct {
	name     string
	up       int
	degraded bool
	failed   bool
	active   int             // listed members that are neither failed nor spare
	disks    map[string]bool // disks behind every listed member
}

var (
	mdSlots     = regexp.MustCompile(`\[[UE_]+\]`)
	mdMember    = regexp.MustCompile(`^([a-z0-9-]+)\[\d+\]((?:\([A-Z]\))*)$`)
	mdPartition = regexp.MustCompile(`^(sd[a-z]+|(?:sata|sas|nvme\d+n)\d+)(?:p?\d+)?$`)
	// Expansion unit and NVMe cache disks never join the DSM system mirrors.
	outsideSystemMirror = regexp.MustCompile(`^(sd[a-z]{2,}|nvme.*)$`)
)

// isDSM reads kernel paths, which a container sees unlike the files under /etc.
func isDSM(root string) bool {
	if _, err := os.Stat(filepath.Join(root, "proc/sys/kernel/syno_hw_version")); err == nil {
		return true
	}
	raw, err := os.ReadFile(filepath.Join(root, "proc/cmdline")) // #nosec G304 -- fixed kernel paths below the given root
	return err == nil && strings.Contains(string(raw), "syno_hw_version=")
}

func parseMdstat(mdstat string) []*mdArray {
	var out []*mdArray
	var current *mdArray
	for _, line := range strings.Split(mdstat, "\n") {
		if name, rest, ok := strings.Cut(line, " : "); ok && strings.HasPrefix(name, "md") {
			current = &mdArray{name: name, disks: map[string]bool{}}
			current.addMembers(rest)
			out = append(out, current)
			continue
		}
		if slots := mdSlots.FindString(line); current != nil && slots != "" {
			current.up = strings.Count(slots, "U")
			current.degraded = mdMembers.MatchString(slots)
		}
	}
	return out
}

func (a *mdArray) addMembers(fields string) {
	for _, field := range strings.Fields(fields) {
		m := mdMember.FindStringSubmatch(field)
		if m == nil {
			continue
		}
		if d := mdPartition.FindStringSubmatch(m[1]); d != nil {
			a.disks[d[1]] = true
		}
		// DSM marks a member with I/O errors (E), which md itself does not report as failed.
		bad := strings.Contains(m[2], "(F)") || strings.Contains(m[2], "(E)")
		a.failed = a.failed || bad
		if !bad && !strings.Contains(m[2], "(S)") {
			a.active++
		}
	}
}

func degradedArrays(mdstat string, dsm bool) []string {
	arrays := parseMdstat(mdstat)
	installed := map[string]bool{}
	for _, a := range arrays {
		for disk := range a.disks {
			if systemArray(a.name) || !outsideSystemMirror.MatchString(disk) {
				installed[disk] = true
			}
		}
	}
	var out []string
	for _, a := range arrays {
		if a.degraded && (!dsm || !systemArray(a.name) || a.lostMember(installed)) {
			out = append(out, a.name)
		}
	}
	return out
}

// DSM gives md0 (system) and md1 (swap) one slot per bay.
func systemArray(name string) bool { return name == "md0" || name == "md1" }

// lostMember tells a real fault from an empty bay: a failed or rebuilding
// member, or an installed disk that is no longer in the mirror.
func (a *mdArray) lostMember(installed map[string]bool) bool {
	if a.failed || a.up == 0 || a.active > a.up {
		return true
	}
	for disk := range installed {
		if !a.disks[disk] {
			return true
		}
	}
	return false
}

// readOnlyMounts looks at the superblock options only: a service sandbox makes
// its own view of a healthy disk read only through the per mount options.
func readOnlyMounts(mountinfo string) []string {
	seen := map[string]string{}
	byDesign := map[string]bool{}
	for _, line := range strings.Split(mountinfo, "\n") {
		before, after, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		mount, super := strings.Fields(before), strings.Fields(after)
		if len(mount) < 6 || len(super) < 3 || !slices.Contains(diskFilesystems, super[0]) || mount[4] == HostOSReleasePath {
			continue
		}
		opts := strings.Split(super[2], ",")
		if !slices.Contains(opts, "ro") && !slices.Contains(opts, "emergency_ro") && !slices.Contains(opts, "shutdown") {
			continue
		}
		device, point := super[1], mount[4]
		if (point == "/" || point == "/usr") && roByDesign(strings.Split(mount[5], ","), opts) {
			byDesign[device] = true
			continue
		}
		if prev, dup := seen[device]; !dup || len(point) < len(prev) {
			seen[device] = point
		}
	}
	var out []string
	for device, point := range seen {
		if !byDesign[device] {
			out = append(out, point)
		}
	}
	sort.Strings(out)
	return out
}

// roByDesign tells a root or /usr mounted read only on purpose from one the kernel forced read only:
// the latter keeps rw mount options or carries an error flag.
func roByDesign(mountOpts, superOpts []string) bool {
	return slices.Contains(mountOpts, "ro") && !slices.ContainsFunc(superOpts, func(o string) bool {
		return o == "emergency_ro" || o == "shutdown" || o == "errors=remount-ro"
	})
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
