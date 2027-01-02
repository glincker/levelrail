package accesslog

import "testing"

func TestRedactSecretPath(t *testing.T) {
	for in, want := range map[string]string{
		"/api/v1/hooks/calendar/s3cret.ics":     "/api/v1/hooks/calendar/redacted",
		"/api/v1/hooks/./calendar//s3cret.ics":  "/api/v1/hooks/calendar/redacted",
		"/api/v1/hooks/deploy-log-share/s3cret": "/api/v1/hooks/deploy-log-share/redacted",
		"/api/v1/hooks/pipeline-status/s3cret":  "/api/v1/hooks/pipeline-status/redacted",
		"/api/v1/hooks/deploy/bh_1/s3cret":      "/api/v1/hooks/deploy/bh_1/redacted",
		"/api/v1/hooks/pipeline/p1/s3cret":      "/api/v1/hooks/pipeline/p1/redacted",
		"/api/v1/hooks/image-update/web/s3cret": "/api/v1/hooks/image-update/web/redacted",
		"/api/v1/hooks/pages/docs/s3cret":       "/api/v1/hooks/pages/docs/redacted",
		"/api/v1/hooks/internal-ca/s3cret/a":    "/api/v1/hooks/internal-ca/redacted",
		"/api/v1/hooks/stacks/web/sync":         "/api/v1/hooks/stacks/web/sync",
		"/api/v1/hooks/wake":                    "/api/v1/hooks/wake",
		"/api/v1/apps/web":                      "/api/v1/apps/web",
		"/api/v1/team-invites/s3cret":           "/api/v1/team-invites/redacted",
		"/api/v1/team-invites/accept":           "/api/v1/team-invites/accept",
		"/api/v1/heartbeat/s3cret":              "/api/v1/heartbeat/redacted",
		"/api/v1/heartbeat/s3cret/fail":         "/api/v1/heartbeat/redacted/fail",
		"/api/v1/auth/session-links/s3/consume": "/api/v1/auth/session-links/redacted/consume",
		"/api/v1/auth/session-links/preview":    "/api/v1/auth/session-links/preview",
	} {
		if got := RedactSecretPath(in); got != want {
			t.Errorf("RedactSecretPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactSecretPathHidesShareToken(t *testing.T) {
	for _, in := range []string{"/s/tok123", "//s/tok123", "/s/./tok123"} {
		if got := RedactSecretPath(in); got != "/s/redacted" {
			t.Errorf("RedactSecretPath(%q) = %q", in, got)
		}
	}
}
