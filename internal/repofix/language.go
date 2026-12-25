package repofix

import (
	"fmt"
	"hash"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/langeol"
)

// Why a pinned version is shown but not written.
const (
	KeptDigest        = "digest_pin"
	KeptBuildArgument = "build_argument"
	KeptSuffix        = "old_suffix"
	KeptNeverEdited   = "never_edited"
	KeptCopyFrom      = "copy_from"
	KeptUnclear       = "unclear_version"
	KeptRange         = "range_rejects"
	KeptGemfile       = "gemfile_ruby"
)

// VersionMove is one move of a language to a newer release line.
type VersionMove struct {
	Product, To string
	// Old reports whether a release line should be moved.
	Old func(cycle string) bool
	// Codename is the Debian codename of To, for tags that use one.
	Codename string
}

// FileChange is one file of a version change. Clients get Diff only.
type FileChange struct {
	Path   string     `json:"path"`
	Diff   []DiffLine `json:"diff"`
	Before string     `json:"-"`
	After  string     `json:"-"`
}

// Kept is a place that pins an old version and is left for the user.
type Kept struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// VersionChange is the exact set of files one move writes.
type VersionChange struct {
	Files []FileChange
	Kept  []Kept
}

// tagSuffixes are the variants published for every current release line of an image.
var tagSuffixes = map[string][]string{
	langeol.Node:   {"", "-alpine", "-slim", "-bookworm", "-bookworm-slim"},
	langeol.Python: {"", "-alpine", "-slim", "-bookworm", "-slim-bookworm"},
	langeol.Ruby:   {"", "-alpine", "-slim", "-bookworm", "-slim-bookworm"},
	langeol.PHP:    {"", "-cli", "-fpm", "-apache", "-alpine", "-cli-alpine", "-fpm-alpine", "-bookworm", "-cli-bookworm", "-fpm-bookworm", "-apache-bookworm"},
	langeol.Go:     {"", "-alpine", "-bookworm"},
	langeol.Java:   {"", "-jdk", "-jre", "-jdk-alpine", "-jre-alpine", "-jdk-noble", "-jre-noble"},
	langeol.DotNet: {"", "-alpine"},
	langeol.Debian: {"", "-slim"},
	langeol.Alpine: {""},
}

// NextImageRef returns ref on the new release line, or why it cannot be rewritten.
// An empty result with no reason means ref needs no change.
func NextImageRef(ref string, m VersionMove) (next, kept string) {
	// ref: 35255d10a6f7
	if strings.Contains(ref, "$") {
		// An image given wholly by a variable could be anything.
		if strings.HasPrefix(ref, "$") {
			return "", KeptBuildArgument
		}
		if r, ok := langeol.ParseRef(strings.SplitN(ref, "$", 2)[0]); ok && r.Product == m.Product {
			return "", KeptBuildArgument
		}
		return "", ""
	}
	r, ok := langeol.ParseRef(ref)
	if !ok {
		return "", ""
	}
	// A base system named only by the suffix of a language image is not moved alone.
	if r.Product != m.Product {
		for _, f := range langeol.FromImageRef(ref, "") {
			if f.Product == m.Product && m.Old(f.Cycle) {
				return "", KeptSuffix
			}
		}
		return "", ""
	}
	cycle, codenamed := "", false
	for _, f := range langeol.FromImageRef(ref, "") {
		if f.Product == m.Product {
			cycle = f.Cycle
		}
	}
	if m.Product == langeol.Debian && r.Version == "" {
		codenamed = cycle != ""
	}
	if cycle == "" || !m.Old(cycle) {
		return "", ""
	}
	if r.Digest != "" {
		return "", KeptDigest
	}
	if r.Name == "openjdk" || (!codenamed && !slices.Contains(tagSuffixes[m.Product], r.Suffix)) {
		return "", KeptSuffix
	}
	if codenamed {
		_, suffix, _ := strings.Cut(r.Tag, "-")
		if m.Codename == "" || (suffix != "" && suffix != "slim") {
			return "", KeptSuffix
		}
		if suffix != "" {
			suffix = "-" + suffix
		}
		return r.Name + ":" + m.Codename + suffix, ""
	}
	to := m.To
	if m.Product == langeol.DotNet && !strings.Contains(to, ".") {
		to += ".0"
	}
	return r.Name + ":" + to + r.Suffix, ""
}

var fromRefRe = regexp.MustCompile(`(?mi)^([ \t]*FROM[ \t]+(?:--platform=\S+[ \t]+)?)(\S+)`)

func moveDockerfile(text string, m VersionMove) (after string, kept []string) {
	after = fromRefRe.ReplaceAllStringFunc(text, func(line string) string {
		g := fromRefRe.FindStringSubmatch(line)
		next, why := NextImageRef(g[2], m)
		if why != "" && !slices.Contains(kept, why) {
			kept = append(kept, why)
		}
		if next == "" {
			return line
		}
		return g[1] + next
	})
	for _, g := range copyFromRe.FindAllStringSubmatch(text, -1) {
		// A stage name is not an image, so it parses as nothing.
		if next, why := NextImageRef(g[1], m); (next != "" || why != "") && !slices.Contains(kept, KeptCopyFrom) {
			kept = append(kept, KeptCopyFrom)
		}
	}
	return after, kept
}

var copyFromRe = regexp.MustCompile(`(?mi)^[ \t]*COPY[ \t]+(?:--\S+[ \t]+)*?--from=([^\s$]+)`)

var versionLineRe = regexp.MustCompile(`^(v|python-)?\d+(?:\.\d+){0,2}(\r?\n?)$`)

// moveFile rewrites one version file, or says why a place in it is left alone.
func moveFile(name, text string, m VersionMove) (after, kept string) {
	switch path.Base(name) {
	case packageJSON:
		pkg, parsed := parsePackage(text)
		value := strings.TrimSpace(pkg.Engines["node"])
		if !parsed || m.Product != langeol.Node || value == "" {
			return text, ""
		}
		if major, pinned := langeol.EnginesMajor(value); pinned {
			if !m.Old(major) {
				return text, ""
			}
			if next, done := setJSONString(text, "engines", "node", m.To+".x"); done {
				return next, ""
			}
			return text, KeptUnclear
		}
		if !rangeAllows(value, m.To) {
			return text, KeptRange
		}
		return text, ""
	case ".nvmrc", ".python-version", "runtime.txt":
		g := versionLineRe.FindStringSubmatch(text)
		if g == nil {
			line := strings.TrimSpace(text)
			if path.Base(name) == ".nvmrc" && m.Product == langeol.Node && line != "" && !slices.Contains(nvmAliases, line) {
				return text, KeptUnclear
			}
			return text, ""
		}
		if pins(name, text, m) {
			return g[1] + m.To + g[2], ""
		}
		return text, ""
	}
	if pins(name, text, m) {
		return text, KeptNeverEdited
	}
	return text, ""
}

// pins reports whether a version file selects an old line of the product being moved.
func pins(name, text string, m VersionMove) bool {
	return slices.ContainsFunc(langeol.FromFile(name, text), func(f langeol.Finding) bool {
		return f.Product == m.Product && m.Old(f.Cycle)
	})
}

// nvmAliases always resolve to a current release.
var nvmAliases = []string{"node", "stable", "latest", "lts/*", "current"}

var comparatorRe = regexp.MustCompile(`^(>=|<=|>|<|\^|~|=)?v?(\d+)((?:\.(?:\d+|x|\*))*)(?:-\S+)?$`)

// rangeAllows reports whether an engines range admits some release of a major.
// Anything it cannot read counts as not admitting it, so it is shown.
func rangeAllows(value, major string) bool {
	for _, alt := range strings.Split(value, "||") {
		if alternativeAllows(strings.TrimSpace(alt), major) {
			return true
		}
	}
	return false
}

func alternativeAllows(alt, major string) bool {
	if alt == "" || alt == "*" || alt == "x" {
		return true
	}
	if lo, hi, ok := strings.Cut(alt, " - "); ok {
		return alternativeAllows(">="+strings.TrimSpace(lo), major) && alternativeAllows("<="+strings.TrimSpace(hi), major)
	}
	for _, c := range strings.Fields(spacedOperatorRe.ReplaceAllString(alt, "$1")) {
		g := comparatorRe.FindStringSubmatch(c)
		if g == nil {
			return false
		}
		cmp := langeol.Compare(major, g[2])
		ok := cmp == 0
		switch g[1] {
		case ">=", ">":
			ok = cmp >= 0
		case "<=":
			ok = cmp <= 0
		case "<":
			// "<18" excludes 18, "<18.5" does not.
			ok = cmp < 0 || (cmp == 0 && strings.ContainsAny(g[3], "123456789"))
		}
		if !ok {
			return false
		}
	}
	return true
}

var spacedOperatorRe = regexp.MustCompile(`(>=|<=|>|<|\^|~|=)\s+`)

var (
	gemRubyRe = regexp.MustCompile(`(?m)^[ \t]*ruby[ \t(]+((?:["'][^"'\n]+["'][ \t]*,?[ \t]*)+)`)
	gemSpecRe = regexp.MustCompile(`["']\s*(~>|>=|<=|>|<|=)?\s*(\d+(?:\.\d+)*)[^"']*["']`)
)

// gemfileRejects reports whether the Gemfile's ruby line does not admit the new line.
func gemfileRejects(text, to string) bool {
	line := gemRubyRe.FindStringSubmatch(text)
	if line == nil {
		return false
	}
	short := func(v string, n int) string {
		parts := strings.Split(v, ".")
		return strings.Join(parts[:min(n, len(parts))], ".")
	}
	for _, g := range gemSpecRe.FindAllStringSubmatch(line[1], -1) {
		cmp := langeol.Compare(to, short(g[2], 2))
		ok := cmp == 0
		switch g[1] {
		case ">=", ">":
			ok = cmp >= 0
		case "<=":
			ok = cmp <= 0
		case "<":
			ok = cmp < 0
		case "~>":
			// "~> 3.1" admits later 3.x, "~> 3.1.0" only 3.1.
			if strings.Count(g[2], ".") < 2 {
				ok = cmp >= 0 && short(to, 1) == short(g[2], 1)
			}
		}
		if !ok {
			return true
		}
	}
	return false
}

// dockerfilePath is the Dockerfile this source builds from, or "" when it builds without one.
func dockerfilePath(src Source) string {
	if src.BuildType != buildDockerfile && src.BuildType != "" {
		return ""
	}
	if p := strings.TrimPrefix(path.Join("/", src.BuildPath), "/"); p != "" {
		return p
	}
	return inBase(src, dockerfileName)
}

// VersionFiles lists the files that can pin a version of what this source builds.
func VersionFiles(src Source) []string {
	var names []string
	if p := dockerfilePath(src); p != "" {
		names = append(names, p)
	}
	for _, n := range langeol.RepoFiles {
		names = append(names, inBase(src, n))
	}
	return names
}

// ReadFiles is every file detection or a change may read.
func ReadFiles(src Source) []string { return append(VersionFiles(src), inBase(src, gemfileName)) }

// FileFindings reads the versions one file of VersionFiles pins.
func FileFindings(src Source, name, text string) []langeol.Finding {
	kind := name
	if name == dockerfilePath(src) {
		kind = dockerfileName
	}
	found := langeol.FromFile(kind, text)
	for j := range found {
		found[j].Where = name
	}
	return found
}

// PlanVersionChange edits the Dockerfile and version files that pin an old line of one product.
func PlanVersionChange(src Source, m VersionMove, read Reader) (VersionChange, error) {
	out := VersionChange{Files: []FileChange{}, Kept: []Kept{}}
	for _, name := range VersionFiles(src) {
		before, ok, err := read(name)
		if err != nil {
			return VersionChange{}, fmt.Errorf("repofix: read %s: %w", name, err)
		}
		if !ok {
			continue
		}
		var after string
		var kept []string
		if name == dockerfilePath(src) {
			after, kept = moveDockerfile(before, m)
		} else {
			var why string
			if after, why = moveFile(name, before, m); why != "" {
				kept = []string{why}
			}
		}
		for _, why := range kept {
			out.Kept = append(out.Kept, Kept{Path: name, Reason: why})
		}
		if after != before {
			out.Files = append(out.Files, FileChange{Path: name, Before: before, After: after, Diff: diffLines(before, after)})
		}
	}
	if m.Product == langeol.Ruby {
		name := inBase(src, gemfileName)
		text, ok, err := read(name)
		if err != nil {
			return VersionChange{}, fmt.Errorf("repofix: read %s: %w", name, err)
		}
		if ok && gemfileRejects(text, m.To) {
			out.Kept = append(out.Kept, Kept{Path: name, Reason: KeptGemfile})
		}
	}
	return out, nil
}

const gemfileName = "Gemfile"

// Seal hashes the target and every file text into h, so a review of one change
// never approves another. Pass a keyed hash: file text can hold private values.
func (c VersionChange) Seal(h hash.Hash, src Source, m VersionMove) []byte {
	parts := []string{src.Instance, src.Repo, src.Base, m.Product, m.To}
	for _, f := range c.Files {
		parts = append(parts, f.Path, f.Before, f.After)
	}
	for _, s := range parts {
		_, _ = fmt.Fprintf(h, "%d:%s", len(s), s)
	}
	return h.Sum(nil)
}
