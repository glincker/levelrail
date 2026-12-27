// Package version holds the control plane's own build version, injected
// via -ldflags at release build time (see .github/workflows/release.yml).
package version

import (
	"regexp"
	"runtime/debug"
	"strings"
)

// Version is the running build's version string, e.g. "v1.2.3" for a
// tagged release. Defaults to "dev" for local and CI builds that don't
// pass -ldflags; a binary installed with `go install module@vX.Y.Z`
// takes its version from the embedded module info instead.
var Version = "dev"

func init() {
	if info, ok := debug.ReadBuildInfo(); ok {
		Version = resolve(Version, info.Main.Version)
	}
}

// commitSuffix matches a build stamped with a commit: -<sha>, -<n>-g<sha>, -dirty.
var commitSuffix = regexp.MustCompile(`-((\d+-g)?[0-9a-f]{7,40}(-dirty)?|dirty)$`)

// ImageTag is the published image tag for a build version: the release without
// its v, or "edge" for an unreleased build, which has no tag of its own.
// Per-commit dev builds (-dev.<sha>, -<sha>, git describe) are never published, so they pull edge too.
func ImageTag(v string) string {
	if v == "" || v == "dev" || strings.Contains(v, "-dev.") || commitSuffix.MatchString(v) {
		return "edge"
	}
	return strings.TrimPrefix(v, "v")
}

// resolve keeps an ldflags-injected version and only falls back to the
// module version when none was injected and the module version is a real
// one (go build in a checkout reports "(devel)").
func resolve(injected, module string) string {
	if injected != "dev" || module == "" || module == "(devel)" {
		return injected
	}
	return module
}

const maxServerVersionLen = 64

// CleanServer keeps only short printable ASCII so a hostile header or JSON body never reaches a file or a terminal.
func CleanServer(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > maxServerVersionLen {
		return ""
	}
	for i := 0; i < len(v); i++ {
		if v[i] < 0x21 || v[i] > 0x7e {
			return ""
		}
	}
	return v
}
