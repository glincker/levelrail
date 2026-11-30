package build

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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

// koGoTarget reports whether dir is a Go app ko can build with no Dockerfile, and the main package path inside it.
func koGoTarget(dir string) (string, bool) {
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return "", false
	}
	if _, err := os.Stat(filepath.Join(dir, "Dockerfile")); err == nil {
		return "", false
	}
	if hasMainPackage(dir) {
		return "", true
	}
	entries, err := os.ReadDir(filepath.Join(dir, "cmd"))
	if err != nil {
		return "", false
	}
	found := ""
	for _, e := range entries {
		if e.IsDir() && hasMainPackage(filepath.Join(dir, "cmd", e.Name())) {
			if found != "" {
				return "", false
			}
			found = "cmd/" + e.Name()
		}
	}
	return found, found != ""
}

func hasMainPackage(dir string) bool {
	files, err := fs.Glob(os.DirFS(dir), "*.go")
	if err != nil {
		return false
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f)) //nolint:gosec // files of the checked-out app source
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			if t := strings.TrimSpace(line); strings.HasPrefix(t, "package ") {
				if strings.Fields(t)[1] == "main" {
					return true
				}
				break
			}
		}
	}
	return false
}
