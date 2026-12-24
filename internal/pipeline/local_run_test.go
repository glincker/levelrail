package pipeline

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestLocalWriteTreeExcludesSecretFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"main.go", ".env", ".env.example", "secrets.txt", "skip.log"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	o := LocalTree{Root: dir, Exclude: []string{"*.log"}, Skip: []string{filepath.Join(dir, "secrets.txt")}}
	if err := writeLocalTree(context.Background(), &buf, o); err != nil {
		t.Fatal(err)
	}
	var names []string
	tr := tar.NewReader(&buf)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == "link" && (h.Typeflag != tar.TypeSymlink || h.Size != 0) {
			t.Errorf("link followed: %+v", h)
		}
		names = append(names, h.Name)
	}
	if !slices.Equal(names, []string{".env.example", "link", "main.go"}) {
		t.Fatalf("copied %v", names)
	}
}

func TestLocalSecretReplacer(t *testing.T) {
	r := localSecretReplacer(map[string]string{"A": "hunter22", "B": "line-one\nline-two"})
	if got := r.Replace("hunter22 line-two"); got != "*** ***" {
		t.Fatal(got)
	}
}

type localFakeDocker struct{ LocalDocker }

func (localFakeDocker) Create(_ context.Context, s docker.ContainerSpec) (string, error) {
	return s.Name, nil
}
func (localFakeDocker) Start(context.Context, string) error { return nil }

// Only the job container gets the working tree, matched by the engine's own labels.
func TestLocalRuntimeCopiesIntoJobContainersOnly(t *testing.T) {
	e := New(Config{NamePrefix: "s"})
	rt := newLocalRuntime(localFakeDocker{}, "s")
	var copied []string
	rt.copyTree = func(_ context.Context, id, key string) error {
		copied = append(copied, id+" "+key)
		return nil
	}
	jr := &jobRun{e: e, jd: &Job{}, run: store.PipelineRun{ID: "r"}, row: store.PipelineJob{ID: "j", Key: "build"}}
	service := e.serviceLabels("r", "j")
	service[e.serviceLabel()] = "db"
	for _, spec := range []docker.ContainerSpec{jr.containerSpec("job"), {Name: "svc", Labels: service}} {
		id, err := rt.Create(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		if err := rt.Start(context.Background(), id); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(copied, []string{"job build"}) {
		t.Fatalf("copied into %v", copied)
	}
}

// Windows keeps no executable bit, so the copy must add it or "./build.sh" fails in the job.
func TestLocalWriteTreeKeepsScriptsExecutable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "build.sh"), []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // the test needs an executable file
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := writeLocalTree(context.Background(), &buf, LocalTree{Root: dir}); err != nil {
		t.Fatal(err)
	}
	h, err := tar.NewReader(&buf).Next()
	if err != nil {
		t.Fatal(err)
	}
	if h.Mode&0o100 == 0 {
		t.Errorf("%s mode = %o, want it executable", h.Name, h.Mode)
	}
}
