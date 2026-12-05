package repolayout

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/kit/pathfilter"
)

// Environment limits for the dependency graph read on each push.
const (
	EnvGraphMaxMembers    = "APP_DEPGRAPH_MAX_MEMBERS"
	EnvGraphMaxManifestKB = "APP_DEPGRAPH_MAX_MANIFEST_KB"
)

const (
	defaultGraphMaxMembers    = 200
	defaultGraphMaxManifestKB = 64
)

// Verdict codes.
const (
	CodeDependency = "dependency_changed"
	CodeOwn        = "app_changed"
	CodeShared     = "shared_file_changed"
	CodeUnknown    = "unknown"
	CodeUnrelated  = "unrelated"
)

// Verdict is whether a change rebuilds one workspace package, and why.
type Verdict struct {
	Rebuild bool   `json:"rebuild"`
	Code    string `json:"code"`
	Reason  string `json:"reason"`
	File    string `json:"file,omitempty"`
	// Via is the dependency chain from the app to the changed package.
	Via []string `json:"via,omitempty"`
}

func unknown(reason string) Verdict {
	return Verdict{Rebuild: true, Code: CodeUnknown, Reason: "rebuild: " + reason}
}

// Graph is the workspace dependency graph read from manifests.
type Graph struct {
	deps    map[string][]string
	unsure  map[string]string
	global  []string
	problem string
	// goWork holds the Go modules of a go.work repository, empty otherwise.
	goWork map[string]bool
}

// Members lists the package directories, sorted.
func (g Graph) Members() []string {
	out := make([]string, 0, len(g.deps))
	for d := range g.deps {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// Deps lists the direct workspace dependencies of dir.
func (g Graph) Deps(dir string) []string { return g.deps[dir] }

func graphLimit(env string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv(env))); err == nil && v > 0 {
		return v
	}
	return def
}

type goMod struct {
	module   string
	requires []string
	replaces map[string]string
}

type memberFiles struct {
	pkg []byte
	mod *goMod
}

// BuildGraph reads the workspace manifests among files. Anything it cannot
// read or understand is recorded, so Decide rebuilds instead of guessing.
func BuildGraph(files []string, truncated bool, read Reader) Graph {
	g := Graph{deps: map[string][]string{}, unsure: map[string]string{}, goWork: map[string]bool{}}
	if truncated {
		g.problem = "the repository file list is truncated"
		return g
	}
	if read == nil {
		g.problem = "repository files cannot be read"
		return g
	}
	limit := graphLimit(EnvGraphMaxManifestKB, defaultGraphMaxManifestKB) << 10
	whole := func(p string) ([]byte, error) {
		b, err := read(p, limit+1)
		if err != nil {
			return nil, fmt.Errorf("%s could not be read", p)
		}
		if len(b) > limit {
			return nil, fmt.Errorf("%s is larger than the manifest limit", p)
		}
		return b, nil
	}
	present := map[string]bool{}
	for _, f := range files {
		present[f] = true
	}
	globs, err := graphGlobs(present, whole)
	if err != nil {
		g.problem = err.Error()
		return g
	}
	if len(globs) == 0 {
		g.problem = "no workspace manifest (pnpm, npm, yarn or go.work) was found"
		return g
	}
	if present["turbo.json"] {
		b, err := whole("turbo.json")
		var doc struct {
			GlobalDependencies []string `json:"globalDependencies"`
		}
		if err != nil || json.Unmarshal(b, &doc) != nil {
			g.problem = "turbo.json could not be parsed"
			return g
		}
		g.global = doc.GlobalDependencies
	}
	var members []string
	seen := map[string]bool{}
	for _, f := range files {
		d := path.Dir(f)
		if d == "." || seen[d] || !contains(packageManifests, path.Base(f)) || !inWorkspace(globs, d) {
			continue
		}
		seen[d] = true
		members = append(members, d)
	}
	sort.Strings(members)
	if limitN := graphLimit(EnvGraphMaxMembers, defaultGraphMaxMembers); len(members) > limitN {
		g.problem = fmt.Sprintf("the workspace has more than %d packages", limitN)
		return g
	}
	loaded := map[string]memberFiles{}
	npmNames, goNames := map[string][]string{}, map[string]string{}
	for _, d := range members {
		g.deps[d] = []string{}
		var m memberFiles
		if present[d+"/package.json"] {
			b, err := whole(d + "/package.json")
			var pj struct {
				Name string `json:"name"`
			}
			switch {
			case err != nil:
				g.unsure[d] = err.Error()
			case json.Unmarshal(b, &pj) != nil:
				g.unsure[d] = d + "/package.json is not valid JSON"
			default:
				m.pkg = b
				if pj.Name != "" {
					npmNames[pj.Name] = append(npmNames[pj.Name], d)
				}
			}
		}
		if present[d+"/go.mod"] {
			if b, err := whole(d + "/go.mod"); err != nil {
				g.unsure[d] = err.Error()
			} else {
				mod := parseGoMod(string(b))
				m.mod = &mod
				if present["go.work"] {
					g.goWork[d] = true
				}
				if mod.module != "" {
					goNames[mod.module] = d
				}
			}
		}
		if !present[d+"/package.json"] && !present[d+"/go.mod"] {
			g.unsure[d] = d + " declares its dependencies in a manifest that is not understood"
		}
		loaded[d] = m
	}
	for _, d := range members {
		edges := map[string]bool{}
		if why := npmEdges(d, loaded[d].pkg, npmNames, g.deps, edges); why != "" {
			g.unsure[d] = why
		}
		if why := goEdges(d, loaded[d].mod, goNames, g.deps, edges); why != "" {
			g.unsure[d] = why
		}
		delete(edges, d)
		for e := range edges {
			g.deps[d] = append(g.deps[d], e)
		}
		sort.Strings(g.deps[d])
	}
	return g
}

func graphGlobs(present map[string]bool, read func(string) ([]byte, error)) ([]string, error) {
	var globs []string
	for _, f := range []string{"pnpm-workspace.yaml", "package.json", "go.work"} {
		if !present[f] {
			continue
		}
		b, err := read(f)
		if err != nil {
			return nil, err
		}
		var found []string
		switch f {
		case "pnpm-workspace.yaml":
			found = parsePnpmPackages(string(b))
			if len(found) == 0 && strings.Contains(string(b), "packages:") {
				return nil, fmt.Errorf("%s lists packages in a form that is not understood", f)
			}
		case "package.json":
			if !json.Valid(b) {
				return nil, fmt.Errorf("%s is not valid JSON", f)
			}
			found = parseNpmWorkspaces(b)
		default:
			found = parseGoWork(string(b))
		}
		globs = append(globs, found...)
	}
	return globs, nil
}

func npmEdges(dir string, manifest []byte, names map[string][]string, members map[string][]string, edges map[string]bool) string {
	if len(manifest) == 0 {
		return ""
	}
	var pj struct {
		Dependencies         map[string]string `json:"dependencies"`
		DevDependencies      map[string]string `json:"devDependencies"`
		PeerDependencies     map[string]string `json:"peerDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
	}
	if json.Unmarshal(manifest, &pj) != nil {
		return dir + "/package.json has dependencies that are not understood"
	}
	for _, m := range []map[string]string{pj.Dependencies, pj.DevDependencies, pj.PeerDependencies, pj.OptionalDependencies} {
		for name, spec := range m {
			proto, rest, ok := strings.Cut(spec, ":")
			if ok && (proto == "file" || proto == "link" || proto == "portal") {
				target := path.Join(dir, rest)
				if _, member := members[target]; !member {
					return fmt.Sprintf("%s depends on %s outside the workspace packages", dir, name)
				}
				edges[target] = true
				continue
			}
			local := ok && proto == "workspace"
			if local {
				if i := strings.LastIndex(rest, "@"); i > 0 {
					name = rest[:i]
				}
				if strings.HasPrefix(rest, ".") {
					target := path.Join(dir, rest)
					if _, member := members[target]; !member {
						return fmt.Sprintf("%s depends on %s outside the workspace packages", dir, rest)
					}
					edges[target] = true
					continue
				}
			}
			if local && len(names[name]) == 0 {
				return fmt.Sprintf("%s depends on workspace package %s which was not found", dir, name)
			}
			for _, d := range names[name] {
				edges[d] = true
			}
		}
	}
	return ""
}

func goEdges(dir string, mod *goMod, names map[string]string, members map[string][]string, edges map[string]bool) string {
	if mod == nil {
		return ""
	}
	for _, r := range mod.requires {
		if d, ok := names[r]; ok {
			edges[d] = true
		}
	}
	for name, target := range mod.replaces {
		if !strings.HasPrefix(target, "./") && !strings.HasPrefix(target, "../") {
			continue
		}
		d := path.Join(dir, target)
		if _, member := members[d]; !member {
			return fmt.Sprintf("%s/go.mod replaces %s with a directory outside the workspace", dir, name)
		}
		edges[d] = true
	}
	return ""
}

func parseGoMod(text string) goMod {
	m := goMod{replaces: map[string]string{}}
	block := ""
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(strings.SplitN(line, "//", 2)[0])
		if len(f) == 0 {
			continue
		}
		verb := block
		switch {
		case block != "" && f[0] == ")":
			block = ""
			continue
		case block == "" && len(f) == 2 && f[1] == "(":
			block = f[0]
			continue
		case block == "":
			verb, f = f[0], f[1:]
		}
		if len(f) == 0 {
			continue
		}
		name := strings.Trim(f[0], `"`)
		switch verb {
		case "module":
			m.module = name
		case "require":
			m.requires = append(m.requires, name)
		case "replace":
			for i := 1; i+1 < len(f); i++ {
				if f[i] == "=>" {
					m.replaces[name] = strings.Trim(f[i+1], `"`)
				}
			}
		}
	}
	return m
}

func (g Graph) owner(file string) string {
	for d := path.Dir(file); d != "." && d != "/"; d = path.Dir(d) {
		if _, ok := g.deps[d]; ok {
			return d
		}
	}
	return ""
}

// chains maps every package app depends on, itself included, to its chain.
func (g Graph) chains(app string) map[string][]string {
	out := map[string][]string{app: {app}}
	queue := []string{app}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, d := range g.deps[cur] {
			if _, ok := out[d]; !ok {
				out[d] = append(append([]string{}, out[cur]...), d)
				queue = append(queue, d)
			}
		}
	}
	return out
}

// Decide says whether changed rebuilds the package in appDir. It only skips
// when every changed file belongs to a package the app does not depend on.
func (g Graph) Decide(appDir string, changed []string) Verdict {
	appDir = strings.Trim(pathfilter.Normalize(appDir), "/")
	if g.problem != "" {
		return unknown(g.problem)
	}
	if len(changed) == 0 {
		return unknown("the changed files are not known")
	}
	if _, ok := g.deps[appDir]; !ok {
		return unknown(fmt.Sprintf("the app directory %q is not a workspace package", appDir))
	}
	chains := g.chains(appDir)
	dirs := make([]string, 0, len(chains))
	for d := range chains {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		if why := g.unsure[d]; why != "" {
			return unknown(why)
		}
	}
	usesGo := false
	for _, d := range dirs {
		usesGo = usesGo || g.goWork[d]
	}
	for _, raw := range changed {
		f := pathfilter.Normalize(raw)
		owner := g.owner(f)
		for _, glob := range g.global {
			if pathfilter.Match(glob, f) {
				return Verdict{Rebuild: true, Code: CodeShared, File: f, Reason: fmt.Sprintf("rebuild: %s is a turbo global dependency", f)}
			}
		}
		if owner == "" {
			return Verdict{Rebuild: true, Code: CodeShared, File: f, Reason: fmt.Sprintf("rebuild: %s is outside every workspace package", f)}
		}
		via, ok := chains[owner]
		if !ok {
			if usesGo && g.goWork[owner] {
				return unknown(fmt.Sprintf("go.work lets %s be imported without a require line", owner))
			}
			continue
		}
		if owner == appDir {
			return Verdict{Rebuild: true, Code: CodeOwn, File: f, Via: via, Reason: fmt.Sprintf("rebuild: %s is in the app directory", f)}
		}
		return Verdict{Rebuild: true, Code: CodeDependency, File: f, Via: via, Reason: fmt.Sprintf("rebuild: %s changed in a dependency (%s)", f, strings.Join(via, " > "))}
	}
	return Verdict{Code: CodeUnrelated, Reason: fmt.Sprintf("skipped: no changed file is in %s or a package it depends on", appDir)}
}
