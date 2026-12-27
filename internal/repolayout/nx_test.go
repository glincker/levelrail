package repolayout

import (
	"reflect"
	"strings"
	"testing"
)

func TestNxApps(t *testing.T) {
	big := `{"projectType":"application","x":"` + strings.Repeat("a", nxProjectReadBytes) + `"}`
	files := map[string]string{
		"nx.json":                 `{}`,
		"package.json":            `{"name":"root"}`,
		"apps/web/project.json":   `{"name":"storefront","projectType":"application"}`,
		"apps/api/project.json":   `{}`,
		"apps/bad/project.json":   `{`,
		"apps/big/project.json":   big,
		"libs/ui/project.json":    `{"name":"ui","projectType":"library"}`,
		"tools/gen/project.json":  `{"projectType":"library"}`,
		"other/misc/project.json": `{}`,
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	read := func(p string, limit int) ([]byte, error) {
		b := []byte(files[p])
		return b[:min(len(b), limit)], nil
	}

	res := Analyze(paths, read)
	var got []string
	for _, p := range res.Packages {
		got = append(got, p.Dir+"="+p.Name)
	}
	if want := []string{"apps/api=api", "apps/web=storefront"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("apps = %v, want %v", got, want)
	}
	watch := strings.Join(res.Packages[1].WatchPaths, " ")
	for _, want := range []string{"apps/web/**", "libs/**", "tools/gen/**", "nx.json"} {
		if !strings.Contains(watch, want) {
			t.Errorf("watch paths %q lack %q", watch, want)
		}
	}

	t.Setenv(EnvMaxPackages, "1")
	if res := Analyze(paths, read); len(res.Packages) != 1 || res.PackagesTotal != 2 {
		t.Errorf("capped = %d of %d, want 1 of 2", len(res.Packages), res.PackagesTotal)
	}
}

func TestNxGraphDecide(t *testing.T) {
	files := map[string]string{
		"nx.json":                `{}`,
		"tsconfig.base.json":     `{"compilerOptions":{"baseUrl":".","paths":{"@o/ui":["libs/ui/src/index.ts"],"@o/u/*":["libs/*/src"]}}}`,
		"apps/web/project.json":  `{"name":"web"}`,
		"apps/web/main.ts":       `import { a } from '@o/ui'`,
		"apps/api/project.json":  `{"name":"api","implicitDependencies":["db"]}`,
		"apps/api/main.ts":       `import x from "express"`,
		"apps/dyn/project.json":  `{}`,
		"apps/dyn/main.ts":       "import(`../../libs/${n}`)",
		"libs/ui/project.json":   `{"name":"ui"}`,
		"libs/ui/src/index.ts":   `export * from '@o/u/core'`,
		"libs/core/project.json": `{"name":"core"}`,
		"libs/db/project.json":   `{"name":"db"}`,
	}
	g := graphOf(t, files, false)
	cases := []struct {
		app, changed, code string
		rebuild            bool
	}{
		{"apps/web", "libs/core/src/a.ts", CodeDependency, true},
		{"apps/web", "libs/db/a.ts", CodeUnrelated, false},
		{"apps/api", "libs/db/a.ts", CodeDependency, true},
		{"apps/api", "libs/ui/src/index.ts", CodeUnrelated, false},
		{"apps/dyn", "libs/db/a.ts", CodeUnknown, true},
		{"apps/web", "package.json", CodeShared, true},
	}
	for _, c := range cases {
		if v := g.Decide(c.app, []string{c.changed}); v.Code != c.code || v.Rebuild != c.rebuild {
			t.Errorf("%s on %s = %+v, want %s", c.app, c.changed, v, c.code)
		}
	}
}

func TestNxStaticBuild(t *testing.T) {
	cases := []struct{ name, project, command, publish string }{
		{"web", `{"targets":{"build":{"executor":"@nx/vite:build","options":{"outputPath":"dist/sites/web"}}}}`, "npx nx build web", "dist/sites/web"},
		{"web", `{"targets":{"build":{"outputs":["{workspaceRoot}/dist/{projectRoot}"]}}}`, "npx nx build web", "dist/apps/web"},
		{"web", `{"targets":{"build":{"executor":"@angular/build:application"}}}`, "npx nx build web", "dist/apps/web/browser"},
		{"api", `{"targets":{"build":{"executor":"@nx/esbuild:esbuild"}}}`, "", ""},
		{"web", `{"targets":{"build":{"options":{"outputPath":"../out"}}}}`, "", ""},
		{"web; rm", `{"targets":{"build":{}}}`, "", ""},
		{"web", `{}`, "", ""},
	}
	for _, c := range cases {
		read := func(string, int) ([]byte, error) { return []byte(c.project), nil }
		command, publish := nxStaticBuild("apps/web", c.name, map[string]bool{}, read)
		if command != c.command || publish != c.publish {
			t.Errorf("%s: got %q %q, want %q %q", c.project, command, publish, c.command, c.publish)
		}
	}
}
