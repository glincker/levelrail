package build

import (
	"context"
	"errors"
	"fmt"
	"go/build/constraint"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

const driverKo = "ko"

// DriverUnsupportedHint says which setting to change after a driver refusal, empty for any other error.
func DriverUnsupportedHint(err error, driver string) string {
	if !errors.Is(err, ErrDriverUnsupported) {
		return ""
	}
	return fmt.Sprintf("the %s build driver refused this app; to build it with the default engine set build.driver to buildkit (levelrail-cli builds drivers set buildkit)", driver)
}

// withDriverHint appends the switch hint to a driver refusal so the failure names the setting.
func (r *Router) withDriverHint(err error) error {
	if err == nil || r.local == nil {
		return err
	}
	if h := DriverUnsupportedHint(err, r.local.Describe().Name); h != "" && !strings.Contains(err.Error(), "build.driver") {
		return fmt.Errorf("%w (%s)", err, h)
	}
	return err
}

// maxGoSniffBytes bounds how much of one source file is read to find its package clause.
const maxGoSniffBytes = 64 << 10

// koGoTarget reports whether dir is a Go app ko can build with no Dockerfile, and the main package path inside it.
// It reads through os.Root and accepts only regular files, so repo symlinks, FIFOs and devices are never followed.
func koGoTarget(ctx context.Context, dir string) (string, bool) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", false
	}
	defer func() { _ = root.Close() }()
	if !isRegular(root, "go.mod") {
		return "", false
	}
	if _, err := root.Lstat("Dockerfile"); err == nil {
		return "", false
	}
	if hasMainPackage(ctx, root, ".") {
		return "", true
	}
	if fi, err := root.Lstat("cmd"); err != nil || !fi.IsDir() {
		return "", false
	}
	entries, err := fs.ReadDir(root.FS(), "cmd")
	if err != nil {
		return "", false
	}
	found := ""
	for _, e := range entries {
		if ctx.Err() != nil {
			return "", false
		}
		if e.Type().IsDir() && hasMainPackage(ctx, root, "cmd/"+e.Name()) {
			if found != "" {
				return "", false
			}
			found = "cmd/" + e.Name()
		}
	}
	return found, found != ""
}

func isRegular(root *os.Root, name string) bool {
	fi, err := root.Lstat(name)
	return err == nil && fi.Mode().IsRegular()
}

func hasMainPackage(ctx context.Context, root *os.Root, rel string) bool {
	entries, err := fs.ReadDir(root.FS(), rel)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return false
		}
		name := e.Name()
		if !e.Type().IsRegular() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if fileIsMain(root, path.Join(rel, name)) {
			return true
		}
	}
	return false
}

// fileIsMain reads the head of one regular file and reports a "package main" clause that is not excluded by //go:build ignore.
func fileIsMain(root *os.Root, name string) bool {
	if !isRegular(root, name) {
		return false
	}
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head, err := io.ReadAll(io.LimitReader(f, maxGoSniffBytes))
	if err != nil {
		return false
	}
	inBlock := false
	for _, line := range strings.Split(string(head), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case inBlock:
			inBlock = !strings.Contains(t, "*/")
		case t == "":
		case strings.HasPrefix(t, "/*"):
			inBlock = !strings.Contains(t, "*/")
		case strings.HasPrefix(t, "//"):
			if constraint.IsGoBuild(t) {
				if expr, err := constraint.Parse(t); err == nil && !expr.Eval(func(tag string) bool { return tag != "ignore" }) {
					return false
				}
			}
		case strings.HasPrefix(t, "package "):
			fields := strings.Fields(t)
			return len(fields) > 1 && fields[1] == "main"
		default:
			return false
		}
	}
	return false
}
