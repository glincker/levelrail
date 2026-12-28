package spec

import (
	"regexp"
	"strings"
)

// Fields another app's address can be referenced by.
const (
	AppRefURL         = "url"
	AppRefInternalURL = "internal_url"
)

// AppRefPattern matches a reference inside an env value: ${apps.<name>.url}.
var AppRefPattern = regexp.MustCompile(`\$\{apps\.([A-Za-z0-9][A-Za-z0-9_-]*)\.(url|internal_url)\}`)

// AppRefToken is the stored form of a reference; it resolves at container start.
func AppRefToken(app, field string) string { return "${apps." + app + "." + field + "}" }

// parseAppFrom reads { from: apps.<name>.url }.
func parseAppFrom(from string) (token string, ok bool) {
	// ref: e6d2830ea62e
	rest, ok := strings.CutPrefix(from, "apps.")
	if !ok {
		return "", false
	}
	app, field, ok := strings.Cut(rest, ".")
	token = AppRefToken(app, field)
	return token, ok && AppRefPattern.FindString(token) == token
}
