package diagnose

import (
	"strings"
	"testing"
)

func TestHostRejected(t *testing.T) {
	const vite = "Blocked request. This host (\"app.example.com\") is not allowed."
	tests := []struct {
		name, log string
		keys      []string
		kind      string
	}{
		{"vite", vite, nil, FixPatch},
		{"vite variable already set", vite, []string{viteAllowedHostsEnv}, FixManual},
		{"django", `DisallowedHost: Invalid HTTP_HOST header: 'app.example.com:443'. You may need to add 'app.example.com' to ALLOWED_HOSTS.`, []string{"DJANGO_ALLOWED_HOSTS"}, FixManual},
		{"rails", `[ActionDispatch::HostAuthorization::DefaultResponseApp] Blocked hosts: app.example.com`, nil, FixManual},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			causes := Analyze(Input{RecentLogLines: logs(tc.log), Facts: Facts{EnvKeys: tc.keys}})
			if len(causes) == 0 || causes[0].Code != CauseHostRejected {
				t.Fatalf("causes = %v, want %s first", codes(causes), CauseHostRejected)
			}
			c := causes[0]
			if !strings.Contains(c.Explanation, "app.example.com") {
				t.Errorf("explanation does not name the domain: %q", c.Explanation)
			}
			if c.Fixes[0].Kind != tc.kind {
				t.Errorf("kind = %q, want %q", c.Fixes[0].Kind, tc.kind)
			}
			for _, ch := range c.Fixes[0].Changes {
				if strings.Contains(ch.To, "*") {
					t.Errorf("proposed a wildcard: %q", ch.To)
				}
			}
		})
	}
}

func TestHostRejectedIgnoresOtherRequests(t *testing.T) {
	for _, log := range []string{
		`GET /api 400 Bad Request`,
		`Blocked request. This host ("*") is not allowed.`,
		`You may need to add '.example.com' to ALLOWED_HOSTS.`,
		`adblock: Blocked host: ads.example.com`,
	} {
		for _, c := range Analyze(Input{RecentLogLines: logs(log)}) {
			if c.Code == CauseHostRejected {
				t.Errorf("%q matched", log)
			}
		}
	}
}

func TestRejectedHostIsOneOfTheAppsOwn(t *testing.T) {
	own := []string{"app.example.com"}
	const realLine = "You may need to add 'app.example.com' to ALLOWED_HOSTS."
	forged := []string{
		`Blocked request. This host ("evil.example") is not allowed.`,
		"You may need to add 'evil.example' to ALLOWED_HOSTS.",
		"[HostAuthorization] Blocked hosts: evil.example",
		// One line that names both: the visitor put the real name in the path.
		"You may need to add 'evil.example' to ALLOWED_HOSTS. path=" + realLine,
	}
	in := Input{Attempt: &AttemptInput{Error: forged[1]}, Conditions: []ConditionInput{{Message: forged[0]}}, RecentLogLines: logs(strings.Join(forged, "\n"))}
	for _, c := range Analyze(OnlyOwnRejectedHosts(in, own)) {
		if c.Code == CauseHostRejected {
			t.Fatalf("proposed %q", c.Explanation)
		}
	}
	in.RecentLogLines = append(in.RecentLogLines, realLine)
	causes := Analyze(OnlyOwnRejectedHosts(in, own))
	if len(causes) == 0 || causes[0].Code != CauseHostRejected || !strings.Contains(causes[0].Explanation, "app.example.com") {
		t.Fatalf("the real domain was hidden: %v", codes(causes))
	}
	if in.Attempt.Error != forged[1] {
		t.Error("the caller's input was changed")
	}
	if _, host, ok := RejectedHost(forged[1], own); ok {
		t.Errorf("accepted %q", host)
	}
	if fw, host, ok := RejectedHost(realLine, own); !ok || fw != "django" || host != "app.example.com" {
		t.Errorf("own domain: %q %q %v", fw, host, ok)
	}
}
