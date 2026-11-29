package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

type fixture struct {
	root  string
	m     *Manifest
	files []string
}

func load(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	wd, _ := os.Getwd()
	root, err := repoRoot(ctx, wd)
	if err != nil {
		t.Skip("not in a git checkout")
	}
	m, err := loadManifest(filepath.Join(root, manifestRel))
	if err != nil {
		t.Fatal(err)
	}
	files, err := repoFiles(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{root, m, files}
}

func (f fixture) allOutputs() globSet {
	var pats []string
	for _, e := range f.m.Entries {
		pats = append(pats, e.Outputs...)
	}
	return newGlobSet(pats)
}

func knownIssue(m *Manifest, guard, path string) bool {
	for _, e := range m.Entries {
		for _, k := range e.KnownIssues {
			if k.Guard == guard && k.Path == path {
				return true
			}
		}
	}
	return false
}

func looksGenerated(root, rel string) bool {
	base := filepath.Base(rel)
	if strings.Contains(base, ".generated") || strings.Contains(base, "_gen.") || strings.Contains(base, ".gen.") {
		return true
	}
	fh, err := os.Open(filepath.Join(root, rel)) //nolint:gosec // repo file
	if err != nil {
		return false
	}
	defer func() { _ = fh.Close() }()
	buf := make([]byte, 600)
	n, _ := fh.Read(buf)
	head := buf[:n]
	if bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	lines := bytes.SplitN(head, []byte("\n"), 8)
	for _, l := range lines {
		if bytes.Contains(l, []byte("Code generated")) || bytes.Contains(l, []byte("DO NOT EDIT")) {
			return true
		}
	}
	return false
}

func TestGeneratedFilesAreOwned(t *testing.T) {
	f := load(t)
	owned := f.allOutputs()
	skip := newGlobSet(func() []string {
		var p []string
		for _, l := range f.m.Lookalikes {
			p = append(p, l.Path)
		}
		return p
	}())
	tracked, err := trackedFiles(context.Background(), f.root)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range tracked {
		if skip.match(rel) || owned.match(rel) || knownIssue(f.m, "generated-owned", rel) {
			continue
		}
		if looksGenerated(f.root, rel) {
			t.Errorf("%s looks generated but no manifest entry owns it: add it to scripts/regen/manifest.yaml (outputs), or to lookalikes if it is not generated", rel)
		}
	}
}

func TestEveryGeneratorScriptIsReferenced(t *testing.T) {
	f := load(t)
	var text strings.Builder
	for _, e := range f.m.Entries {
		for _, a := range [][]string{e.Run, e.CheckRun, e.OverlayRun, e.Also} {
			text.WriteString(strings.Join(a, " ") + "\n")
		}
		text.WriteString(strings.Join(e.Inputs, " ") + "\n")
	}
	all := text.String()
	ents, err := os.ReadDir(filepath.Join(f.root, "scripts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ents {
		n := d.Name()
		if (!strings.HasPrefix(n, "gen-") && n != "geniacref") || strings.Contains(n, ".test.") {
			continue
		}
		if !strings.Contains(all, "scripts/"+n) {
			t.Errorf("scripts/%s is not referenced by any manifest entry: add a generator entry to scripts/regen/manifest.yaml", n)
		}
	}
	// Packages with an update flag are reviewed golden files or owned generators.
	out, err := gitLines(context.Background(), f.root, "grep", "-l", `flag.Bool("up`+`date`, "--", "*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range out {
		dir := filepath.ToSlash(filepath.Dir(file))
		if !strings.Contains(all, dir+"/") && !strings.Contains(all, "./"+dir) {
			t.Errorf("%s has an update flag but its package %s is not in the manifest: add it to golden-fixtures or give it a generator entry", file, dir)
		}
	}
}

func TestNoSharedOutputs(t *testing.T) {
	f := load(t)
	owner := map[string]string{}
	for _, e := range f.m.Entries {
		for _, file := range newGlobSet(e.Outputs).filter(f.files) {
			if prev, ok := owner[file]; ok && prev != e.ID {
				if !knownIssue(f.m, "shared-output", file) {
					t.Errorf("%s is written by both %s and %s: split it or order the generators", file, prev, e.ID)
				}
				continue
			}
			owner[file] = e.ID
		}
	}
}

func TestInputGlobsMatchFiles(t *testing.T) {
	f := load(t)
	for _, e := range f.m.Entries {
		for _, g := range e.Inputs {
			if len(newGlobSet([]string{g}).filter(f.files)) == 0 && !knownIssue(f.m, "dead-input", g) {
				t.Errorf("%s: input glob %q matches no file, a dead glob hides a wrong trigger", e.ID, g)
			}
		}
		for _, g := range e.Outputs {
			if len(newGlobSet([]string{g}).filter(f.files)) == 0 && e.Kind != kindIgnored && !knownIssue(f.m, "dead-output", g) {
				t.Errorf("%s: output glob %q matches no file", e.ID, g)
			}
		}
	}
}

func TestGraphHasNoCycles(t *testing.T) {
	f := load(t)
	var ids []string
	for _, e := range f.m.Entries {
		ids = append(ids, e.ID)
	}
	if _, err := topoOrder(ids, f.m.graph(f.files)); err != nil {
		t.Fatal(err)
	}
}

func TestSelectionGolden(t *testing.T) {
	f := load(t)
	cases := []struct {
		path string
		want []string
	}{
		{"registry/templates/stash/manifest.compose.yaml", []string{"arm-compat", "arm-data", "docs-pages", "template-catalog-docs", "template-gallery", "template-platforms", "template-updated"}},
		{"cmd/levelrail-cli/main.go", []string{"clitree", "skill-references"}},
		{"internal/api/routes.go", []string{"api-reference", "authz-matrix", "go-sdk", "python-sdk", "ts-sdk"}},
		{"internal/runtimesettings/registry.go", []string{"runtime-keys", "runtime-settings-docs"}},
	}
	for _, c := range cases {
		sel, err := f.m.selectFor([]string{c.path}, f.files)
		if err != nil {
			t.Fatal(err)
		}
		got := append([]string(nil), sel.IDs...)
		sort.Strings(got)
		for _, w := range c.want {
			if !contains(got, w) {
				t.Errorf("%s: want generator %s selected, got %v", c.path, w, got)
			}
		}
	}
	// A path that exists only as a path string still selects by glob.
	sel, _ := f.m.selectFor([]string{"CHANGELOG.md"}, f.files)
	if !reflect.DeepEqual(sortedCopy(sel.IDs), []string{"docs-pages", "versions-table"}) {
		t.Errorf("CHANGELOG.md selects %v", sel.IDs)
	}
}

func TestGlob(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{"a/**/b.go", "a/b.go", true},
		{"a/**/b.go", "a/x/y/b.go", true},
		{"a/*.go", "a/x/b.go", false},
		{"docs/*-fields.md", "docs/log-drain-fields.md", true},
		{"a/**", "a/x/y", true},
	}
	for _, c := range cases {
		if got := compileGlob(c.pat).MatchString(c.path); got != c.want {
			t.Errorf("%s vs %s: got %v", c.pat, c.path, got)
		}
	}
}

func TestOverlayIsDeterministic(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generator")
	}
	f := load(t)
	ctx := context.Background()
	r := &Runner{root: f.root, m: f.m, files: f.files, set: loadSettings(), binDir: t.TempDir()}
	e := f.m.byID("status-reasons")
	a, _, err := r.overlayGenerate(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := r.overlayGenerate(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) == 0 || !reflect.DeepEqual(a, b) {
		t.Fatalf("status-reasons output differs between two runs or is empty (%d files)", len(a))
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func sortedCopy(s []string) []string {
	c := append([]string(nil), s...)
	sort.Strings(c)
	return c
}

func TestOutputChangeSelectsItsGenerator(t *testing.T) {
	f := load(t)
	sel, err := f.m.selectFor([]string{"docs/api-reference.md"}, f.files)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(sel.IDs, "api-reference") {
		t.Errorf("a hand edit of a generated file selects %v, want api-reference", sel.IDs)
	}
}
