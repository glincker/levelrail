// Package vmtop names what in the VM is using the processor and memory.
package vmtop

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// Commands run in the guest. Their outputs feed Rank.
var (
	StatsCommand = []string{"docker", "stats", "--no-stream", "--format", "{{json .}}"}
	NamesCommand = []string{"docker", "ps", "--no-trunc", "--format", "{{.Names}}\t{{.Label \"levelrail.app\"}}"}
)

// ServerName is the row for the control plane itself.
const ServerName = "Levelrail"

// Usage is one app, database, build or the server.
type Usage struct {
	Name       string  `json:"name"`
	CPUPercent float64 `json:"cpu_percent"`
	MemoryMiB  float64 `json:"memory_mib"`
	// Set when a reading could not be parsed, so it is not shown as zero.
	CPUUnknown    bool `json:"cpu_unknown,omitempty"`
	MemoryUnknown bool `json:"memory_unknown,omitempty"`
}

// ParseServer reads two processor tick counts one second apart, the ticks per second and the
// resident size in kB. It returns nil when there is no server row to show.
func ParseServer(out string) *Usage {
	f := strings.Fields(out)
	if len(f) != 4 {
		return nil
	}
	var v [4]float64
	for i, s := range f {
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil
		}
		v[i] = n
	}
	first, second, hz, kib := v[0], v[1], v[2], v[3]
	if hz <= 0 || second < first {
		return nil
	}
	return &Usage{Name: ServerName, CPUPercent: (second - first) / hz * 100, MemoryMiB: kib / 1024}
}

// Rank groups containers by app and sorts the busiest first. server is the control plane row.
func Rank(stats, names []byte, server *Usage) []Usage {
	// ref: 3f193ebf2018
	apps := map[string]string{}
	for _, line := range strings.Split(string(names), "\n") {
		if name, app, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok && app != "" {
			apps[name] = "app " + app
		}
	}
	sum := map[string]*Usage{}
	for _, line := range strings.Split(string(stats), "\n") {
		var row struct{ Name, CPUPerc, MemUsage string }
		if json.Unmarshal([]byte(line), &row) != nil || row.Name == "" {
			continue
		}
		name := apps[row.Name]
		switch {
		case name != "":
		case strings.HasPrefix(row.Name, "db-"):
			name = "database " + strings.TrimPrefix(row.Name, "db-")
		case strings.Contains(row.Name, "buildkit"):
			name = "builds"
		default:
			name = row.Name
		}
		u := sum[name]
		if u == nil {
			u = &Usage{Name: name}
			sum[name] = u
		}
		cpu, err := strconv.ParseFloat(strings.TrimSuffix(row.CPUPerc, "%"), 64)
		u.CPUPercent += cpu
		u.CPUUnknown = u.CPUUnknown || err != nil
		used, _, _ := strings.Cut(row.MemUsage, "/")
		size, ok := mib(strings.TrimSpace(used))
		u.MemoryMiB += size
		u.MemoryUnknown = u.MemoryUnknown || !ok
	}
	var out []Usage
	if server != nil {
		out = append(out, *server)
	}
	for _, u := range sum {
		out = append(out, *u)
	}
	slices.SortFunc(out, func(a, b Usage) int {
		return cmp.Or(cmp.Compare(b.CPUPercent, a.CPUPercent), cmp.Compare(b.MemoryMiB, a.MemoryMiB), cmp.Compare(a.Name, b.Name))
	})
	return out
}

func mib(s string) (float64, bool) {
	for _, unit := range []struct {
		suffix string
		factor float64
	}{{"TiB", 1024 * 1024}, {"GiB", 1024}, {"MiB", 1}, {"KiB", 1.0 / 1024}, {"kB", 1000.0 / (1024 * 1024)}, {"B", 1.0 / (1024 * 1024)}} {
		if v, ok := strings.CutSuffix(s, unit.suffix); ok {
			n, err := strconv.ParseFloat(v, 64)
			return n * unit.factor, err == nil
		}
	}
	return 0, false
}
