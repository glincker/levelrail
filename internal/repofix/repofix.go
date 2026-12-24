// Package repofix turns a failed build with a known cause into one exact file
// change, from fixed rules. Build log text only selects a rule: it is never
// copied into a file, a commit or a pull request.
package repofix

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/frameworks"
)

// Codes name the supported causes. They are stable for clients.
const (
	CodeNodeVersion = "node_version"
	CodeStartScript = "start_script"
	CodeDockerfile  = "dockerfile"
)

const (
	buildRailpack   = "railpack"
	buildDockerfile = "dockerfile"
	packageJSON     = "package.json"
	dockerfileName  = "Dockerfile"
)

// Source is the app's build configuration, with paths relative to the repository root.
type Source struct {
	BuildType string
	BuildPath string
	BaseDir   string
	// Instance, Repo and Base name where the change goes. They are part of the
	// digest, so a review of one repository never approves a write to another.
	Instance string
	Repo     string
	Base     string
}

// Evidence is what the failure output says, reduced to values no log text can ride on.
type Evidence struct {
	NodeMajor    int
	MissingStart bool
	NoBuildPlan  bool
}

// Reader returns one repository file. A missing file is false with no error.
type Reader func(path string) (string, bool, error)

// DiffLine is one line of the preview. Op is " ", "+" or "-".
type DiffLine struct {
	Op   string `json:"op"`
	Text string `json:"text"`
	Line int    `json:"line"`
}

// Fix is one file change. Before and After stay on the server; clients get Diff.
type Fix struct {
	Code    string     `json:"code"`
	Path    string     `json:"path"`
	NewFile bool       `json:"new_file"`
	Diff    []DiffLine `json:"diff"`
	// Digest identifies this exact change and its target, so only a reviewed one is written.
	Digest string `json:"digest"`
	// SwitchBuildType is the build method to select once the change is merged.
	SwitchBuildType string `json:"switch_build_type,omitempty"`
	// ChangedSinceDeploy is true when the file is no longer what the failed deploy built.
	ChangedSinceDeploy bool   `json:"changed_since_deploy"`
	Title              string `json:"title"`
	Before             string `json:"-"`
	After              string `json:"-"`
}

var noBuildPlanRe = regexp.MustCompile(`(?i)could(?:n't| not) determine how to build|failed to generate build plan|no provider (?:found|matched|detected)`)

// EvidenceFrom reads the failure signals and the causes found in them.
func EvidenceFrom(in diagnose.Input, causes []diagnose.Cause) Evidence {
	var ev Evidence
	for _, c := range causes {
		switch c.Code {
		case diagnose.CauseMissingStartCommand:
			ev.MissingStart = true
		case diagnose.CauseNodeVersion:
			ev.NodeMajor, _ = diagnose.NodeMajorRequired(in)
		}
	}
	if in.Attempt != nil && noBuildPlanRe.MatchString(in.Attempt.Error) {
		ev.NoBuildPlan = true
	}
	ev.NoBuildPlan = ev.NoBuildPlan || slices.ContainsFunc(in.RecentLogLines, noBuildPlanRe.MatchString)
	return ev
}

// Any reports whether some rule could apply, so callers can skip reading the repository.
func (e Evidence) Any() bool { return e.NodeMajor > 0 || e.MissingStart || e.NoBuildPlan }

// Plan returns the file changes that answer the evidence, at most one per cause.
func Plan(src Source, ev Evidence, read Reader) ([]Fix, error) {
	var fixes []Fix
	rules := []struct {
		on  bool
		run func(Source, Evidence, Reader) (*Fix, error)
	}{
		{ev.NodeMajor > 0, planNodeVersion},
		{ev.MissingStart, planStartScript},
		{ev.NoBuildPlan && src.BuildType == buildRailpack, planDockerfile},
	}
	for _, r := range rules {
		if !r.on {
			continue
		}
		f, err := r.run(src, ev, read)
		if err != nil {
			return nil, fmt.Errorf("repofix: %w", err)
		}
		if f != nil {
			f.finish(src)
			fixes = append(fixes, *f)
		}
	}
	return fixes, nil
}

func (f *Fix) finish(src Source) {
	f.Diff = diffLines(f.Before, f.After)
	h := sha256.New()
	for _, s := range []string{src.Instance, src.Repo, src.Base, f.Code, f.Path, f.SwitchBuildType, f.Before, f.After} {
		_, _ = fmt.Fprintf(h, "%d:%s", len(s), s)
	}
	f.Digest = hex.EncodeToString(h.Sum(nil))
}

// inBase joins a file name to the build's base directory.
func inBase(src Source, name string) string {
	return strings.TrimPrefix(path.Join("/", src.BaseDir, name), "/")
}

func planNodeVersion(src Source, ev Evidence, read Reader) (*Fix, error) {
	title := fmt.Sprintf("Build with Node %d", ev.NodeMajor)
	if src.BuildType == buildDockerfile {
		p := strings.TrimPrefix(path.Join("/", src.BuildPath), "/")
		if p == "" {
			p = inBase(src, dockerfileName)
		}
		before, ok, err := read(p)
		if err != nil || !ok {
			return nil, err
		}
		after := setNodeImage(before, ev.NodeMajor)
		if after == before {
			return nil, nil
		}
		return &Fix{Code: CodeNodeVersion, Path: p, Title: title, Before: before, After: after}, nil
	}
	if src.BuildType != buildRailpack {
		return nil, nil
	}
	p := inBase(src, packageJSON)
	before, ok, err := read(p)
	if err != nil || !ok {
		return nil, err
	}
	pkg, ok := parsePackage(before)
	if !ok || pinsMajor(pkg.Engines["node"], ev.NodeMajor) {
		return nil, nil
	}
	after, ok := setJSONString(before, "engines", "node", fmt.Sprintf("%d.x", ev.NodeMajor))
	if !ok {
		return nil, nil
	}
	return &Fix{Code: CodeNodeVersion, Path: p, Title: title, Before: before, After: after}, nil
}

var firstNumberRe = regexp.MustCompile(`\d+`)

// pinsMajor reports whether an engines value already selects this major.
func pinsMajor(rng string, major int) bool {
	return !strings.ContainsAny(rng, "<|") && firstNumberRe.FindString(rng) == fmt.Sprint(major)
}

// Only tags published for every current major are rewritten. A digest pin or an
// old distribution suffix is left for the user.
var nodeFromRe = regexp.MustCompile(`(?mi)^([ \t]*FROM[ \t]+(?:--platform=\S+[ \t]+)?(?:docker\.io/)?(?:library/)?node:)\d+(?:\.\d+){0,2}((?:-(?:alpine|slim|bookworm|bookworm-slim))?(?:[ \t][^\r\n]*)?\r?)$`)

func setNodeImage(dockerfile string, major int) string {
	return nodeFromRe.ReplaceAllString(dockerfile, fmt.Sprintf("${1}%d${2}", major))
}

func planStartScript(src Source, _ Evidence, read Reader) (*Fix, error) {
	p := inBase(src, packageJSON)
	before, ok, err := read(p)
	if err != nil || !ok {
		return nil, err
	}
	pkg, ok := parsePackage(before)
	if !ok || pkg.Scripts["start"] != "" {
		return nil, nil
	}
	cmd, err := startCommand(src, pkg, read)
	if err != nil || cmd == "" {
		return nil, err
	}
	after, ok := setJSONString(before, "scripts", "start", cmd)
	if !ok {
		return nil, nil
	}
	return &Fix{Code: CodeStartScript, Path: p, Title: "Add a start script", Before: before, After: after}, nil
}

// frameworkStarts are the documented production start commands, by dependency.
var frameworkStarts = []struct{ dep, cmd string }{
	{"next", "next start"},
	{"nuxt", "node .output/server/index.mjs"},
	{"@nestjs/core", "node dist/main"},
	{"@remix-run/serve", "remix-serve ./build/server/index.js"},
}

var entryFiles = []string{"server.js", "index.js", "app.js", "main.js", "src/server.js", "src/index.js"}

// safeEntryRe keeps a "main" value from adding shell syntax to a script.
var safeEntryRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./-]*\.(?:js|cjs|mjs)$`)

func startCommand(src Source, pkg packageFile, read Reader) (string, error) {
	for _, s := range []string{"start:prod", "start:production"} {
		if pkg.Scripts[s] != "" {
			return "npm run " + s, nil
		}
	}
	for _, f := range frameworkStarts {
		if pkg.Dependencies[f.dep] != "" {
			return f.cmd, nil
		}
	}
	candidates := entryFiles
	if m := strings.TrimPrefix(pkg.Main, "./"); safeEntryRe.MatchString(m) && !strings.Contains(m, "..") {
		candidates = append([]string{m}, entryFiles...)
	}
	for _, c := range candidates {
		_, ok, err := read(inBase(src, c))
		if err != nil {
			return "", err
		}
		if ok {
			return "node " + c, nil
		}
	}
	return "", nil
}

func planDockerfile(src Source, _ Evidence, read Reader) (*Fix, error) {
	p := inBase(src, dockerfileName)
	if _, ok, err := read(p); err != nil || ok {
		return nil, err
	}
	var readErr error
	get := func(rel string) (string, bool) {
		text, ok, err := read(inBase(src, rel))
		if err != nil && readErr == nil {
			readErr = err
		}
		return text, ok && err == nil
	}
	m, ok := frameworks.Detect(get)
	if readErr != nil {
		return nil, readErr
	}
	// The Next.js image needs the standalone output, which is a second file to change.
	if !ok || m.Preset.ID == "nextjs" {
		return nil, nil
	}
	text, ok := frameworks.DockerfileTemplate(m.Preset.ID)
	if !ok {
		return nil, nil
	}
	return &Fix{
		Code: CodeDockerfile, Path: p, NewFile: true, After: text, SwitchBuildType: buildDockerfile,
		Title: "Add a Dockerfile for " + m.Preset.Name,
	}, nil
}
