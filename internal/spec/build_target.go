package spec

import (
	"fmt"
	"regexp"
)

// maxBuildTargetLen bounds the stage name; the schema enforces the same limit.
const maxBuildTargetLen = 128

var buildTargetPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (b Build) validateBuildTarget(name string) error {
	// ref: 1bfe4ff34c57
	if b.Target == "" {
		return nil
	}
	if b.Type != BuildDockerfile {
		return fmt.Errorf("spec: service %q: build.target is only meaningful for build.type: dockerfile", name)
	}
	if len(b.Target) > maxBuildTargetLen || !buildTargetPattern.MatchString(b.Target) {
		return fmt.Errorf("spec: service %q: build.target %q is not a valid Dockerfile stage name", name, b.Target)
	}
	return nil
}
