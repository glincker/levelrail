package repolayout

import (
	"errors"
	"sort"
	"testing"
)

func graphOf(t *testing.T, files map[string]string, truncated bool, lim ...GraphLimits) Graph {
	t.Helper()
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return BuildGraph(paths, truncated, func(p string, limit int) ([]byte, error) {
		b, ok := files[p]
		if !ok || b == "!err" {
			return nil, errors.New("boom")
		}
		if len(b) > limit {
			b = b[:limit]
		}
		return []byte(b), nil
	}, append(lim, GraphLimits{})[0])
}

func TestDepGraphDecide(t *testing.T) {
	npm := map[string]string{
		"package.json":                 `{"workspaces":["apps/*","packages/*"]}`,
		"turbo.json":                   `{"globalDependencies":["packages/config/*.json"]}`,
		"apps/web/package.json":        `{"name":"web","dependencies":{"ui":"workspace:*"}}`,
		"apps/api/package.json":        `{"name":"api"}`,
		"packages/ui/package.json":     `{"name":"ui","peerDependencies":{"core":"^1"}}`,
		"packages/core/package.json":   `{"name":"core"}`,
		"packages/config/package.json": `{"name":"config"}`,
	}
	gowork := map[string]string{
		"go.work":       "go 1.24\nuse (\n ./svc/a\n ./svc/b\n ./lib\n)\n",
		"svc/a/go.mod":  "module ex/a\nrequire (\n ex/lib v0.0.0\n)\n",
		"svc/b/go.mod":  "module ex/b\n",
		"lib/go.mod":    "module ex/lib\n",
		"svc/a/main.go": "", "svc/b/main.go": "", "lib/l.go": "",
	}
	with := func(base map[string]string, k, v string) map[string]string {
		out := map[string]string{k: v}
		for key, val := range base {
			if key != k {
				out[key] = val
			}
		}
		return out
	}
	cases := []struct {
		name      string
		files     map[string]string
		truncated bool
		app       string
		changed   []string
		rebuild   bool
		code      string
	}{
		{"own", npm, false, "apps/web", []string{"apps/web/a.ts"}, true, CodeOwn},
		{"direct", npm, false, "apps/web", []string{"packages/ui/a.ts"}, true, CodeDependency},
		{"transitive", npm, false, "apps/web", []string{"packages/core/a.ts"}, true, CodeDependency},
		{"unrelated", npm, false, "apps/web", []string{"apps/api/a.ts"}, false, CodeUnrelated},
		{"root file", npm, false, "apps/web", []string{"pnpm-lock.yaml"}, true, CodeShared},
		{"turbo global", npm, false, "apps/web", []string{"packages/config/x.json"}, true, CodeShared},
		{"no files", npm, false, "apps/web", nil, true, CodeUnknown},
		{"root app", npm, false, "", []string{"apps/api/a.ts"}, true, CodeUnknown},
		{"truncated", npm, true, "apps/web", []string{"apps/api/a.ts"}, true, CodeUnknown},
		{"unreadable dep", with(npm, "packages/ui/package.json", "!err"), false, "apps/web", []string{"apps/api/a.ts"}, true, CodeUnknown},
		{"bad root", with(npm, "package.json", "{"), false, "apps/web", []string{"apps/api/a.ts"}, true, CodeUnknown},
		{"missing workspace dep", with(npm, "apps/web/package.json", `{"dependencies":{"gone":"workspace:*"}}`), false, "apps/web", []string{"apps/api/a.ts"}, true, CodeUnknown},
		{"outside file dep", with(npm, "apps/web/package.json", `{"dependencies":{"x":"file:../../vendor/x"}}`), false, "apps/web", []string{"apps/api/a.ts"}, true, CodeUnknown},
		{"no workspace", map[string]string{"package.json": `{}`}, false, "apps/web", []string{"a"}, true, CodeUnknown},
		{"go dep", gowork, false, "svc/a", []string{"lib/l.go"}, true, CodeDependency},
		{"go import without require", gowork, false, "svc/b", []string{"lib/l.go"}, true, CodeUnknown},
		{"go replace outside", with(gowork, "svc/b/go.mod", "module ex/b\nreplace ex/x => ../../x\n"), false, "svc/b", []string{"lib/l.go"}, true, CodeUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := graphOf(t, c.files, c.truncated).Decide(c.app, c.changed)
			if v.Rebuild != c.rebuild || v.Code != c.code || v.Reason == "" {
				t.Fatalf("verdict = %+v, want rebuild=%t code=%s", v, c.rebuild, c.code)
			}
		})
	}
}

func TestDepGraphManifestLimit(t *testing.T) {
	big := make([]byte, 2000)
	for i := range big {
		big[i] = ' '
	}
	g := graphOf(t, map[string]string{"go.work": "use ./a\n", "a/go.mod": "module a\n" + string(big)}, false, GraphLimits{MaxManifestKB: 1})
	if v := g.Decide("a", []string{"b/x"}); v.Code != CodeShared && v.Code != CodeUnknown {
		t.Fatalf("verdict = %+v", v)
	}
	if v := g.Decide("a", []string{"a/x"}); v.Code != CodeUnknown {
		t.Fatalf("oversized manifest must be unknown: %+v", v)
	}
}

func TestWatchPathsAreTransitive(t *testing.T) {
	files := map[string]string{
		"package.json":     `{"workspaces":["p/*"]}`,
		"p/a/package.json": `{"name":"a","dependencies":{"b":"*"}}`,
		"p/b/package.json": `{"name":"b","dependencies":{"c":"*"}}`,
		"p/c/package.json": `{"name":"c"}`,
	}
	var paths []string
	for p := range files {
		paths = append(paths, p)
	}
	present := map[string]bool{}
	for _, p := range paths {
		present[p] = true
	}
	pkgs := findPackages(paths, present, func(p string, _ int) ([]byte, error) { return []byte(files[p]), nil })
	if got := Affected([]string{"p/c/x.js"}, pkgs); len(got) != 3 {
		t.Fatalf("affected = %v, want a, b and c", got)
	}
}
