package version

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

//go:embed upgrade_path.json
var upgradePathJSON []byte

// PathStatus is the verdict of ResolveUpgradePath.
type PathStatus string

// Path verdicts: direct, stops required first, or older than min_from.
const (
	PathDirect      PathStatus = "direct"
	PathNeedsStop   PathStatus = "needs_stop"
	PathUnsupported PathStatus = "unsupported"
)

// UpgradePathRule is the supported-jump data shipped inside the binary.
type UpgradePathRule struct {
	MinFrom string   `json:"min_from"`
	Stops   []string `json:"stops"`
}

// UpgradePath is the result for one from/to pair. Chain lists the stops to run
// first, in order, then the target.
type UpgradePath struct {
	Status   PathStatus `json:"status"`
	MinFrom  string     `json:"min_from"`
	Stops    []string   `json:"stops"`
	NextStop string     `json:"next_stop,omitempty"`
	Chain    []string   `json:"chain"`
}

// EmbeddedUpgradePathRule parses the rule compiled into this binary.
func EmbeddedUpgradePathRule() (UpgradePathRule, error) {
	// ref: f4fec902277a
	var r UpgradePathRule
	if err := json.Unmarshal(upgradePathJSON, &r); err != nil {
		return UpgradePathRule{}, fmt.Errorf("parse upgrade path rule: %w", err)
	}
	return r, nil
}

// ResolveUpgradePath applies rule to a jump. A stop is a release that must run
// once; stops strictly between from and to are required, a from equal to a stop
// is always allowed even when older than min_from.
func ResolveUpgradePath(rule UpgradePathRule, from, to string) (UpgradePath, error) {
	// Identical or development builds are never judged against min_from.
	if strings.TrimSpace(from) == strings.TrimSpace(to) || isDevBuild(from) || isDevBuild(to) {
		return UpgradePath{Status: PathDirect, MinFrom: rule.MinFrom, Stops: append([]string{}, rule.Stops...), Chain: []string{}}, nil
	}
	f, err := parseSemver(from)
	if err != nil {
		return UpgradePath{}, fmt.Errorf("from version: %w", err)
	}
	t, err := parseSemver(to)
	if err != nil {
		return UpgradePath{}, fmt.Errorf("to version: %w", err)
	}
	minFrom, err := parseSemver(rule.MinFrom)
	if err != nil {
		return UpgradePath{}, fmt.Errorf("min_from: %w", err)
	}
	type stop struct {
		tag string
		v   semver
	}
	var stops []stop
	for _, s := range rule.Stops {
		v, err := parseSemver(s)
		if err != nil {
			return UpgradePath{}, fmt.Errorf("stop %q: %w", s, err)
		}
		stops = append(stops, stop{s, v})
	}
	// Insertion sort keeps the rule order-independent without extra imports.
	for i := 1; i < len(stops); i++ {
		for j := i; j > 0 && stops[j].v.less(stops[j-1].v); j-- {
			stops[j], stops[j-1] = stops[j-1], stops[j]
		}
	}
	res := UpgradePath{MinFrom: rule.MinFrom, Stops: append([]string{}, rule.Stops...), Chain: []string{}}
	if res.Stops == nil {
		res.Stops = []string{}
	}
	onStop := false
	for _, s := range stops {
		if s.v.compare(f) == 0 {
			onStop = true
		}
	}
	if f.less(minFrom) && !onStop {
		res.Status = PathUnsupported
		return res, nil
	}
	if !f.less(t) {
		res.Status = PathDirect
		return res, nil
	}
	for _, s := range stops {
		if f.less(s.v) && s.v.less(t) {
			res.Chain = append(res.Chain, s.tag)
		}
	}
	res.Chain = append(res.Chain, to)
	if len(res.Chain) > 1 {
		res.Status = PathNeedsStop
		res.NextStop = res.Chain[0]
		return res, nil
	}
	res.Status = PathDirect
	return res, nil
}

// isDevBuild is true for a version that is not a real release: a dirty build,
// or 0.0.0 with a pre-release or build suffix such as a Go pseudo-version.
func isDevBuild(s string) bool {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if strings.Contains(s, "dirty") {
		return true
	}
	core, _, _ := strings.Cut(s, "-")
	core, _, _ = strings.Cut(core, "+")
	return core == "0.0.0" && s != core
}

type semver struct {
	major, minor, patch int
	pre                 string
}

func parseSemver(s string) (semver, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	core, pre, _ := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return semver{}, fmt.Errorf("invalid version %q", s)
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 {
			return semver{}, fmt.Errorf("invalid version %q", s)
		}
		n[i] = v
	}
	return semver{n[0], n[1], n[2], pre}, nil
}

func (a semver) compare(b semver) int {
	for _, d := range [3]int{a.major - b.major, a.minor - b.minor, a.patch - b.patch} {
		if d != 0 {
			if d < 0 {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.pre == b.pre:
		return 0
	case a.pre == "":
		return 1
	case b.pre == "":
		return -1
	case a.pre < b.pre:
		return -1
	}
	return 1
}

func (a semver) less(b semver) bool { return a.compare(b) < 0 }
