package repolayout

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

const (
	nxTool             = "nx"
	nxProjectReadBytes = 64 * 1024
	nxMaxProjects      = 500
	nxMaxNameLen       = 128
	nxMaxSourceFiles   = 500
)

var (
	nxImportRe = regexp.MustCompile("(?:\\bfrom|\\bimport|\\brequire|@import|@use|@forward)\\s*\\(?\\s*['\"`]([^'\"`\n]+)['\"`]")
	nxStringRe = regexp.MustCompile(`"([^"\n]*/[^"\n]*)"`)
	nxSources  = map[string]bool{
		".ts": true, ".tsx": true, ".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
		".mts": true, ".cts": true, ".vue": true, ".svelte": true, ".astro": true, ".css": true, ".scss": true,
	}
)

type nxAlias struct {
	prefix, suffix string
	wildcard       bool
	targets        []string
}

// nxAliases reads the tsconfig path aliases every Nx project can import by.
func nxAliases(present map[string]bool, read func(string) ([]byte, error)) ([]nxAlias, error) {
	file := "tsconfig.base.json"
	if !present[file] {
		file = "tsconfig.json"
	}
	if !present[file] {
		return nil, nil
	}
	b, err := read(file)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Extends         json.RawMessage `json:"extends"`
		CompilerOptions struct {
			BaseURL string              `json:"baseUrl"`
			Paths   map[string][]string `json:"paths"`
		} `json:"compilerOptions"`
	}
	if json.Unmarshal(b, &doc) != nil || len(doc.Extends) > 0 {
		return nil, fmt.Errorf("the path aliases in %s are not understood", file)
	}
	var out []nxAlias
	for key, targets := range doc.CompilerOptions.Paths {
		a := nxAlias{}
		a.prefix, a.suffix, a.wildcard = strings.Cut(key, "*")
		for _, t := range targets {
			a.targets = append(a.targets, path.Join(doc.CompilerOptions.BaseURL, t))
		}
		out = append(out, a)
	}
	return out, nil
}

// resolve returns the files or directories spec points at through the alias.
func (a nxAlias) resolve(spec string) []string {
	if !a.wildcard {
		if spec != a.prefix {
			return nil
		}
		return a.targets
	}
	if len(spec) < len(a.prefix)+len(a.suffix) || !strings.HasPrefix(spec, a.prefix) || !strings.HasSuffix(spec, a.suffix) {
		return nil
	}
	mid := spec[len(a.prefix) : len(spec)-len(a.suffix)]
	out := make([]string, 0, len(a.targets))
	for _, t := range a.targets {
		out = append(out, path.Clean(strings.Replace(t, "*", mid, 1)))
	}
	return out
}

// nxEdges fills the graph of an Nx repository without package workspaces from
// implicitDependencies, path aliases and relative imports. A project it cannot
// read completely is unsure. Files outside every project rebuild anyway.
func (g *Graph) nxEdges(files []string, present map[string]bool, read func(string) ([]byte, error)) {
	aliases, err := nxAliases(present, read)
	if err != nil {
		g.problem = err.Error()
		return
	}
	names := map[string]string{}
	implicit := map[string][]string{}
	manifests := map[string][]byte{}
	for _, f := range files {
		d := path.Dir(f)
		if d == "." || path.Base(f) != "project.json" {
			continue
		}
		if len(g.deps) >= nxMaxProjects {
			g.problem = fmt.Sprintf("the workspace has more than %d projects", nxMaxProjects)
			return
		}
		g.deps[d] = []string{}
		var doc struct {
			Name                 string   `json:"name"`
			ImplicitDependencies []string `json:"implicitDependencies"`
		}
		b, err := read(f)
		if err != nil || json.Unmarshal(b, &doc) != nil {
			g.unsure[d] = f + " could not be read or parsed"
		}
		name := strings.TrimSpace(doc.Name)
		if name == "" {
			name = path.Base(d)
		}
		names[name] = d
		implicit[d] = doc.ImplicitDependencies
		manifests[d] = b
	}

	edges := map[string]map[string]bool{}
	link := func(from, target string) {
		if to := g.owner(target + "/_"); to != "" && to != from {
			edges[from][to] = true
		}
	}
	for d := range g.deps {
		edges[d] = map[string]bool{}
		for _, m := range nxStringRe.FindAllSubmatch(manifests[d], -1) {
			link(d, path.Clean(strings.TrimPrefix(string(m[1]), "{workspaceRoot}/")))
		}
		for _, dep := range implicit[d] {
			if strings.HasPrefix(dep, "!") {
				continue
			}
			if to, ok := names[dep]; ok {
				edges[d][to] = true
			} else {
				g.unsure[d] = fmt.Sprintf("%s has an implicit dependency %q that is not a project", d, dep)
			}
		}
	}

	read1 := 0
	for _, f := range files {
		d := g.owner(f)
		if d == "" || g.unsure[d] != "" || !nxSources[path.Ext(f)] {
			continue
		}
		if read1++; read1 > nxMaxSourceFiles {
			g.unsure[d] = fmt.Sprintf("the workspace has more than %d source files to check for imports", nxMaxSourceFiles)
			continue
		}
		b, err := read(f)
		if err != nil {
			g.unsure[d] = err.Error()
			continue
		}
		for _, m := range nxImportRe.FindAllSubmatch(b, -1) {
			spec := string(m[1])
			if strings.Contains(spec, "${") {
				g.unsure[d] = f + " imports a computed path"
				continue
			}
			if strings.HasPrefix(spec, ".") {
				link(d, path.Join(path.Dir(f), spec))
				continue
			}
			for _, a := range aliases {
				for _, t := range a.resolve(spec) {
					link(d, t)
				}
			}
		}
	}

	for d, set := range edges {
		for to := range set {
			g.deps[d] = append(g.deps[d], to)
		}
		sort.Strings(g.deps[d])
	}
}

// nxPackages lists the apps of an Nx repository that has no package-manager
// workspaces. Libraries are hidden but stay in every app's watch paths,
// because which app uses which is not known here.
func nxPackages(files []string, present map[string]bool, read Reader) ([]Package, int) {
	// ref: 141aa3613f9b
	if !present["nx.json"] || read == nil {
		return []Package{}, 0
	}
	var dirs []string
	for _, f := range files {
		if path.Base(f) == "project.json" && path.Dir(f) != "." {
			dirs = append(dirs, path.Dir(f))
		}
	}
	sort.Strings(dirs)
	truncated := len(dirs) > nxMaxProjects
	if truncated {
		dirs = dirs[:nxMaxProjects]
	}

	apps := []Package{}
	var others []string
	for _, d := range dirs {
		name, app, ok := nxProject(d, read)
		if !ok || !app {
			others = append(others, d)
			continue
		}
		p := Package{Name: name, Dir: d, Tool: nxTool, DependsOn: []string{}}
		if present[d+"/Dockerfile"] {
			p.Dockerfile = d + "/Dockerfile"
		} else {
			p.BuildCommand, p.PublishDir = nxStaticBuild(d, name, present, read)
		}
		apps = append(apps, p)
	}
	total := len(apps)
	if limit := PackageCap(); total > limit {
		apps = apps[:limit]
	}

	var libs []string
	for _, f := range files {
		if strings.HasPrefix(f, "libs/") {
			libs = append(libs, "libs/**")
			break
		}
	}
	for _, d := range others {
		if !strings.HasPrefix(d, "libs/") {
			libs = append(libs, d+"/**")
		}
	}
	shared := sharedPaths(present)
	for i := range apps {
		if truncated {
			apps[i].WatchPaths = []string{"**"}
			continue
		}
		watch := append([]string{apps[i].Dir + "/**"}, libs...)
		apps[i].WatchPaths = append(watch, shared...)
	}
	return apps, total
}

// nxProject reads one project.json. A project without projectType counts as an
// app only under apps/. ok is false when the file is unreadable, too big or bad.
func nxProject(dir string, read Reader) (name string, app, ok bool) {
	b, err := read(dir+"/project.json", nxProjectReadBytes+1)
	if err != nil || len(b) > nxProjectReadBytes {
		return "", false, false
	}
	var doc struct {
		Name        string `json:"name"`
		ProjectType string `json:"projectType"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return "", false, false
	}
	name = strings.TrimSpace(doc.Name)
	if name == "" || len(name) > nxMaxNameLen {
		name = path.Base(dir)
	}
	app = doc.ProjectType == "application" || (doc.ProjectType == "" && strings.HasPrefix(dir, "apps/"))
	return name, app, true
}

var (
	nxSafeName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	nxServerExec = regexp.MustCompile(`^@(nx|nrwl)/(node|esbuild|webpack|js|nest|express):`)
)

// nxStaticBuild reads how project.json builds a browser app. Both values are
// empty for a server app, an unsafe name or an output path it cannot resolve.
func nxStaticBuild(dir, name string, present map[string]bool, read Reader) (command, publish string) {
	b, err := read(dir+"/project.json", nxProjectReadBytes+1)
	var doc struct {
		Targets map[string]struct {
			Executor string   `json:"executor"`
			Outputs  []string `json:"outputs"`
			Options  struct {
				OutputPath any    `json:"outputPath"`
				Target     string `json:"target"`
			} `json:"options"`
		} `json:"targets"`
	}
	// The name ends up in a shell command.
	if err != nil || json.Unmarshal(b, &doc) != nil || !nxSafeName.MatchString(name) {
		return "", ""
	}
	build, declared := doc.Targets["build"]
	vite := present[dir+"/vite.config.ts"] || present[dir+"/vite.config.js"] || present[dir+"/vite.config.mts"]
	if (!declared && !vite) || build.Options.Target == "node" ||
		(nxServerExec.MatchString(build.Executor) && build.Executor != "@nx/webpack:webpack") {
		return "", ""
	}
	out, _ := build.Options.OutputPath.(string)
	if out == "" && len(build.Outputs) > 0 && !strings.Contains(build.Outputs[0], "{options.") {
		out = build.Outputs[0]
	}
	if out == "" {
		out = "dist/" + dir
	}
	out = strings.NewReplacer("{workspaceRoot}/", "", "{projectRoot}", dir, "{projectName}", name).Replace(out)
	out = path.Clean(out)
	if out == "." || out == ".." || path.IsAbs(out) || strings.HasPrefix(out, "../") || strings.ContainsAny(out, "{}*") {
		return "", ""
	}
	if strings.HasPrefix(build.Executor, "@angular") && strings.HasSuffix(build.Executor, ":application") {
		out = path.Join(out, "browser")
	}
	return "npx nx build " + name, out
}
