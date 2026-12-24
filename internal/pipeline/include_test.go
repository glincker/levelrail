package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const includeMain = `# release flow
version: 1
name: ci
on:
  push:
    branches: [main]
include: [shared/go.yaml]
jobs:
  ship: # last
    needs: [test]
    steps:
      - uses: build
`

const includeShared = `include: more.yml
jobs:
  test:
    image: golang:1.23
    steps:
      - uses: template/go-test
        with: { pkg: ./... }
`

const includeMore = `include: [shared/go.yaml]
templates:
  go-test:
    params: [pkg]
    steps:
      - run: go test ${{ inputs.pkg }}
`

func mapReader(files map[string]string) ReadInclude {
	return func(n string) ([]byte, error) {
		if s, ok := files[n]; ok {
			return []byte(s), nil
		}
		return nil, errIncludeNotFound
	}
}

func TestSync_IncludedFileChangeUpdatesThePipeline(t *testing.T) {
	h := newSyncHarness(t, "main")
	shared := map[string]string{"shared/go.yaml": includeShared, "more.yml": includeMore}
	sync := func(sha string) string {
		h.set(sha, map[string]string{"ci.yaml": includeMain})
		h.fx.files.Read = mapReader(shared)
		res, err := h.syn.Sync(context.Background(), "web")
		if err != nil {
			t.Fatal(err)
		}
		if msg := res.Items[0].Message; msg != "" {
			t.Logf("%s: %s", sha, msg)
		}
		return outcomes(res)["ci.yaml"]
	}
	if got := sync("sha1"); got != SyncCreated {
		t.Fatalf("first sync = %q", got)
	}
	def, issues := Validate([]byte(h.ci(t).YAML))
	if len(issues) > 0 {
		t.Fatalf("stored definition is not complete on its own: %v\n%s", issues, h.ci(t).YAML)
	}
	if got := def.Jobs["test"].Steps[0].Run; got != "go test ./..." {
		t.Errorf("included template step = %q", got)
	}
	if y := h.ci(t).YAML; !strings.Contains(y, "# last") || !strings.Contains(y, "# Merged with shared/go.yaml, more.yml") {
		t.Errorf("comments lost:\n%s", y)
	}
	if got := sync("sha1"); got != SyncUnchanged {
		t.Errorf("same files = %q", got)
	}
	shared["shared/go.yaml"] = strings.Replace(includeShared, "1.23", "1.24", 1)
	if got := sync("sha2"); got != SyncUpdated {
		t.Errorf("changed include = %q", got)
	}
	// A push must not gain through an include what it may not have in the main file.
	shared["more.yml"] = includeMore + "jobs:\n  dump:\n    steps:\n      - uses: run-job\n        with: { command: id }\n"
	if got := sync("sha3"); got != SyncRefused {
		t.Errorf("privileged step in an include = %q", got)
	}
}

func TestResolveIncludes_Refuses(t *testing.T) {
	for name, tc := range map[string]struct{ include, file, want string }{
		"parent":    {"../x.yaml", "", "inside the pipeline directory"},
		"absolute":  {"/etc/x.yaml", "", "inside the pipeline directory"},
		"not yaml":  {".env", "", ".yaml or .yml"},
		"missing":   {"no.yaml", "", "not found"},
		"duplicate": {"a.yaml", "jobs:\n  ship:\n    steps: []\n", "already defined in this file"},
		"triggers":  {"a.yaml", "on:\n  api: true\n", "\"on\" is not allowed"},
		"anchor":    {"a.yaml", "jobs:\n  x: &a\n    steps: []\n", "anchors"},
	} {
		main := "version: 1\ninclude: " + tc.include + "\njobs:\n  ship:\n    steps: []\n"
		files := map[string]string{}
		if tc.file != "" {
			files["a.yaml"] = tc.file
		}
		if _, err := ResolveIncludes([]byte(main), mapReader(files)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", name, err, tc.want)
		}
	}
	t.Setenv(envIncludeFiles, "1")
	if _, err := ResolveIncludes([]byte(includeMain), mapReader(map[string]string{"shared/go.yaml": includeShared, "more.yml": includeMore})); err == nil || !strings.Contains(err.Error(), envIncludeFiles) {
		t.Errorf("file limit error = %v", err)
	}
}

func TestReadFile_IncludesFromDisk(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "p")
	if err := os.MkdirAll(filepath.Join(dir, "shared"), 0o750); err != nil {
		t.Fatal(err)
	}
	for n, body := range map[string]string{"p/ci.yaml": includeMain, "p/shared/go.yaml": includeShared, "outside.yml": includeMore} {
		if err := os.WriteFile(filepath.Join(base, n), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../outside.yml", filepath.Join(dir, "more.yml")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(filepath.Join(dir, "ci.yaml")); err == nil {
		t.Fatal("followed a symlink out of the pipeline directory")
	}
	_ = os.Remove(filepath.Join(dir, "more.yml"))
	if err := os.WriteFile(filepath.Join(dir, "more.yml"), []byte(includeMore), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := ReadFile(filepath.Join(dir, "ci.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, issues := Validate(data); len(issues) > 0 {
		t.Fatalf("merged file is invalid: %v", issues)
	}
	if _, issues := Validate([]byte(includeMain)); len(issues) != 1 || issues[0].Line != 7 {
		t.Errorf("unmerged include issues = %v, want one on line 7", issues)
	}
}
