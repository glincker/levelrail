package compose

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// stringList accepts a single string or a list, as tmpfs: and dns: do.
type stringList []string

// UnmarshalYAML implements the string-or-list union.
func (l *stringList) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*l = stringList{node.Value}
		return nil
	}
	var items []string
	if err := node.Decode(&items); err != nil {
		return fmt.Errorf("expected a string or a list of strings")
	}
	*l = items
	return nil
}

// hostList accepts extra_hosts as "host:ip" entries or a host: ip map.
type hostList []string

// UnmarshalYAML implements the list-or-map union.
func (h *hostList) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		var m map[string]string
		if err := node.Decode(&m); err != nil {
			return fmt.Errorf("extra_hosts: expected host: ip pairs")
		}
		for k, v := range m {
			*h = append(*h, k+":"+v)
		}
		sort.Strings(*h)
		return nil
	}
	var items []string
	if err := node.Decode(&items); err != nil {
		return fmt.Errorf("extra_hosts: expected a list of host:ip entries")
	}
	for i, it := range items {
		// Compose also writes name=ip.
		if name, ip, ok := strings.Cut(it, "="); ok {
			items[i] = name + ":" + strings.Trim(ip, "[]")
		}
	}
	*h = items
	return nil
}

// sysctlMap accepts sysctls: as a map or a list of "key=value" entries.
type sysctlMap map[string]string

// UnmarshalYAML implements the map-or-list union.
func (s *sysctlMap) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		var m map[string]string
		if err := node.Decode(&m); err != nil {
			return fmt.Errorf("sysctls: expected key: value pairs")
		}
		*s = m
		return nil
	}
	var items []string
	if err := node.Decode(&items); err != nil {
		return fmt.Errorf("sysctls: expected a map or key=value list")
	}
	out := make(sysctlMap, len(items))
	for _, it := range items {
		k, v := splitKV(it)
		out[k] = v
	}
	*s = out
	return nil
}

func splitKV(s string) (string, string) {
	for i := 0; i < len(s); i++ {
		if s[i] == '=' {
			return s[:i], s[i+1:]
		}
	}
	return s, ""
}

// memoryReservation turns a size spec cannot read, such as "100mb", into bytes.
// Anything else is returned as written, so spec still reports a bad value.
func memoryReservation(raw string) string {
	// A kb, mb or gb suffix becomes bytes, which every reader takes.
	if _, err := spec.ParseByteSize(raw, math.MaxInt64); err == nil && !strings.HasSuffix(strings.ToLower(strings.TrimSpace(raw)), "b") {
		return raw
	}
	n, err := parseMemoryBytes(raw)
	if err != nil {
		return raw
	}
	return strconv.FormatInt(n, 10)
}

// runtimeFromService maps the tuning keys onto the allowlisted options. An
// invalid option is skipped with a warning naming it; an invalid cap_drop or
// read_only fails the deploy so hardening never fails open.
func runtimeFromService(svc Service, networks []spec.ServiceNetwork) (*spec.RuntimeOptions, []string, error) {
	r := &spec.RuntimeOptions{
		Ulimits: svc.Ulimits, Init: svc.Init, ExtraHosts: svc.ExtraHosts,
		DNS: svc.DNS, Sysctls: svc.Sysctls, PidsLimit: svc.PidsLimit,
		Platform:      strings.ToLower(strings.TrimSpace(svc.Platform)),
		VolumeOverlap: svc.VolumeOverlap,
		StopSignal:    strings.ToUpper(strings.TrimSpace(svc.StopSignal)),
		TTY:           svc.TTY, StdinOpen: svc.StdinOpen,
		MemoryReservation: string(svc.MemReservation),
		Networks:          networks,
	}
	for _, t := range svc.Tmpfs {
		r.Tmpfs = append(r.Tmpfs, spec.NormalizeTmpfs(t))
	}
	for _, c := range svc.CapDrop {
		r.CapDrop = append(r.CapDrop, spec.NormalizeCap(c))
	}
	if svc.ReadOnly {
		on := true
		r.ReadOnly = &on
	}
	var warns []string
	if r.MemoryReservation == "" && svc.Deploy != nil {
		r.MemoryReservation = string(svc.Deploy.Resources.Reservations.Memory)
	}
	r.MemoryReservation = memoryReservation(r.MemoryReservation)
	if svc.CPUShares != "" {
		n, err := strconv.Atoi(string(svc.CPUShares))
		if err != nil {
			warns = append(warns, "cpu_shares: not applied, expected a whole number")
		}
		r.CPUShares = n
	}
	if l := svc.Logging; l != nil {
		opts, lw := logOptions(*l)
		r.Logging, warns = opts, append(warns, lw...)
	}
	if svc.StopGracePeriod != "" {
		d, err := time.ParseDuration(svc.StopGracePeriod)
		if err != nil || d < 0 {
			warns = append(warns, "stop_grace_period: not applied, expected a duration such as 30s")
		} else {
			// A sub-second grace would truncate to an immediate SIGKILL.
			secs := max(int(math.Ceil(d.Seconds())), 1)
			if d == 0 {
				secs = 0
			}
			r.StopTimeout = &secs
		}
	}
	if w := emulationWarning(r.Platform); w != "" {
		warns = append(warns, w)
	}
	out, more, err := r.Sanitize()
	return out, append(warns, more...), err
}

// rawLogging is logging:, of which only the file size limits carry over.
type rawLogging struct {
	Driver  string            `yaml:"driver"`
	Options map[string]string `yaml:"options"`
}

func logOptions(l rawLogging) (*spec.LogOptions, []string) {
	if l.Driver != "" && l.Driver != "json-file" && l.Driver != "local" {
		return nil, []string{"logging: not applied, only the json-file and local drivers can be read by the platform"}
	}
	out := &spec.LogOptions{Driver: l.Driver}
	var warns []string
	for _, k := range slices.Sorted(maps.Keys(l.Options)) {
		v := l.Options[k]
		switch k {
		case "max-size":
			out.MaxSize = v
		case "max-file":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				warns = append(warns, "logging.options.max-file: not applied, expected a positive number")
				continue
			}
			out.MaxFiles = n
		default:
			warns = append(warns, "logging.options."+k+": not applied")
		}
	}
	if *out == (spec.LogOptions{}) {
		return nil, warns
	}
	return out, warns
}

var cpusetPattern = regexp.MustCompile(`^[0-9]+(-[0-9]+)?(,[0-9]+(-[0-9]+)?)*$`)

// applyCPUSet pins through the app's own resource setting, which the dashboard also edits.
func applyCPUSet(d *store.DesiredService, raw yamlScalarString) []string {
	set := strings.ReplaceAll(string(raw), " ", "")
	if set == "" {
		return nil
	}
	if !cpusetPattern.MatchString(set) {
		return []string{"cpuset: not applied, expected a list such as 0,1 or 0-3"}
	}
	if d.Resources == nil {
		d.Resources = &store.ServiceResources{}
	}
	d.Resources.CPUSetCPUs = set
	return nil
}

// appliedRuntimeKeys names the keys a preview should report as carried through.
func appliedRuntimeKeys(svc Service) []string {
	var out []string
	for _, k := range []struct {
		name string
		set  bool
	}{
		{"stop_signal", svc.StopSignal != ""},
		{"tty", svc.TTY},
		{"stdin_open", svc.StdinOpen},
		{"logging", svc.Logging != nil},
		{"mem_reservation", svc.MemReservation != "" || (svc.Deploy != nil && svc.Deploy.Resources.Reservations.Memory != "")},
		{"cpu_shares", svc.CPUShares != ""},
		{"cpuset", svc.CPUSet != ""},
	} {
		if k.set {
			out = append(out, k.name)
		}
	}
	return out
}

// emulationWarning flags a platform that differs from this host, which runs only with
// qemu binfmt support and is slower. Nodes of another architecture may still run it natively.
func emulationWarning(platform string) string {
	arch, _, _ := strings.Cut(strings.TrimPrefix(platform, "linux/"), "/")
	if platform == "" || arch == runtime.GOARCH {
		return ""
	}
	return fmt.Sprintf("platform: %s differs from this host (%s); it runs under emulation (qemu binfmt) on a node of another architecture, which is slower", platform, runtime.GOARCH)
}
