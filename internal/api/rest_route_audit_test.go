package api

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// restMutatingDeclRe is a deliberately looser net than restRouteDeclRe: it
// proves the strict scanner did not silently stop seeing routes, without a pinned total.
var restMutatingDeclRe = regexp.MustCompile(`mux\.Handle(?:Func)?\("(?:POST|PUT|PATCH|DELETE)\s`)

var restRouteDeclRe = regexp.MustCompile(`mux\.Handle(?:Func)?\("(POST|PUT|PATCH|DELETE)\s*([^"]*)"(?:\s*\+\s*(\w+)(?:\s*\+\s*"([^"]*)")?)?,\s*(.*)$`)

var (
	restAbilityRe     = regexp.MustCompile(`require(?:AbilityForResource|AbilityForDatabase|AbilityForBranch|AbilityDecided|Ability|AssetBucket)\((\w+)`)
	restLokiWrapRe    = regexp.MustCompile(`\bwrap\(`)
	restDynamicPathes = map[string]string{
		"POST <base>/query":       "/api/v1/loki/query",
		"POST <base>/query_range": "/api/v1/loki/query_range",
	}
)

// requireCloudAccess rides requireAbilityDecided at write:sensitive for every action above view.
var restCloudAccessRe = regexp.MustCompile(`requireCloudAccess\(\w+,\s*"(?:share|operate|manage_budget|build|delete|view_spend)"`)

// requireCloudflareAccess gates every action above view at write or higher.
var restCloudflareAccessRe = regexp.MustCompile(`requireCloudflareAccess\(store\.CloudflareAction(?:DNSWrite|TunnelsWrite|EdgeWrite|R2Write|AccessWrite|WorkersWrite)`)

type restRoute struct {
	key, path, ability string
}

func parenBalance(s string) int {
	return strings.Count(s, "(") - strings.Count(s, ")")
}

// loadRESTMutatingRoutes reads the router's own registrations so the
// ability each route is gated at comes from source, not a copy.
func loadRESTMutatingRoutes(t *testing.T) []restRoute {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("glob api sources: %v", err)
	}
	var routes []restRoute
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f) //nolint:gosec // package-local glob
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(src), "\n")
		for i, line := range lines {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			m := restRouteDeclRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			rest := m[5]
			// A registration split over lines keeps its wrapper on the next ones.
			for j := i + 1; j < len(lines) && j < i+4 && parenBalance(rest) > 0; j++ {
				rest += " " + strings.TrimSpace(lines[j])
			}
			key := m[1] + " " + m[2]
			path := m[2]
			if m[3] != "" {
				key = m[1] + " <" + m[3] + ">" + m[4]
				path = "/dynamic" + m[4]
				if resolved, ok := restDynamicPathes[key]; ok {
					path = resolved
				}
			}
			ability := ""
			if am := restAbilityRe.FindStringSubmatch(rest); am != nil {
				ability = am[1]
				if ability == "AbilityRead" {
					ability = AbilityRead
				}
			} else if restCloudAccessRe.MatchString(rest) || restCloudflareAccessRe.MatchString(rest) {
				ability = AbilityWriteSensitive
			} else if f == "loki.go" && restLokiWrapRe.MatchString(rest) {
				ability = AbilityRead
			}
			routes = append(routes, restRoute{key: key, path: path, ability: ability})
		}
	}
	return routes
}

func restExemptionSet(groups map[string][]string) map[string]string {
	out := map[string]string{}
	for reason, keys := range groups {
		for _, k := range keys {
			out[k] = reason
		}
	}
	return out
}

// Routes that need no audit_log row; each group states why, checked against its handler.
var restExemptions = restExemptionSet(map[string][]string{
	"one-time share open, audited through auditSecretShare as secret_share.read without the token": {"POST /s/{token}"},
	"pipeline edit, rewrites a posted definition and persists nothing":                             {"POST /api/v1/pipelines/edit"},
	"pipeline graph, computes edges of a posted definition and persists nothing":                   {"POST /api/v1/pipelines/graph"},
	"the caller's own saved activity view filter, a personal UI preference that changes nothing shared": {
		"POST /api/v1/cloudflare/activity/filters",
		"DELETE /api/v1/cloudflare/activity/filters/{id}",
	},
	"personal preference": {
		"POST /api/v1/me/quickstart/skip",
		"POST /api/v1/me/quickstart/unskip",
		"POST /api/v1/me/quickstart/dismiss",
		"POST /api/v1/me/quickstart/reset",
	},
	"dry run of a bulk sleep or wake, persists nothing":                      {"POST /api/v1/sleep/bulk/plan"},
	"retention preview, lists what a prune would delete and deletes nothing": {"POST /api/v1/apps/{name}/volumes/{volume}/backup-policy/preview"},
	"action link inspect, verifies a signed token and changes nothing":       {"POST /api/v1/apps/{name}/action-links/inspect"},
	"volume grow check, compares a size with free disk and changes nothing":  {"POST /api/v1/apps/{name}/volumes/{volume}/growth-check"},
	"public webhook or ingest authenticated by its own token, signature or DSN, not an operator mutation": {
		"POST /api/v1/hooks/image-update/{name}/{token}",
		"POST /api/v1/hooks/pipeline/{id}/{token}",
		// Signed, rate limited and stored per delivery: auditing each hit would flood the log.
		"POST /api/v1/hooks/inbox/{id}/{token}",
		"POST /api/v1/webhooks/github/{name}",
		"POST /api/v1/github-app/webhook",
		"POST /api/v1/hooks/stacks/{name}/sync",
		"POST /api/v1/hooks/stacks/{name}/refresh",
		"POST /api/v1/hooks/proxy-repos/{name}",
		"POST /api/v1/webhooks/functions/{name}",
		"POST /api/v1/webhooks/slack/interactions",
		"POST /api/v1/webhooks/discord/interactions",
		"POST /api/v1/git/{repo}/git-receive-pack",
		"POST /api/v1/otlp/v1/traces",
		"POST /api/v1/otlp/v1/logs",
		"POST /api/v1/otlp/v1/metrics",
		// High-volume per-app-key beacon, rate limited: auditing each hit would flood the log.
		"POST /api/v1/vitals/{app}",
		"POST /api/v1/sentry/api/{project}/envelope/",
		"POST /api/v1/sentry/api/{project}/store/",
		"POST /api/v1/forms/{app}/{name}",
		"POST /public/status/subscribe",
		"POST /public/status/subscribe/confirm",
		"POST /api/v1/heartbeat/{token}",
		"POST /api/v1/heartbeat/{token}/{signal}",
		"PUT /api/v1/function-kv/entry",
		"DELETE /api/v1/function-kv/entry",
		"POST <unsubscribePath>",
	},
	"setup-token gated read of the operator's own bucket before any account exists; changes nothing": {
		"POST /api/v1/setup/restore-preflight",
	},
	"unauthenticated demo endpoint with no platform state": {
		"POST /api/v1/demo/session",
		"POST /api/v1/demo/cta",
	},
	"OAuth grant lifecycle audited inside the handler (mcp.oauth.* rows); the token endpoint is pre-auth": {
		"POST /oauth/token",
		"POST /api/v1/mcp/oauth/consent/{id}/approve",
		"POST /api/v1/mcp/oauth/consent/{id}/deny",
	},
	"pre-auth credential flow; sign-in outcomes land in the account event feed": {
		"POST /api/v1/auth/login",
		"POST /api/v1/auth/register",
		"POST /api/v1/auth/forgot-password",
		"POST /api/v1/auth/reset-password",
		"POST /api/v1/auth/login-approval/poll",
		"POST /api/v1/auth/device/start",
		"POST /api/v1/auth/device/token",
		"POST /api/v1/auth/session-links/consume",
		"POST /api/v1/auth/session-links/preview",
		"POST /api/v1/auth/login-links/redeem",
		"POST /api/v1/invites/preview",
		"POST /api/v1/auth/cli-pairing/redeem",
		"POST /api/v1/auth/2fa/verify",
		"POST /api/v1/auth/passkey-login/begin",
		"POST /api/v1/auth/passkey-login/finish",
		"POST /api/v1/mobile/pair",
		"POST /api/v1/peer-backups/pair",
		"POST /api/v1/auth/saml/{id}/acs",
	},
	"handler writes its own audit_log row (recordAudit or sign-in audit helper)": {
		"POST /api/v1/calendar-feed",
		"DELETE /api/v1/calendar-feed",
		"POST /api/v1/auth/login-code/request",
		"POST /api/v1/auth/login-code/redeem",
		"PUT /api/v1/auth/password",
		"POST /api/v1/auth/cli-pairing",
		"POST /api/v1/auth/tokens",
		"DELETE /api/v1/auth/tokens/{id}",
		"POST /api/v1/auth/tokens/{id}/rotate",
		"PUT /api/v1/auth/tokens/{id}/networks",
		"POST /api/v1/tokens/bulk-revoke",
		// Audited inside the handler (tokens.sweep_revoke), one row per revoked token.
		"POST /api/v1/tokens/sweep",
		"POST /api/v1/hooks/deploy/{id}/{token}",
		// Audited inside the handler (static_site.hook_triggered), secret redacted from the path.
		"POST /api/v1/hooks/pages/{site}/{secret}",
		"POST /api/v1/auth/step-up/passkey/finish",
		"POST /api/v1/auth/step-up",
		"POST /api/v1/auth/sign-in-requests/codes/{id}/reveal",
		"POST /api/v1/auth/sign-in-requests/codes/{id}/deny",
		"POST /api/v1/auth/login-approvals/{id}/approve",
		"POST /api/v1/auth/login-approvals/{id}/deny",
		"DELETE /api/v1/auth/trusted-devices/{id}",
		"DELETE /api/v1/security/sessions/{id}",
		"POST /api/v1/security/sessions/revoke-others",
		"POST /api/v1/security/sessions/revoke-all",
		"PUT /api/v1/security/session-policy/instance",
		"POST /api/v1/auth/session/extend",
		"POST /api/v1/auth/session/remember",
		"PUT /api/v1/security/account",
		"DELETE /api/v1/mobile/devices/{id}",
		"POST /mcp",

		"POST /api/v1/ci/oidc-exchange",
		"POST /api/v1/auth/sign-in-alert/disown",
		"POST /api/v1/scim/v2/Users",
		"PUT /api/v1/scim/v2/Users/{id}",
		"PATCH /api/v1/scim/v2/Users/{id}",
		"DELETE /api/v1/scim/v2/Users/{id}",
		"POST /api/v1/scim/v2/Groups",
		"PUT /api/v1/scim/v2/Groups/{id}",
		"PATCH /api/v1/scim/v2/Groups/{id}",
		"DELETE /api/v1/scim/v2/Groups/{id}",
	},
	"read-gated preview, lint, plan or probe that persists nothing; the ability gate is the only control": {
		"POST /api/v1/apply/plan",
		"POST /api/v1/apps/{name}/budget/dry-run",
		"POST /api/v1/apps/{name}/domains/{domain}/doctor",
		"POST /api/v1/apps/{name}/domains/{domain}/policies/preview",
		"POST /api/v1/apps/{name}/exposure/check",
		"POST /api/v1/apps/{name}/exposure/preview",
		"POST /api/v1/apps/{name}/git-source/affected",
		"POST /api/v1/apps/{name}/health/discover",
		"POST /api/v1/apps/{name}/log-pipeline/preview",
		"POST /api/v1/apps/{name}/env/contract/check",
		"POST /api/v1/apps/{name}/preflight",
		"POST /api/v1/apps/{name}/static-routes/lint",
		"POST /api/v1/apps/{name}/static-routes/test",
		"POST /api/v1/apps/{name}/validate-spec",
		"POST /api/v1/costs/budgets/{id}/dry-run",
		"POST /api/v1/deploy-policies/check",
		"POST /api/v1/app-types/{name}/check",
		"POST /api/v1/mail/dns/plan",
		"POST /api/v1/database-migrations/lint",
		"POST /api/v1/docker/lint",
		"POST /ofrep/v1/evaluate/flags/{key}",
		"POST /ofrep/v1/evaluate/flags",
		"POST /api/v1/domains/{domain}/diagnose",
		"POST /api/v1/domains/{domain}/dns-check",
		"POST /api/v1/fixes/{id}/preview",
		"POST /api/v1/iam/policies/validate",
		"POST /api/v1/iam/policy-templates/{id}/render",
		"POST /api/v1/iam/preview",
		"POST /api/v1/iam/resources/match",
		"POST /api/v1/maintenance/preview",
		"POST /api/v1/scheduled-maintenance/plan",
		"POST /api/v1/models/fit",
		"POST /api/v1/models/preflight",
		"POST /api/v1/network-shares/{id}/test",
		"POST /api/v1/pipelines/filters",
		"POST /api/v1/pipelines/validate",
		"POST /api/v1/project-templates/{id}/render",
		"POST /api/v1/service-templates/validate",
		"POST /api/v1/prometheus/read",
		"POST /api/v1/stacks/{name}/plan",
		"POST /api/v1/system/doctor/checks/{id}/run",
		"POST /api/v1/auth/step-up/passkey/begin",
	},
	"audited inside the handler or by accountEventMiddleware (account.* rows), which this route scan cannot see": {
		"PATCH /api/v1/auth/profile",
		"POST /api/v1/auth/sessions/revoke-others",
		"POST /api/v1/auth/2fa/setup",
		"POST /api/v1/auth/2fa/confirm",
		"POST /api/v1/auth/2fa/disable",
		"POST /api/v1/auth/2fa/recovery-codes/regenerate",
		"POST /api/v1/auth/passkeys/register/begin",
		"POST /api/v1/auth/passkeys/register/finish",
		"DELETE /api/v1/auth/passkeys/{id}",
		"PATCH /api/v1/auth/passkeys/{id}",
		"POST /api/v1/invites/accept",
		"POST /api/v1/team-invites/accept",
		"DELETE /api/v1/auth/account",
		"DELETE /api/v1/auth/link/{provider}",
		"POST /api/v1/auth/oauth/{provider}/link/start",
		"POST /api/v1/auth/email-change",
		"POST /api/v1/auth/email-change/confirm",
		"POST /api/v1/auth/export",
		"PUT /api/v1/auth/preferences",
		"PUT /api/v1/account/avatar",
		"POST /api/v1/account/avatar/import",
		"DELETE /api/v1/account/avatar",
		"PUT /api/v1/me/onboarding",
		"POST /api/v1/me/onboarding/reset",
		"PUT /api/v1/me/preferences/appearance",
		"DELETE /api/v1/me/preferences/appearance",
		"PUT /api/v1/me/preferences/ui-mode",
		"DELETE /api/v1/me/preferences/ui-mode",
		"PUT /api/v1/me/preferences/layout",
		"DELETE /api/v1/me/preferences/layout",
		"PUT /api/v1/me/preferences/view-mode",
		"DELETE /api/v1/me/preferences/view-mode",
		"PUT /api/v1/me/preferences/template-favorites",
		"PUT /api/v1/me/preferences/push",
		"DELETE /api/v1/teams/{id}/members/me",
	},
	"audited inside the handler by its own agent.* or sign-in link row, which this route scan cannot see": {
		"POST /api/v1/agents",
		"POST /api/v1/agents/{id}/production",
		"POST /api/v1/agents/{id}/resume",
		"POST /api/v1/agents/{id}/revoke",
		"POST /api/v1/agents/{id}/suspend",
		"POST /api/v1/agents/{id}/token",
		"PUT /api/v1/agents/{id}/budget",
		"POST /api/v1/auth/sign-in-links",
		"POST /api/v1/agents/sign-in/start",
		"POST /api/v1/agents/sign-in/token",
		"POST /api/v1/agents/sign-in/requests/{user_code}/approve",
		"POST /api/v1/agents/sign-in/requests/{user_code}/deny",
	},
	"audited inside the handler by its own lifecycle row (device login, CI exchange)": {
		"POST /api/v1/auth/device/{user_code}/approve",
		"POST /api/v1/auth/device/{user_code}/deny",
		"POST /api/v1/ci/stack-oidc-exchange",
	},
	"per-user UI state or notification preference, no shared platform state": {
		"POST /api/v1/attention/dismiss",
		"POST /api/v1/announcements/{id}/read",
		"POST /api/v1/announcements/{id}/dismiss",
		"POST /api/v1/announcements/{id}/snooze",
		"POST /api/v1/settings/push-subscriptions",
		"DELETE /api/v1/settings/push-subscriptions",
		"DELETE /api/v1/settings/push-subscriptions/{id}",
		"POST /api/v1/auth/logout",
	},
	"public browser CSP report: no actor, rate limited, kept in memory only": {"POST /api/v1/csp-report"},
	"the caller's own app follow, audited by recordAccountAction":            {"PUT /api/v1/apps/{name}/follow", "DELETE /api/v1/apps/{name}/follow"},
	"secret request fill, audited by auditSecretShare without the token":     {"POST /public/secret-requests/{token}"},
	"token confirm setting, audited by saveActionAudit":                      {"PUT /api/v1/auth/tokens/{id}/confirm"},
})

// Real mutating routes with no audit_log row today. Do not add here to silence a new route.
var restKnownAuditGaps = restExemptionSet(map[string][]string{})

func TestRESTMutatingRoutesAreAudited(t *testing.T) {
	routes := loadRESTMutatingRoutes(t)
	var unaudited, stale []string
	seen := map[string]bool{}
	for _, r := range routes {
		seen[r.key] = true
		if r.ability != "" && RouteAudited(strings.Fields(r.key)[0], r.path, r.ability) {
			continue
		}
		if _, ok := restExemptions[r.key]; ok {
			continue
		}
		if _, ok := restKnownAuditGaps[r.key]; ok {
			continue
		}
		unaudited = append(unaudited, r.key)
	}
	for _, m := range []map[string]string{restExemptions, restKnownAuditGaps} {
		for k := range m {
			if !seen[k] {
				stale = append(stale, k)
			}
		}
	}
	sort.Strings(unaudited)
	sort.Strings(stale)
	if len(unaudited) > 0 {
		t.Errorf("mutating routes that are not audited and not exempt:\n  %s\nGate each with rt.requireAbility* at a non-read ability, call recordAudit in the handler, "+
			"or add the exact key to restExemptions in rest_route_audit_test.go with a reason. Re-run: go test ./internal/api -run TestRESTMutatingRoutesAreAudited",
			strings.Join(unaudited, "\n  "))
	}
	if len(stale) > 0 {
		t.Errorf("exemption entries match no route. Fix: remove them from restExemptions in rest_route_audit_test.go, then run: go test ./internal/api -run TestRESTMutatingRoutesAreAudited\n  %s", strings.Join(stale, "\n  "))
	}
	for k, r := range restExemptions {
		if strings.TrimSpace(r) == "" {
			t.Errorf("exemption %q has no reason", k)
		}
		if _, dup := restKnownAuditGaps[k]; dup {
			t.Errorf("%q is in both exemptions and known gaps", k)
		}
	}
	assertAccountEventGroupCovered(t)
	if n := countRESTMutatingDecls(t); len(routes) != n {
		t.Errorf("scanner parsed %d non-GET routes but source declares %d: restRouteDeclRe no longer matches a registration style", len(routes), n)
	}
	if len(restKnownAuditGaps) != 0 {
		t.Errorf("%d known audit gaps: a new gap must not be added silently, fix the route instead", len(restKnownAuditGaps))
	}
}

func countRESTMutatingDecls(t *testing.T) int {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f) //nolint:gosec // package-local glob
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(src), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "//") && restMutatingDeclRe.MatchString(line) {
				n++
			}
		}
	}
	return n
}

// Routes in the account-audit exemption group that write their row from the handler, not the middleware.
var restHandlerAuditedAccountRoutes = map[string]string{
	"POST /api/v1/auth/2fa/setup":                   "begin step, no account change to record",
	"POST /api/v1/auth/passkeys/register/begin":     "begin step, the finish route is audited",
	"POST /api/v1/invites/accept":                   "recordAuthAudit in acceptInvite",
	"POST /api/v1/team-invites/accept":              "recordAuthAudit in acceptTeamInvite",
	"DELETE /api/v1/auth/account":                   "recordAccountAction in account_delete.go",
	"DELETE /api/v1/auth/link/{provider}":           "recordAccountAction in account_link.go",
	"POST /api/v1/auth/oauth/{provider}/link/start": "begin step, the callback records account.provider_linked",
	"POST /api/v1/auth/email-change":                "recordAccountAction in account_email.go",
	"POST /api/v1/auth/email-change/confirm":        "recordAccountAction in account_email.go",
	"POST /api/v1/auth/export":                      "recordAccountAction in account_export.go",
	"PUT /api/v1/auth/preferences":                  "recordAccountAction in account_preferences.go",
	"POST /api/v1/account/avatar/import":            "recordAccountAction in profile_images.go",
	"PUT /api/v1/account/avatar":                    "recordAccountAction in profile_images.go",
	"DELETE /api/v1/account/avatar":                 "recordAccountAction in profile_images.go",
	"DELETE /api/v1/teams/{id}/members/me":          "recordAuthAudit in team_members.go",
	"PUT /api/v1/me/onboarding":                     "recordAccountAction in me_onboarding.go",
	"POST /api/v1/me/onboarding/reset":              "recordAccountAction in me_onboarding.go",
	"PUT /api/v1/me/preferences/appearance":         "recordAccountAction in me_preferences.go",
	"DELETE /api/v1/me/preferences/appearance":      "recordAccountAction in me_preferences.go",
	"PUT /api/v1/me/preferences/ui-mode":            "recordAccountAction in me_ui_mode.go",
	"DELETE /api/v1/me/preferences/ui-mode":         "recordAccountAction in me_ui_mode.go",
	"PUT /api/v1/me/preferences/template-favorites": "recordAccountAction in me_template_favorites.go",
	"PUT /api/v1/me/preferences/push":               "recordAccountAction in me_push_preferences.go",
	"PUT /api/v1/me/preferences/layout":             "recordAccountAction in me_layout.go",
	"DELETE /api/v1/me/preferences/layout":          "recordAccountAction in me_layout.go",
	"PUT /api/v1/me/preferences/view-mode":          "recordAccountAction in me_view_mode.go",
	"DELETE /api/v1/me/preferences/view-mode":       "recordAccountAction in me_view_mode.go",
}

// assertAccountEventGroupCovered makes a deleted accountEventRoutes entry fail instead of silently losing its audit row.
func assertAccountEventGroupCovered(t *testing.T) {
	t.Helper()
	const group = "audited inside the handler or by accountEventMiddleware (account.* rows), which this route scan cannot see"
	for k, reason := range restExemptions {
		if reason != group {
			continue
		}
		f := strings.Fields(k)
		if _, ok := matchAccountEventRoute(f[0], f[1]); ok {
			continue
		}
		if _, ok := restHandlerAuditedAccountRoutes[k]; ok {
			continue
		}
		t.Errorf("%q is exempt as account-audited but matches no accountEventRoutes entry and is not in restHandlerAuditedAccountRoutes", k)
	}
}
