// Package localbuild plans a build on the operator's own computer and prepares
// the saved image for upload to a server.
package localbuild

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Plan is the one command that builds a directory for a server's platform.
type Plan struct {
	// Builder is "docker" or "railpack".
	Builder string   `json:"builder"`
	Args    []string `json:"args"`
}

// ErrNoBuilder means the directory has no Dockerfile and railpack is missing.
var ErrNoBuilder = errors.New("no Dockerfile found: add one, pass --file, or install railpack to build without it")

// NewPlan picks the builder. lookPath is exec.LookPath.
func NewPlan(dir, dockerfile, platform, tag string, lookPath func(string) (string, error)) (Plan, error) {
	// ref: 28493b13a228
	if dockerfile == "" {
		if _, err := os.Stat(filepath.Join(dir, "Dockerfile")); err == nil {
			dockerfile = filepath.Join(dir, "Dockerfile")
		}
	}
	if dockerfile != "" {
		if _, err := os.Stat(dockerfile); err != nil {
			return Plan{}, fmt.Errorf("read %s: %w", dockerfile, err)
		}
		// Without provenance the save holds one image, which the server requires.
		return Plan{Builder: "docker", Args: []string{"docker", "buildx", "build", "--platform", platform, "--provenance=false", "--load", "-t", tag, "-f", dockerfile, dir}}, nil
	}
	if _, err := lookPath("railpack"); err != nil {
		return Plan{}, ErrNoBuilder
	}
	return Plan{Builder: "railpack", Args: []string{"railpack", "build", "--platform", platform, "--name", tag, dir}}, nil
}
