package kodriver

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/build"
)

// mainPackage turns Request.Target into the package path ko builds: a path inside the context, "." by default.
func mainPackage(target string) (string, error) {
	t := strings.TrimSpace(target)
	if t == "" {
		return ".", nil
	}
	t = filepath.ToSlash(strings.TrimPrefix(t, "./"))
	if t == "" || strings.HasPrefix(t, "-") || !filepath.IsLocal(t) {
		return "", fmt.Errorf("%w: ko main package %q must be a path inside the context", build.ErrDriverUnsupported, target)
	}
	return "./" + t, nil
}

// splitTag turns an image tag into the repository ko publishes to and its tag, "latest" when none is given.
func splitTag(tag string) (repo, version string) {
	slash := strings.LastIndex(tag, "/")
	colon := strings.LastIndex(tag, ":")
	if colon > slash {
		return tag[:colon], tag[colon+1:]
	}
	return tag, "latest"
}

// buildArgv is the explicit argument list for `ko build`; the registry token is never in it.
func buildArgv(p plan, platform, pkg string) []string {
	argv := []string{"build", "--bare", "--sbom=none", "--platform", platform, "--tags", p.version}
	argv = append(argv, p.flags...)
	return append(argv, "--", pkg)
}
