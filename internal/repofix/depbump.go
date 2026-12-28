package repofix

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Manifests a dependency bump can edit.
const (
	ManifestNPM = "package.json"
	ManifestPip = "requirements.txt"
	ManifestGo  = "go.mod"
)

// DepFinding is one scanner finding. Fixed may list several versions.
type DepFinding struct {
	ID, Package, Version, Fixed, Severity string
}

// DepBump is the smallest manifest change that fixes one direct dependency.
type DepBump struct {
	Ecosystem string     `json:"ecosystem"`
	Package   string     `json:"package"`
	From      string     `json:"from"`
	To        string     `json:"to"`
	Major     bool       `json:"major_change"`
	IDs       []string   `json:"vulnerabilities"`
	Severity  string     `json:"severity"`
	Path      string     `json:"path"`
	Diff      []DiffLine `json:"diff"`
	// Note says what the change does not update, for example a lockfile.
	Note   string `json:"note,omitempty"`
	Before string `json:"-"`
	After  string `json:"-"`
	Digest string `json:"digest"`
}

var (
	depVersionRe = regexp.MustCompile(`^v?\d+(\.\d+)*([-+.][0-9A-Za-z.+-]*)?$`)
	depNameRe    = regexp.MustCompile(`^@?[A-Za-z0-9][A-Za-z0-9._~/-]*$`)
	depNumberRe  = regexp.MustCompile(`^\d+`)
)

var severityRank = map[string]int{"critical": 4, "high": 3, "medium": 2, "low": 1}

func versionParts(v string) (nums []int, pre string) {
	// ref: 1a022a3872f8
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		if v[i] == '-' {
			pre = v[i+1:]
		}
		v = v[:i]
	}
	for _, s := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(depNumberRe.FindString(s))
		nums = append(nums, n)
	}
	return nums, pre
}

// compareVersions orders dotted versions; a pre-release sorts before its release.
func compareVersions(a, b string) int {
	an, ap := versionParts(a)
	bn, bp := versionParts(b)
	for i := range max(len(an), len(bn)) {
		var x, y int
		if i < len(an) {
			x = an[i]
		}
		if i < len(bn) {
			y = bn[i]
		}
		if x != y {
			return cmp.Compare(x, y)
		}
	}
	switch {
	case ap == bp:
		return 0
	case ap == "":
		return 1
	case bp == "":
		return -1
	}
	return strings.Compare(ap, bp)
}

func major(v string) int {
	n, _ := versionParts(v)
	return n[0]
}

// chooseFix picks the lowest fixed version above current, within its major if
// one exists there.
func chooseFix(current, fixed string) (string, bool) {
	var above, same []string
	for _, f := range strings.Split(fixed, ",") {
		f = strings.TrimSpace(f)
		if !depVersionRe.MatchString(f) || compareVersions(f, current) <= 0 {
			continue
		}
		above = append(above, f)
		if major(f) == major(current) {
			same = append(same, f)
		}
	}
	if len(same) > 0 {
		above = same
	}
	if len(above) == 0 {
		return "", false
	}
	return slices.MinFunc(above, compareVersions), true
}

func bumpNPM(text, name, to string) (string, string, bool) {
	var pkg map[string]json.RawMessage
	if json.Unmarshal([]byte(text), &pkg) != nil {
		return "", "", false
	}
	for _, section := range []string{"dependencies", "devDependencies", "optionalDependencies"} {
		var deps map[string]string
		if json.Unmarshal(pkg[section], &deps) != nil {
			continue
		}
		spec, ok := deps[name]
		if !ok {
			continue
		}
		prefix := ""
		if spec != "" && (spec[0] == '^' || spec[0] == '~') {
			prefix = spec[:1]
		}
		// Ranges, tags and URLs are left to a person.
		if !depVersionRe.MatchString(spec[len(prefix):]) {
			return "", "", false
		}
		after, ok := setJSONString(text, section, name, prefix+strings.TrimPrefix(to, "v"))
		return after, spec[len(prefix):], ok
	}
	return "", "", false
}

func pipName(s string) string {
	return strings.ToLower(strings.NewReplacer("_", "-", ".", "-").Replace(s))
}

var pipLineRe = regexp.MustCompile(`^(\s*)([A-Za-z0-9][A-Za-z0-9._-]*)(\[[^\]]*\])?(\s*(?:==|>=|~=)\s*)([0-9][0-9A-Za-z.+!-]*)(\s*(?:[;#].*)?)$`)

func bumpPip(text, name, to string) (string, string, bool) {
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		body := strings.TrimRight(line, "\r\n")
		m := pipLineRe.FindStringSubmatch(body)
		// Hash pinned lines would need new hashes.
		if m == nil || pipName(m[2]) != pipName(name) || strings.Contains(body, "--hash") {
			continue
		}
		lines[i] = m[1] + m[2] + m[3] + m[4] + strings.TrimPrefix(to, "v") + m[6] + line[len(body):]
		return strings.Join(lines, ""), m[5], true
	}
	return "", "", false
}

var goRequireRe = regexp.MustCompile(`^(\s*(?:require\s+)?)(\S+)(\s+)(v\d[0-9A-Za-z.+-]*)(\s*(?://.*)?)$`)

func bumpGo(text, name, to string) (string, string, bool) {
	to = "v" + strings.TrimPrefix(to, "v")
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		body := strings.TrimRight(line, "\r\n")
		m := goRequireRe.FindStringSubmatch(body)
		if m == nil || m[2] != name || strings.Contains(m[5], "// indirect") {
			continue
		}
		// A new major version is a new module path, which needs code changes.
		if major(to) != major(m[4]) && major(to) >= 2 {
			return "", "", false
		}
		lines[i] = m[1] + m[2] + m[3] + to + m[5] + line[len(body):]
		return strings.Join(lines, ""), m[4], true
	}
	return "", "", false
}

var depBumpers = []struct {
	file, ecosystem, note string
	bump                  func(text, name, to string) (after, from string, ok bool)
}{
	{ManifestNPM, "npm", "The lockfile is not updated. Run your package manager's install and commit the lockfile, or a frozen install will fail.", bumpNPM},
	{ManifestPip, "pip", "", bumpPip},
	{ManifestGo, "go", "go.sum is not updated. Run go mod tidy and commit it, or the build will fail.", bumpGo},
}

// PlanDepBumps returns one bump per vulnerable direct dependency found in files,
// keyed by manifest name. src and dir say where the files came from.
func PlanDepBumps(src Source, dir string, files map[string]string, findings []DepFinding) []DepBump {
	byPackage := map[string][]DepFinding{}
	names := []string{}
	for _, f := range findings {
		if !depNameRe.MatchString(f.Package) || f.Fixed == "" {
			continue
		}
		if _, ok := byPackage[f.Package]; !ok {
			names = append(names, f.Package)
		}
		byPackage[f.Package] = append(byPackage[f.Package], f)
	}
	slices.Sort(names)
	out := []DepBump{}
	for _, name := range names {
		for _, b := range depBumpers {
			text, ok := files[b.file]
			if !ok {
				continue
			}
			// The highest of the per advisory fixes clears all of them.
			to := ""
			bump := DepBump{Ecosystem: b.ecosystem, Package: name, Path: strings.TrimPrefix(dir+"/"+b.file, "/"), Note: b.note}
			for _, f := range byPackage[name] {
				v, ok := chooseFix(f.Version, f.Fixed)
				if !ok {
					continue
				}
				if to == "" || compareVersions(v, to) > 0 {
					to = v
				}
				bump.IDs = append(bump.IDs, f.ID)
				if severityRank[f.Severity] >= severityRank[bump.Severity] {
					bump.Severity = f.Severity
				}
			}
			if to == "" {
				continue
			}
			after, from, ok := b.bump(text, name, to)
			if !ok || after == text || compareVersions(to, from) <= 0 {
				continue
			}
			bump.From, bump.To, bump.Before, bump.After = from, strings.TrimPrefix(to, "v"), text, after
			bump.Major = major(to) != major(from)
			bump.Diff = diffLines(text, after)
			h := sha256.New()
			for _, s := range []string{src.Instance, src.Repo, src.Base, bump.Path, text, after} {
				_, _ = fmt.Fprintf(h, "%d:%s", len(s), s)
			}
			bump.Digest = hex.EncodeToString(h.Sum(nil))
			out = append(out, bump)
			break
		}
	}
	return out
}
