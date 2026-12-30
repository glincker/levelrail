package diagnose

import (
	"strings"
	"testing"
)

func TestCSRFOriginPatchUsesOnlyTheVerifiedDomain(t *testing.T) {
	const django = "Forbidden (Origin checking failed - https://evil.example does not match any trusted origins.)"
	const svelte = "Cross-site POST form submissions are forbidden"
	const verified = "https://app.example.com"
	cases := []struct {
		name, log, field string
		facts            Facts
	}{
		{"django", django, "env.CSRF_TRUSTED_ORIGINS", Facts{VerifiedOrigin: verified}},
		{"sveltekit", svelte, "env.ORIGIN", Facts{VerifiedOrigin: verified}},
		{"no domain", django, "", Facts{}},
		{"already set", svelte, "", Facts{VerifiedOrigin: verified, EnvKeys: []string{"ORIGIN"}}},
		{"set in shared env", svelte, "", Facts{VerifiedOrigin: verified, SharedEnvKeys: []string{"ORIGIN"}}},
		{"rails", "HTTP Origin header (https://evil.example) didn't match request.base_url (http://x)", "", Facts{VerifiedOrigin: verified}},
		{"next", "x-forwarded-host header with value a does not match origin header with value b", "", Facts{VerifiedOrigin: verified}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := Input{RecentLogLines: logs(tc.log), Facts: tc.facts}
			c := findCause(ApplyHostFacts(Diagnose(in), in).Causes, CauseCSRFOriginRefused)
			if c == nil {
				t.Fatal("missing cause")
			}
			fix := c.Fixes[0]
			if tc.field == "" {
				if fix.Kind != FixManual {
					t.Fatalf("got %+v", fix)
				}
				return
			}
			if fix.Kind != FixPatch || len(fix.Changes) != 1 || fix.Changes[0] != (Change{Field: tc.field, To: verified}) {
				t.Fatalf("got %+v", fix)
			}
			if strings.Contains(fix.Label+fix.Hint, "evil.example") {
				t.Error("the caller's origin must not be proposed")
			}
		})
	}
}

func TestReadOnlyFixNamesTheVolumeCommand(t *testing.T) {
	cases := []struct{ path, dir, command string }{
		{"/app/data/x.db", "/app/data", "apps volumes attach web --name data --path /app/data"},
		{"/var/lib/My_Cache.d/x", "/var/lib/My_Cache.d", "--name my-cache-d --path"},
		{"/srv/2024/x", "/srv/2024", "--name data-2024 --path"},
		{"/app/$(id)/x", "/app/$(id)", ""},
		{"/x.db", "", ""},
		{"relative/x.db", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			c := ruleReadOnlyFilesystem(Input{ServiceName: "web"}, []line{{source: "logs", text: "Read-only file system: '" + tc.path + "'"}})
			fix := c.Fixes[0]
			var dir string
			if len(fix.Changes) == 1 {
				dir = fix.Changes[0].To
			}
			if fix.Kind != FixManual || dir != tc.dir {
				t.Errorf("got %+v", fix)
			}
			if tc.command == "" && strings.Contains(fix.Hint, "volumes attach") {
				t.Errorf("unexpected command: %q", fix.Hint)
			}
			if !strings.Contains(fix.Hint, tc.command) {
				t.Errorf("%q lacks %q", fix.Hint, tc.command)
			}
		})
	}
}

func TestImagePullHintNamesRegistryLogin(t *testing.T) {
	const command = "apps registry-login web --username"
	for msg, want := range map[string]bool{
		"pull image: toomanyrequests: rate limit reached":                                                 true,
		"pull image: unauthorized: authentication required":                                               true,
		"pull image: manifest unknown":                                                                    false,
		"Error response from daemon: error from registry: denied":                                         true,
		`pull image: Head "https://ghcr.io/v2/a/b/manifests/1": denied (no registry credential was sent)`: true,
	} {
		in := Input{ServiceName: "web", Attempt: &AttemptInput{Status: "failed", Error: msg}}
		c := findCause(Diagnose(in).Causes, CauseImagePullFailed)
		if c == nil {
			t.Fatalf("%q: missing cause", msg)
		}
		if got := strings.Contains(c.Fixes[0].Hint, command); got != want {
			t.Errorf("%q: hint %q", msg, c.Fixes[0].Hint)
		}
		if strings.Contains(c.Fixes[0].Hint, "USER") {
			t.Errorf("%q: hint keeps a bare placeholder: %q", msg, c.Fixes[0].Hint)
		}
	}
}
