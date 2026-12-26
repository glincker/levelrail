package diagnose

import (
	"fmt"
	"strings"
	"testing"
)

func TestPackageLogin(t *testing.T) {
	tests := []struct{ name, log string }{
		{"npm", `npm ERR! 401 Unauthorized - GET https://bot:s3cr3t@npm.example.com/@acme%2fui?t=s3cr3t`},
		{"pnpm", `ERR_PNPM_FETCH_403  GET https://npm.example.com/@acme%2fui: Forbidden - 403`},
		{"yarn", `error An unexpected error occurred: "https://npm.example.com/ui: Request failed \"401 Unauthorized\"".`},
		{"pip", `ERROR: HTTP error 401 while getting x. 401 Error, Credentials not correct for https://bot:s3cr3t@npm.example.com/simple/x/`},
		{"uv", `HTTP status client error (401 Unauthorized) for url (https://npm.example.com/simple/x/)`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			causes := Analyze(Input{RecentLogLines: logs(tc.log), Facts: Facts{BuildFailed: true}})
			if len(causes) == 0 || causes[0].Code != CausePackageLoginRefused {
				t.Fatalf("causes = %v, want %s first", codes(causes), CausePackageLoginRefused)
			}
			c := causes[0]
			if !strings.Contains(c.Explanation, "npm.example.com") {
				t.Errorf("explanation does not name the registry: %q", c.Explanation)
			}
			if all := fmt.Sprintf("%+v", c); strings.Contains(all, "s3cr3t") || strings.Contains(all, "bot:") {
				t.Errorf("cause leaks a login: %s", all)
			}
		})
	}
}

func TestPackageLoginIgnoresOtherFailures(t *testing.T) {
	for _, log := range []string{
		`npm ERR! 404 Not Found - GET https://registry.npmjs.org/nope`,
		`403 Client Error: Forbidden for url: https://example.com/data.zip`,
		`unauthorized: authentication required`,
	} {
		for _, c := range Analyze(Input{RecentLogLines: logs(log), Facts: Facts{BuildFailed: true}}) {
			if c.Code == CausePackageLoginRefused {
				t.Errorf("%q matched", log)
			}
		}
	}
}
