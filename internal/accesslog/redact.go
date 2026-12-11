package accesslog

import (
	pathpkg "path"
	"strings"
)

const hooksPrefix = "/api/v1/hooks/"

// secretHooks maps a hook kind to how many segments after it are safe to keep.
var secretHooks = map[string]int{
	"calendar": 0, "deploy-log-share": 0, "pipeline-status": 0,
	"deploy": 1, "image-update": 1, "pages": 1, "pipeline": 1,
}

// RedactSecretPath hides the secret carried in a hook URL before the path is logged, counted or exported.
func RedactSecretPath(raw string) string {
	// ref: c5003ea5700a
	if raw == "" {
		return raw
	}
	// Clean first so /hooks/./pages/x/secret and doubled slashes cannot dodge the match.
	rest, ok := strings.CutPrefix(pathpkg.Clean(raw), hooksPrefix)
	if !ok {
		return raw
	}
	kind, tail, found := strings.Cut(rest, "/")
	keep, secret := secretHooks[kind]
	if !secret || !found {
		return raw
	}
	out := hooksPrefix + kind + "/"
	if keep == 1 {
		name, _, _ := strings.Cut(tail, "/")
		out += name + "/"
	}
	return out + "redacted"
}
