// Package runtimecve judges a container runtime version against published
// escape advisories kept as data. It calls no service.
package runtimecve

import (
	_ "embed" // the advisory table
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed advisories.json
var shipped []byte

// EnvFile names a JSON file that replaces the shipped table without a rebuild.
const EnvFile = "APP_RUNTIME_ADVISORIES_FILE"

// Status of one runtime. Unknown means "not known", never "safe".
const (
	StatusAffected = "affected"
	StatusNoneSeen = "none_listed"
	StatusUnknown  = "unknown"
)

// Advisory is one published escape.
type Advisory struct {
	ID        string   `json:"id"`
	URL       string   `json:"url"`
	Summary   string   `json:"summary"`
	Condition string   `json:"condition,omitempty"`
	Engines   []string `json:"engines,omitempty"`
	// Introduced is the first affected version, Fixed one release per maintained line.
	Introduced string   `json:"introduced"`
	Fixed      []string `json:"fixed"`
}

// FixCommand upgrades runc on the matching operating systems.
type FixCommand struct {
	OS            []string `json:"os"`
	Command       string   `json:"command"`
	DistroCommand string   `json:"distro_command"`
}

// Table is the advisory data.
type Table struct {
	CheckedOn     string       `json:"checked_on"`
	Source        string       `json:"source"`
	NewestLine    string       `json:"newest_line"`
	BackportingOS []string     `json:"backporting_os"`
	Advisories    []Advisory   `json:"advisories"`
	FixCommands   []FixCommand `json:"fix_commands"`
}

// Input describes one runtime. OS is the engine's operating system string.
type Input struct {
	Version string
	Engine  string
	OS      string
}

// Result is the verdict for one runtime.
type Result struct {
	Status  string
	Reason  string
	Matched []Advisory
	// Target is the lowest upstream release that fixes every match.
	Target  string
	Command string
}

// Load reads the override file named by EnvFile, else the shipped table.
func Load() (Table, error) {
	// ref: 5f194f9ca59f
	raw := shipped
	if path := os.Getenv(EnvFile); path != "" {
		b, err := os.ReadFile(path) //nolint:gosec // operator-set path
		if err != nil {
			return Table{}, fmt.Errorf("runtimecve: read advisories: %w", err)
		}
		raw = b
	}
	return Parse(raw)
}

// Parse decodes and validates a table, so a bad file never reads as "no advisories".
func Parse(raw []byte) (Table, error) {
	var t Table
	if err := json.Unmarshal(raw, &t); err != nil {
		return Table{}, fmt.Errorf("runtimecve: decode advisories: %w", err)
	}
	if len(t.Advisories) == 0 {
		return Table{}, fmt.Errorf("runtimecve: advisory table is empty")
	}
	if _, ok := parseVersion(t.NewestLine + ".0"); !ok {
		return Table{}, fmt.Errorf("runtimecve: bad newest_line %q", t.NewestLine)
	}
	for _, a := range t.Advisories {
		if a.ID == "" || len(a.Fixed) == 0 {
			return Table{}, fmt.Errorf("runtimecve: advisory %q has no id or fixed release", a.ID)
		}
		for _, v := range append([]string{a.Introduced}, a.Fixed...) {
			if _, ok := parseVersion(v); !ok {
				return Table{}, fmt.Errorf("runtimecve: advisory %s has bad version %q", a.ID, v)
			}
		}
	}
	return t, nil
}

type version struct {
	major, minor, patch, rc int
	suffix                  string
}

// finalRC ranks a final release above every release candidate.
const finalRC = 1 << 30

var versionRE = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-rc\.?(\d+))?([-+~.].*)?$`)

func parseVersion(s string) (version, bool) {
	m := versionRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return version{}, false
	}
	v := version{rc: finalRC, suffix: m[5]}
	for i, dst := range []*int{&v.major, &v.minor, &v.patch, &v.rc} {
		if m[i+1] == "" {
			continue
		}
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return version{}, false
		}
		*dst = n
	}
	return v, true
}

func (v version) compare(o version) int {
	return slices.Compare([]int{v.major, v.minor, v.patch, v.rc}, []int{o.major, o.minor, o.patch, o.rc})
}

func (v version) sameLine(o version) bool { return v.major == o.major && v.minor == o.minor }

// fixFor reports whether v is affected and the release that fixes it.
func fixFor(a Advisory, v version) (string, bool) {
	if in, ok := parseVersion(a.Introduced); !ok || v.compare(in) < 0 {
		return "", false
	}
	next, nextV := "", version{}
	for _, s := range a.Fixed {
		f, ok := parseVersion(s)
		if !ok {
			continue
		}
		if v.sameLine(f) {
			return s, v.compare(f) < 0
		}
		if v.compare(f) < 0 && (next == "" || f.compare(nextV) < 0) {
			next, nextV = s, f
		}
	}
	return next, next != ""
}

// Assess judges one runc version. Distribution builds that may carry backported
// fixes are Unknown rather than affected.
func (t Table) Assess(in Input) Result {
	v, ok := parseVersion(in.Version)
	if !ok {
		return Result{Status: StatusUnknown, Reason: fmt.Sprintf("version %q is not a recognised format", in.Version)}
	}
	newest, _ := parseVersion(t.NewestLine + ".0")
	if v.major > newest.major || (v.major == newest.major && v.minor > newest.minor) {
		return Result{Status: StatusUnknown, Reason: fmt.Sprintf("%s is newer than the advisory data of %s", in.Version, t.CheckedOn)}
	}
	res := Result{Status: StatusNoneSeen}
	var target version
	for _, a := range t.Advisories {
		if len(a.Engines) > 0 && !slices.Contains(a.Engines, in.Engine) {
			continue
		}
		fix, affected := fixFor(a, v)
		if !affected {
			continue
		}
		res.Matched = append(res.Matched, a)
		if f, ok := parseVersion(fix); ok && (res.Target == "" || f.compare(target) > 0) {
			res.Target, target = fix, f
		}
	}
	if len(res.Matched) == 0 {
		return res
	}
	res.Status = StatusAffected
	res.Command = t.command(in.OS, v.suffix != "")
	switch {
	case v.suffix != "":
		res.Status, res.Reason = StatusUnknown, "this is a distribution build, which may carry the fixes as backports"
	case containsAny(in.OS, t.BackportingOS):
		res.Status, res.Reason = StatusUnknown, "this operating system backports fixes without changing the version"
	}
	return res
}

func (t Table) command(osName string, distroBuild bool) string {
	for _, c := range t.FixCommands {
		if !containsAny(osName, c.OS) {
			continue
		}
		if distroBuild {
			return c.DistroCommand
		}
		return c.Command
	}
	return ""
}

func containsAny(s string, parts []string) bool {
	s = strings.ToLower(s)
	return slices.ContainsFunc(parts, func(p string) bool { return p != "" && strings.Contains(s, p) })
}
