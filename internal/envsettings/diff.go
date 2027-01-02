// Package envsettings compares the settings of two copies of one app that run
// in different environments. It reports names and limits, never a variable value.
package envsettings

import (
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// Groups: worth a look, or usually different on purpose.
const (
	GroupLook     = "look"
	GroupExpected = "expected"
)

// Item is one setting that differs. An empty A or B means not set on that side.
type Item struct {
	Field string `json:"field"`
	Group string `json:"group"`
	A     string `json:"a"`
	B     string `json:"b"`
}

// Side is one app with what the store keeps outside its row.
type Side struct {
	App       store.DesiredService
	Processes []string
	// Protected marks the side whose environment is protected or production.
	Protected bool
}

// Diff lists the differences between two paired apps, worth a look first.
func Diff(a, b Side) []Item {
	// ref: c0bc36450116
	var out []Item
	add := func(field, group, x, y string) {
		if x != y {
			out = append(out, Item{Field: field, Group: group, A: x, B: y})
		}
	}

	probesA, probesB := probeNames(a.App.Health), probeNames(b.App.Health)
	switch {
	case probesA != probesB:
		add("health", GroupLook, probesA, probesB)
	case probesA != "" && !sameProbes(a.App.Health, b.App.Health):
		out = append(out, Item{Field: "health_config", Group: GroupLook, A: probesA, B: probesB})
	}

	memA, cpuA := limits(a.App.Resources)
	memB, cpuB := limits(b.App.Resources)
	add("memory", memoryGroup(a, b, memA, memB), number(memA), number(memB))
	add("cpu", GroupExpected, number(cpuA), number(cpuB))
	add("port", GroupLook, number(int64(a.App.Port)), number(int64(b.App.Port)))
	add("strategy", GroupExpected, a.App.Strategy, b.App.Strategy)

	onlyA, onlyB := onlyIn(volumePaths(a.App), volumePaths(b.App))
	add("volumes", GroupLook, onlyA, onlyB)
	onlyA, onlyB = onlyIn(a.Processes, b.Processes)
	add("processes", GroupLook, onlyA, onlyB)
	onlyA, onlyB = onlyIn(envKeys(a.App), envKeys(b.App))
	add("env_keys", GroupLook, onlyA, onlyB)

	add("replicas", GroupExpected, number(int64(a.App.Replicas)), number(int64(b.App.Replicas)))
	add("domains", GroupExpected, joined(a.App.Domains), joined(b.App.Domains))
	// Label values can hold anything, so only the keys that differ are named.
	onlyA, onlyB = onlyIn(labelKeys(a.App.Labels, b.App.Labels), labelKeys(b.App.Labels, a.App.Labels))
	add("labels", GroupExpected, onlyA, onlyB)
	add("host_port", GroupExpected, hostPort(a.App.HostPort), hostPort(b.App.HostPort))

	sort.SliceStable(out, func(i, j int) bool { return out[i].Group == GroupLook && out[j].Group != GroupLook })
	return out
}

// HasProbes reports whether h checks the app at all.
func HasProbes(h *store.ServiceHealth) bool { return probeNames(h) != "" }

func probeNames(h *store.ServiceHealth) string {
	if h == nil {
		return ""
	}
	var names []string
	if h.Readiness != nil {
		names = append(names, "readiness")
	}
	if h.Liveness != nil {
		names = append(names, "liveness")
	}
	if h.Startup != nil {
		names = append(names, "startup")
	}
	return strings.Join(names, ", ")
}

func sameProbes(a, b *store.ServiceHealth) bool {
	return a.ReadyTimeout == b.ReadyTimeout && sameProbe(a.Readiness, b.Readiness) &&
		sameProbe(a.Liveness, b.Liveness) && sameProbe(a.Startup, b.Startup)
}

func sameProbe(a, b *store.ServiceProbe) bool {
	if a == nil || b == nil {
		return a == b
	}
	follow := func(p *bool) bool { return p == nil || *p }
	return a.Port == b.Port && a.Path == b.Path && a.Scheme == b.Scheme && a.Host == b.Host && maps.Equal(a.Headers, b.Headers) && a.TLSSkipVerify == b.TLSSkipVerify &&
		follow(a.FollowRedirects) == follow(b.FollowRedirects) && a.ExpectedStatus == b.ExpectedStatus &&
		slices.Equal(a.Exec, b.Exec) && a.TCP == b.TCP && a.Interval == b.Interval && a.Timeout == b.Timeout &&
		a.Failures == b.Failures && a.Platform == b.Platform
}

// memoryGroup flags a smaller limit on the protected side; zero means no limit.
func memoryGroup(a, b Side, memA, memB int64) string {
	less := func(x, y int64) bool { return x != 0 && (y == 0 || x < y) }
	if (a.Protected && !b.Protected && less(memA, memB)) || (b.Protected && !a.Protected && less(memB, memA)) {
		return GroupLook
	}
	return GroupExpected
}

func limits(r *store.ServiceResources) (memory, cpus int64) {
	if r == nil {
		return 0, 0
	}
	return r.MemoryBytes, r.NanoCPUs
}

func number(n int64) string {
	if n == 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func hostPort(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

func volumePaths(s store.DesiredService) []string {
	var out []string
	for _, v := range s.Volumes {
		out = append(out, v.ContainerPath)
	}
	for _, m := range s.BindMounts {
		out = append(out, m.ContainerPath)
	}
	return out
}

func envKeys(s store.DesiredService) []string {
	var out []string
	for _, e := range store.NewDeployAttemptSnapshot(s).Env {
		out = append(out, e.Key)
	}
	return out
}

// labelKeys names the keys of a that b lacks or sets differently.
func labelKeys(a, b map[string]string) []string {
	var out []string
	for k, v := range a {
		if other, ok := b[k]; !ok || other != v {
			out = append(out, k)
		}
	}
	return out
}

func joined(list []string) string {
	s := slices.Clone(list)
	slices.Sort(s)
	return strings.Join(s, ", ")
}

func onlyIn(a, b []string) (onlyA, onlyB string) {
	missing := func(from, in []string) string {
		var out []string
		for _, v := range from {
			if !slices.Contains(in, v) {
				out = append(out, v)
			}
		}
		return joined(out)
	}
	return missing(a, b), missing(b, a)
}
