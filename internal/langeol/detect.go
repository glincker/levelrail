package langeol

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Where a version was read, in the order it is trusted.
const (
	SourceImageEnv    = "image_env"
	SourceBuildRecord = "build_record"
	SourceImageRef    = "image_ref"
	SourceRepository  = "repository"
)

// Finding is one version an app uses. An empty Cycle means the line could not be told.
type Finding struct {
	Product string
	Cycle   string
	Version string
	Source  string
	// Where is the variable, image reference or file the version came from.
	Where string
}

var envProducts = map[string]string{
	"NODE_VERSION": Node, "PYTHON_VERSION": Python, "RUBY_VERSION": Ruby, "PHP_VERSION": PHP,
	"GOLANG_VERSION": Go, "JAVA_VERSION": Java, "DOTNET_VERSION": DotNet, "ASPNET_VERSION": DotNet,
}

var numbersRe = regexp.MustCompile(`\d+`)

// CycleOf reduces a full version to the release line the table uses.
func CycleOf(product, version string) string {
	// ref: 62099b931e8a
	n := numbersRe.FindAllString(version, 3)
	if len(n) == 0 {
		return ""
	}
	minor := func() string {
		if len(n) < 2 {
			return ""
		}
		return n[0] + "." + n[1]
	}
	switch product {
	case Node:
		return n[0]
	case Java:
		// Java 8 and older call themselves 1.x.
		if n[0] == "1" && len(n) > 1 {
			return n[1]
		}
		return n[0]
	case DotNet:
		if len(n) > 1 && (n[0] == "1" || n[0] == "2" || n[0] == "3") {
			return minor()
		}
		return n[0]
	case Debian:
		return n[0]
	}
	return minor()
}

// FromEnv reads the version variables official language images set.
func FromEnv(env []string) []Finding {
	var out []Finding
	for _, kv := range env {
		name, value, ok := strings.Cut(kv, "=")
		product := envProducts[name]
		if !ok || product == "" {
			continue
		}
		if cycle := CycleOf(product, value); cycle != "" {
			out = append(out, Finding{Product: product, Cycle: cycle, Version: value, Source: SourceImageEnv, Where: name})
		}
	}
	return out
}

// Ref is a parsed official language or base image reference.
type Ref struct {
	Product string
	// Name is the repository as written, Tag the part after the colon.
	Name, Tag, Digest string
	// Version and Suffix split the tag, as in "16.1" and "-alpine".
	Version, Suffix string
}

var officialImages = map[string]string{
	"node": Node, "python": Python, "ruby": Ruby, "php": PHP, "golang": Go,
	"eclipse-temurin": Java, "openjdk": Java, "debian": Debian, "alpine": Alpine,
}

var (
	tagVersionRe = regexp.MustCompile(`^(\d+(?:\.\d+){0,2})((?:-.*)?)$`)
	alpineTagRe  = regexp.MustCompile(`(?:^|-)alpine(\d+\.\d+)(?:-|$)`)
)

// ParseRef reads an image reference of an official language or base image.
func ParseRef(ref string) (Ref, bool) {
	name, digest, _ := strings.Cut(strings.TrimSpace(ref), "@")
	tag := ""
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		name, tag = name[:i], name[i+1:]
	}
	short := strings.TrimPrefix(strings.TrimPrefix(name, "docker.io/"), "library/")
	product := officialImages[short]
	if rest, ok := strings.CutPrefix(name, "mcr.microsoft.com/dotnet/"); ok && slices.Contains([]string{"sdk", "aspnet", "runtime"}, rest) {
		product = DotNet
	}
	if product == "" {
		return Ref{}, false
	}
	out := Ref{Product: product, Name: name, Tag: tag, Digest: digest}
	if m := tagVersionRe.FindStringSubmatch(tag); m != nil {
		out.Version, out.Suffix = m[1], m[2]
	}
	return out, true
}

// codenameCycle returns the Debian release a tag names, or "".
func codenameCycle(tag string) string {
	p, _ := Shipped().Product(Debian)
	for _, part := range strings.Split(tag, "-") {
		for _, c := range p.Cycles {
			if part == c.Codename {
				return c.Cycle
			}
		}
	}
	return ""
}

// FromImageRef reads the language and the base system an image tag names.
func FromImageRef(ref, source string) []Finding {
	r, ok := ParseRef(ref)
	if !ok {
		return nil
	}
	var out []Finding
	add := func(product, cycle, version string) {
		if cycle != "" {
			out = append(out, Finding{Product: product, Cycle: cycle, Version: version, Source: source, Where: ref})
		}
	}
	if r.Product != Debian && r.Product != Alpine && r.Version != "" {
		add(r.Product, CycleOf(r.Product, r.Version), r.Version)
	}
	switch {
	case r.Product == Alpine:
		add(Alpine, CycleOf(Alpine, r.Version), r.Version)
	case alpineTagRe.MatchString(r.Tag):
		v := alpineTagRe.FindStringSubmatch(r.Tag)[1]
		add(Alpine, v, v)
	case r.Product == Debian && r.Version != "":
		add(Debian, CycleOf(Debian, r.Version), r.Version)
	default:
		add(Debian, codenameCycle(r.Tag), codenameCycle(r.Tag))
	}
	return out
}

var fromLineRe = regexp.MustCompile(`(?mi)^[ \t]*FROM[ \t]+(?:--platform=\S+[ \t]+)?(\S+)`)

// DockerfileRefs returns the image reference of every FROM line.
func DockerfileRefs(text string) []string {
	var out []string
	for _, m := range fromLineRe.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// pinRe accepts an engines value that selects one major, never an open range.
var pinRe = regexp.MustCompile(`^[\^~=]?v?(\d+)(?:\.(?:\d+|x|\*)){0,2}$`)

// EnginesMajor returns the one Node major an engines value selects.
func EnginesMajor(value string) (string, bool) {
	m := pinRe.FindStringSubmatch(strings.TrimSpace(value))
	if m == nil {
		return "", false
	}
	return m[1], true
}

var (
	nvmrcRe   = regexp.MustCompile(`^v?(\d+(?:\.\d+){0,2})$`)
	verFileRe = regexp.MustCompile(`^(?:python-|ruby-)?(\d+\.\d+(?:\.\d+)?)$`)
	goModRe   = regexp.MustCompile(`(?m)^(?:go|toolchain go)[ \t]*(\d+\.\d+(?:\.\d+)?)`)
)

// RepoFiles are the file names FromFile understands, besides the Dockerfile.
var RepoFiles = []string{"package.json", ".nvmrc", ".python-version", "runtime.txt", ".ruby-version", "go.mod"}

// FromFile reads the versions one repository file pins. A range or alias is not a version.
func FromFile(name, text string) []Finding {
	var out []Finding
	add := func(product, version string) {
		if cycle := CycleOf(product, version); cycle != "" {
			out = append(out, Finding{Product: product, Cycle: cycle, Version: version, Source: SourceRepository, Where: name})
		}
	}
	line := strings.TrimSpace(text)
	switch base := path.Base(name); {
	case base == "Dockerfile" || strings.HasSuffix(base, ".Dockerfile") || strings.HasPrefix(base, "Dockerfile."):
		for _, ref := range DockerfileRefs(text) {
			for _, f := range FromImageRef(ref, SourceRepository) {
				f.Where = name
				out = append(out, f)
			}
		}
	case base == "package.json":
		var p struct {
			Engines map[string]string `json:"engines"`
		}
		if json.Unmarshal([]byte(text), &p) == nil {
			if major, ok := EnginesMajor(p.Engines["node"]); ok {
				add(Node, major)
			}
		}
	case base == ".nvmrc":
		if m := nvmrcRe.FindStringSubmatch(line); m != nil {
			add(Node, m[1])
		}
	case base == ".python-version" || base == "runtime.txt":
		if m := verFileRe.FindStringSubmatch(line); m != nil && !strings.HasPrefix(line, "ruby-") {
			add(Python, m[1])
		}
	case base == ".ruby-version":
		if m := verFileRe.FindStringSubmatch(line); m != nil && !strings.HasPrefix(line, "python-") {
			add(Ruby, m[1])
		}
	case base == "go.mod":
		// The toolchain line wins over the language minimum.
		if m := goModRe.FindAllStringSubmatch(text, -1); m != nil {
			add(Go, m[len(m)-1][1])
		}
	}
	return out
}

// Merge keeps, per product, the findings of the first group that has it, and of
// those the oldest line. go.mod only counts when nothing else names a Go version.
func Merge(groups ...[]Finding) []Finding {
	chosen := map[string]Finding{}
	var order []string
	for _, g := range groups {
		fresh := map[string]Finding{}
		for _, f := range g {
			if _, ok := chosen[f.Product]; ok {
				continue
			}
			have, ok := fresh[f.Product]
			switch {
			case !ok:
				fresh[f.Product] = f
				order = append(order, f.Product)
			case have.Where == "go.mod" && f.Where != "go.mod":
				fresh[f.Product] = f
			case f.Where != "go.mod" && Compare(f.Cycle, have.Cycle) < 0:
				fresh[f.Product] = f
			}
		}
		for k, v := range fresh {
			chosen[k] = v
		}
	}
	out := make([]Finding, 0, len(order))
	for _, p := range order {
		out = append(out, chosen[p])
	}
	return out
}
