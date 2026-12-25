package pipeline

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func tarOf(t *testing.T, hs ...tar.Header) []byte {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for _, h := range hs {
		body := ""
		if h.Typeflag == tar.TypeReg {
			body = "new " + h.Name
			h.Size = int64(len(body))
		}
		if h.Mode == 0 {
			h.Mode = 0o755
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(tw, body)
	}
	_ = tw.Close()
	return b.Bytes()
}

func TestBuildStep_AddsWorkspaceFiles(t *testing.T) {
	arts, err := NewArtifactStore(t.TempDir(), ArtifactLimits{MaxUnpackedBytes: 1 << 20, MaxEntries: 10})
	if err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithArtifacts(t, func(string) execResult { return execResult{} }, arts)
	h.rt.copyOut = func(_ context.Context, _, p string, _ int64) (io.ReadCloser, docker.PathStat, error) {
		if p != "/workspace/dist" {
			t.Errorf("copied %q", p)
		}
		return io.NopCloser(bytes.NewReader(tarOf(t,
			tar.Header{Name: "dist", Typeflag: tar.TypeDir}, tar.Header{Name: "dist/app", Typeflag: tar.TypeReg}))), docker.PathStat{Mode: os.ModeDir}, nil
	}
	dir := t.TempDir()
	h.act.onBuild = func(ctx context.Context, req BuildRequest) error { return req.AddFiles(ctx, dir) }
	run := h.start(h.save(`version: 1
name: ci
jobs:
  build:
    image: node:22
    checkout: false
    steps:
      - run: npm run build
      - uses: build
        with: { files: dist }
`), StartOptions{})
	run = h.until(run.ID, func(r store.PipelineRun) bool { return store.IsPipelineTerminal(r.Status) })
	if run.Status != store.PipelineStatusSucceeded {
		t.Fatalf("run %s: %s\n%s", run.Status, run.Reason, h.dump(run.ID))
	}
	st, err := os.Stat(filepath.Join(dir, "dist", "app"))
	if err != nil || st.Mode()&0o100 == 0 {
		t.Fatalf("dist/app = %v, %v; want an executable file", st, err)
	}
}

func TestExtractOver_NeverLeavesOrRedirects(t *testing.T) {
	outside := t.TempDir()
	newRepo := func() string {
		dir := t.TempDir()
		for _, d := range []string{".git", "dist"} {
			if err := os.Mkdir(filepath.Join(dir, d), 0o750); err != nil {
				t.Fatal(err)
			}
		}
		_ = os.WriteFile(filepath.Join(dir, "dist", "old"), []byte("old"), 0o600)
		_ = os.Symlink(outside, filepath.Join(dir, "out"))
		_ = os.Symlink(".git", filepath.Join(dir, "meta"))
		_ = os.Symlink(filepath.Join(outside, "target"), filepath.Join(dir, "file"))
		return dir
	}
	for name, h := range map[string]tar.Header{
		"through an outside symlink": {Name: "out/x", Typeflag: tar.TypeReg},
		"through a git symlink":      {Name: "meta/config", Typeflag: tar.TypeReg},
		"git metadata":               {Name: ".GIT/config", Typeflag: tar.TypeReg},
		"parent traversal":           {Name: "../x", Typeflag: tar.TypeReg},
		"link to an uncopied file":   {Name: "dist/l", Typeflag: tar.TypeLink, Linkname: ".git/config"},
		"file over a directory":      {Name: "dist", Typeflag: tar.TypeReg},
	} {
		if _, err := extractOver(newRepo(), bytes.NewReader(tarOf(t, h))); err == nil {
			t.Errorf("%s: extracted, want an error", name)
		}
	}
	dir := newRepo()
	// A repository symlink at the file's own path is replaced, not followed.
	n, err := extractOver(dir, bytes.NewReader(tarOf(t, tar.Header{Name: "file", Typeflag: tar.TypeReg}, tar.Header{Name: "dist/old", Typeflag: tar.TypeReg})))
	if err != nil || n != 2 {
		t.Fatalf("extract = %d, %v", n, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "dist", "old")); string(b) != "new dist/old" { //nolint:gosec // test path
		t.Errorf("dist/old = %q", b)
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Errorf("wrote outside the build directory: %v", left)
	}
}

func TestBuildStep_FilesValidation(t *testing.T) {
	for files, want := range map[string]string{
		"dist, bin/app":   "",
		"../x":            "leaves the workspace",
		".git/hooks":      "git metadata",
		"${{ inputs.p }}": "literal",
		" , ":             "no path",
	} {
		_, issues := Validate([]byte("version: 1\njobs:\n  b:\n    image: x\n    steps:\n      - run: make\n      - uses: build\n        with: { files: \"" + files + "\" }\n"))
		got := ""
		if len(issues) > 0 {
			got = issues[0].Message
		}
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("files %q: issue %q, want %q", files, got, want)
		}
	}
	if _, issues := Validate([]byte("version: 1\njobs:\n  b:\n    steps:\n      - uses: build\n        with: { files: dist }\n")); len(issues) == 0 {
		t.Error("files without a job image passed")
	}
}
