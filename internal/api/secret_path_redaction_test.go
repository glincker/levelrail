package api

import (
	"regexp"
	"strings"
	"testing"
)

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

func TestSecretPathParamsAreRedacted(t *testing.T) {
	// This {secret} is the name of a pull secret, not a credential.
	named := map[string]bool{"/api/v1/clusters/{name}/pull-secrets/{secret}": true}
	const value = "s3cretvalue"
	checked := 0
	for _, route := range openAPIRoutes {
		if named[route.Path] || (!strings.Contains(route.Path, "{token}") && !strings.Contains(route.Path, "{secret}")) {
			continue
		}
		path := pathParam.ReplaceAllStringFunc(route.Path, func(p string) string {
			if p == "{token}" || p == "{secret}" {
				return value
			}
			return "x1"
		})
		checked++
		if got := loggablePath(path); strings.Contains(got, value) {
			t.Errorf("%s %s: loggablePath returned %q", route.Method, route.Path, got)
		}
		if got := auditRequestPath(path); strings.Contains(got, value) {
			t.Errorf("%s %s: auditRequestPath returned %q", route.Method, route.Path, got)
		}
	}
	if checked == 0 {
		t.Fatal("no routes with a secret path parameter were checked")
	}
}
