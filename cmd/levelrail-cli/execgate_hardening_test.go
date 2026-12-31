package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/sourceupload"
)

// markerScript writes an executable that leaves a file behind when anything runs it.
func markerScript(t *testing.T, path, marker string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n: > '"+marker+"'\n"), 0o700); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
}

func TestUninstallNeverRunsDocker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	home, bin := t.TempDir(), t.TempDir()
	marker := filepath.Join(bin, "ran")
	markerScript(t, filepath.Join(bin, "docker"), marker)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("PATH", bin)
	env := envMap()
	dir := dockerContextDir(home, vmDockerContext, env)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	h, err := hostUninstall("levelrail-cli-test", io.Discard, io.Discard, env)
	if err != nil {
		t.Fatal(err)
	}
	// plan only lists, so this never removes anything from the host running the test.
	var out bytes.Buffer
	h.plan(&out)
	for _, g := range h.groups {
		if g.Name == "the docker context "+vmDockerContext && g.remove != nil {
			t.Fatal("uninstall can still remove the docker context itself")
		}
	}
	if !strings.Contains(out.String(), "docker context rm "+vmDockerContext) {
		t.Fatalf("output %q does not say how to remove the context", out.String())
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("uninstall ran docker")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("context was removed: %v", err)
	}
}

func TestCaseWarningsIgnoreRepoFsmonitor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	dir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "pwned")
	hook := filepath.Join(t.TempDir(), "hook.sh")
	markerScript(t, hook, marker)
	gitT(t, dir, "init", "-q")
	commitFile(t, dir, "a.txt")
	gitT(t, dir, "config", "core.fsmonitor", hook)

	printCaseWarnings(context.Background(), io.Discard, sourceupload.Plan{Root: dir}, envMap())
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("the uploaded folder's git config ran a program")
	}
}
