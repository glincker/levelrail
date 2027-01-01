package api

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type matrixRoute struct {
	method  string
	pattern string
}

func (m matrixRoute) key() string { return m.method + " " + m.pattern }

var (
	matrixParamRe = regexp.MustCompile(`\{[^}]+\}`)
)

// libraryOnlyRoutes are registered only when the library engine serves their
// area, so the default-mode probes skip them. TestAuthzMatrix_LibraryOnlyRoutesAreProtected
// checks the same guarantees in library mode.
var libraryOnlyRoutes = map[string]string{
	"PATCH /api/v1/auth/passkeys/{id}": "passkey rename, added by the library MFA area (authlib_mfa_passkeys.go)",
}

// publicRoutes are the only routes allowed to answer an anonymous caller
// with something other than 401. Adding a route here needs a reason a
// reviewer can challenge.
var publicRoutes = map[string]string{ //nolint:gosec // route paths, not credentials
	"GET /healthz":                                   "liveness probe for systemd and load balancers",
	"GET /readyz":                                    "readiness probe, no data beyond ready/not ready",
	"GET /internal/diagnostic":                       "ingress-only hop gated by a per-process token, answers 404 without it",
	"GET /api/v1/brand":                              "login screen needs branding before a session exists",
	"GET /api/v1/instance":                           "CLI verifies which server it reached before sending a token; id and HMAC fingerprint only, rate limited",
	"GET /s/{token}":                                 "share link preview, existence and expiry only and never consumes, rate limited per client address, uniform 404",
	"POST /s/{token}":                                "one-time secret share read, the 256 bit token is the credential, hashed at rest, rate limited per client address, uniform 404 for unknown, used or expired",
	"GET /api/v1/demo":                               "demo banner, boolean only on a real instance",
	"POST /api/v1/demo/session":                      "demo sign-in, only registered when the instance runs in demo mode",
	"POST /api/v1/demo/cta":                          "demo click beacon, only registered in demo mode, enum only",
	"GET /api/v1/dev-mode":                           "login screen banner, boolean only",
	"GET /api/v1/gate/check":                         "ingress forward auth, 404 without the per-process gate secret",
	"GET /gate/login":                                "app sign-in handoff, mints a token only for a signed-in dashboard session",
	"GET /api/v1/auth/dev-login":                     "local dev only, answers 404 unless APP_DEV_LOGIN_TOKEN passed its boot checks, loopback only, rate limited",
	"POST /api/v1/auth/login":                        "credential exchange, rate limited",
	"POST /api/v1/auth/register":                     "first-run setup, refuses once an admin exists",
	"GET /api/v1/auth/setup-status":                  "tells the SPA whether to show first-run setup",
	"POST /api/v1/setup/restore-preflight":           "needs the setup token, refused once an admin exists, rate limited, read only",
	"POST /api/v1/auth/2fa/verify":                   "step two of login, gated by an MFA pending token and rate limit",
	"POST /api/v1/auth/passkey-login/begin":          "passkey sign-in ceremony start, rate limited, same shape as /auth/login",
	"POST /api/v1/auth/passkey-login/finish":         "passkey sign-in ceremony finish, authenticated by the signed WebAuthn assertion",
	"POST /api/v1/invites/accept":                    "authenticated by the single-use invite token in the body",
	"POST /api/v1/invites/preview":                   "authenticated by the invite token in the body, rate limited, read only",
	"POST /api/v1/team-invites/accept":               "authenticated by the single-use team invite token in the body, rate limited",
	"GET /api/v1/auth/login-options":                 "login screen asks whether codes are offered at all, nothing per account",
	"POST /api/v1/auth/login-code/request":           "always the same generic answer and timing, rate limited per IP, account and globally",
	"POST /api/v1/auth/login-code/redeem":            "authenticated by the browser binding cookie plus the code, attempt capped and rate limited",
	"POST /api/v1/auth/login-approval/poll":          "authenticated by the browser binding cookie of a paused password login",
	"POST /api/v1/auth/sign-in-alert/disown":         "authenticated by the signed single-use link from the owner's new-sign-in email, rate limited per IP",
	"POST /api/v1/auth/device/start":                 "CLI device login start, rate limited",
	"POST /api/v1/auth/device/token":                 "CLI device login poll, authenticated by the device code",
	"POST /api/v1/agents/sign-in/start":              "AI agent sign-in request, off by setting, rate limited per IP with a global pending cap, grants nothing until a signed-in human approves",
	"POST /api/v1/agents/sign-in/token":              "AI agent sign-in poll, authenticated by the single-use 256 bit device code, rate limited and paced",
	"POST /api/v1/peer-backups/pair":                 "peer backup pairing, authenticated by a single-use expiring 256 bit code an admin created, rate limited per IP",
	"POST /api/v1/auth/cli-pairing/redeem":           "CLI pairing, authenticated by the single-use code a signed-in browser issued, rate limited per IP and code",
	"GET /.well-known/oauth-protected-resource":      "RFC 9728 discovery document, public by design, 404 unless mcp-http is on",
	"GET /.well-known/oauth-protected-resource/mcp":  "RFC 9728 discovery document, public by design, 404 unless mcp-http is on",
	"GET /.well-known/oauth-authorization-server":    "RFC 8414 discovery document, public by design, 404 unless mcp-http is on",
	"GET /oauth/authorize":                           "OAuth authorize step, validates client and PKCE then parks a request for the signed-in consent page",
	"POST /oauth/token":                              "OAuth token endpoint, authenticated by single-use code plus PKCE verifier or rotating refresh token, rate limited per client", //nolint:gosec // route path, not a credential
	"POST /mcp":                                      "read-only remote MCP, authenticated inside the handler by a bearer API token with read, rate limited per token, every tool call re-authorized by the REST gates and audited",
	"POST /api/v1/mobile/pair":                       "phone pairing, authenticated by the one-time pairing code, rate limited per IP and code",
	"GET /api/v1/auth/oauth/providers":               "login screen lists enabled providers",
	"GET /api/v1/auth/saml/providers":                "login screen lists enabled SAML connections, id and name only",
	"GET /api/v1/auth/saml/{id}/metadata":            "SP metadata the IdP administrator imports, public certificate only",
	"GET /api/v1/auth/saml/{id}/login":               "SAML sign-in redirect, rate limited per IP",
	"POST /api/v1/auth/saml/{id}/acs":                "SAML assertion consumer, authenticated by the signed assertion plus the browser-bound request",
	"GET /api/v1/auth/oauth/{provider}/start":        "OAuth sign-in redirect",
	"GET /api/v1/auth/oauth/{provider}/callback":     "OAuth sign-in callback, authenticated by state and code",
	"POST /api/v1/auth/forgot-password":              "always generic response, rate limited",
	"POST /api/v1/auth/reset-password":               "authenticated by the single-use reset token",
	"POST /api/v1/auth/login-links/redeem":           "authenticated by the single-use login link token in the body, rate limited",
	"POST /api/v1/auth/session-links/consume":        "authenticated by the single-use session-link token in the body, rate limited",
	"POST /api/v1/auth/session-links/preview":        "authenticated by the single-use session-link token in the body, rate limited, read only",
	"GET /api/v1/auth/session-links/{token}/consume": "retired form, always answers 405",
	"GET /.well-known/jwks.json":                     "pipeline OIDC verification key set, meant to be fetched by AWS/GCP/Vault with no session; answers 404 rather than 401 when OIDC is unconfigured (router.go's oidcJWKS is nil), which leaks nothing either",
	"POST /api/v1/github-app/webhook":                "authenticated by the HMAC signature of the GitHub App webhook secret, rate limited per IP",
	"POST /api/v1/webhooks/github/{name}":            "authenticated by the HMAC signature of the app's webhook secret",
	"POST /api/v1/hooks/stacks/{name}/sync":          "authenticated by the HMAC SHA-256 signature or GitLab token of the stack's sync webhook secret, uniform 404 on any mismatch, rate limited",
	"POST /api/v1/hooks/stacks/{name}/refresh":       "authenticated by the HMAC SHA-256 signature or GitLab token of the stack's sync webhook secret, uniform 404 on any mismatch, rate limited",
	"POST /api/v1/hooks/proxy-repos/{name}":          "authenticated by the HMAC SHA-256 signature or GitLab token of the proxy repository's webhook secret, uniform 404 on any mismatch, rate limited",
	"POST /api/v1/webhooks/functions/{name}":         "authenticated by the HMAC of timestamp and body with the function's own webhook secret, inside a replay window, rate limited per IP and function",
	"GET /api/v1/hooks/deploy-log-share/{token}":     "authenticated by an expiring, revocable link token (only its sha256 is stored, uniform 404), off by default, one masked deploy log only, rate limited",
	"GET /api/v1/hooks/tls-calendar/{token}":         "authenticated by a revocable certificate calendar link token (only its hash is stored, matched in constant time, uniform 404), off until a token is created, per IP rate limited",
	"GET /api/v1/hooks/internal-ca/{token}/{file}":   "authenticated by a signed link token that expires after 15 minutes (uniform 404), serves only the public root certificate, rate limited",
	"GET /api/v1/public/buckets/{id}/{key...}":       "serves objects only from buckets the operator flagged public, every other bucket answers 404, active content types never served inline, per IP rate limited",
	"GET /mail/unsubscribe":                          "one-click unsubscribe page gated by the signed token in the link, a bad token answers 400, rate limited per IP, changes nothing",
	"POST /mail/unsubscribe":                         "RFC 8058 one-click unsubscribe gated by the signed token in the link, only adds the token's own address to the suppression list, rate limited per IP",
	"GET /api/v1/hooks/calendar/{token}":             "authenticated by a revocable per-user link token (only its sha256 is stored, uniform 404), off until created, shows only what that user can read now, rate limited",
	"GET /api/v1/hooks/pipeline-status/{token}":      "authenticated by an expiring, revocable status link token (only its sha256 is stored, uniform 404), off by default, one run status only",
	"POST /api/v1/hooks/pipeline/{id}/{token}":       "authenticated by the per-pipeline secret URL token (sha256 compared in constant time, uniform 404 on any mismatch), optionally plus a body HMAC, rate limited",
	"POST /api/v1/hooks/inbox/{id}/{token}":          "authenticated by the per-hook secret URL token (sha256 compared in constant time, uniform 404 on any mismatch) and a required body signature, off by default, rate limited per IP and hook",
	"POST /api/v1/ci/oidc-exchange":                  "authenticated by a CI provider OIDC identity token (signature, issuer, audience and expiry verified) that must match a per-app trust, rate limited",
	"POST /api/v1/ci/stack-oidc-exchange":            "authenticated by a CI provider OIDC identity token (signature, issuer, audience and expiry verified) that must match a per-stack trust, rate limited, mints a token confined to that stack",
	"POST /api/v1/hooks/deploy/{id}/{token}":         "authenticated by the per-hook secret token in the path (hash compared in constant time); any mismatch answers a uniform 404",
	"POST /api/v1/hooks/pages/{site}/{secret}":       "authenticated by the per-site secret URL token (sha256 compared in constant time, uniform 404 on any mismatch), rate limited",
	"POST /api/v1/hooks/image-update/{name}/{token}": "authenticated by the per-app secret token in the path (hash compared in constant time); any mismatch answers a uniform 404",
	"POST /api/v1/otlp/v1/traces":                    "OTLP exporters send a per-app ingest key as a bearer token; a missing or wrong key answers 401",
	"POST /api/v1/otlp/v1/logs":                      "OTLP exporters send a per-app ingest key as a bearer token; a missing or wrong key answers 401",
	"POST /api/v1/otlp/v1/metrics":                   "OTLP exporters send a per-app ingest key as a bearer token; a missing or wrong key answers 401",
	"POST /api/v1/sentry/api/{project}/envelope/":    "Sentry SDKs send the app's DSN public key in X-Sentry-Auth; a missing or wrong key answers 401, rate limited per app",
	"POST /api/v1/sentry/api/{project}/store/":       "legacy Sentry store endpoint, same DSN key auth and per-app rate limit as the envelope route",
	"OPTIONS /api/v1/sentry/api/{project}/envelope/": "CORS preflight for browser Sentry SDKs, answers headers only",
	"OPTIONS /api/v1/sentry/api/{project}/store/":    "CORS preflight for browser Sentry SDKs, answers headers only",
	"POST /api/v1/forms/{app}/{name}":                "public form capture for static sites: write-only, per-IP and per-form rate limited, size capped, unknown forms answer 404, never returns stored data",
	"OPTIONS /api/v1/forms/{app}/{name}":             "CORS preflight for browser form posts, answers headers only",
	"GET /api/v1/vitals/snippet.js":                  "static browser script for web vitals collection, no data, cacheable",
	"POST /api/v1/vitals/{app}":                      "web vitals beacon authenticated by the per-app public key in the body, rate limited per client address and, after the key check, per app, size capped, uniform 404 on any mismatch, stores only histogram counters",
	"OPTIONS /api/v1/vitals/{app}":                   "CORS preflight for browser vitals beacons, answers headers only",
	"GET /api/v1/registry/token":                     "registry token realm, the job-scoped push token in the basic-auth password is the credential, rate limited per IP, bare 401 on any failure, grants one repository only",
	"GET /api/v1/hooks/wake":                         "called by the ingress wake route with a per-process secret header; any mismatch answers 404",
	"POST /api/v1/webhooks/slack/interactions":       "authenticated by the X-Slack-Signature HMAC of the channel's own interactive secret",
	"POST /api/v1/webhooks/discord/interactions":     "authenticated by the Ed25519 signature of the channel's own Discord application public key",
	"GET /api/v1/heartbeat/{token}":                  "cron heartbeat ping, the unguessable stored-hashed token is the credential, rate limited per IP, tiny body cap, a miss is a uniform bare 404",
	"POST /api/v1/heartbeat/{token}":                 "cron heartbeat ping, same token credential and limits as the GET form",
	"GET /api/v1/heartbeat/{token}/{signal}":         "cron heartbeat start or fail signal, same token credential and limits",
	"POST /api/v1/heartbeat/{token}/{signal}":        "cron heartbeat start or fail signal, same token credential and limits",
	"GET /public/status":                             "opt-in public status page, serves only operator-chosen names and statuses, rate limited and cacheable",
	"GET /public/status.json":                        "JSON form of the opt-in public status page, same whitelisted view",
	"GET /public/status.rss":                         "RSS feed of operator-authored incidents on the opt-in public status page",
	"GET /public/status.atom":                        "Atom feed of operator-authored incidents on the opt-in public status page",
	"GET /public/status/history":                     "paginated incident and maintenance archive of the opt-in public status page, same whitelisted view",
	"GET /public/status/incidents/{id}":              "permalink for one operator-authored incident on the opt-in public status page",
	"GET /public/status/badge.svg":                   "status badge SVG for READMEs, serves only the public overall or per-component state",
	"GET /public/status/p/{slug}":                    "opt-in HTML of one extra status page, off by default, same rate limit, password gate and whitelisted view as /public/status",
	"GET /public/status/p/{slug}/status.json":        "opt-in JSON view of one extra status page, off by default, same rate limit, password gate and whitelisted view as /public/status",
	"GET /public/status/p/{slug}/status.rss":         "opt-in RSS incidents of one extra status page, off by default, same rate limit, password gate and whitelisted view as /public/status",
	"GET /public/status/p/{slug}/status.atom":        "opt-in Atom incidents of one extra status page, off by default, same rate limit, password gate and whitelisted view as /public/status",
	"GET /public/status/p/{slug}/history":            "opt-in archive of one extra status page, off by default, same rate limit, password gate and whitelisted view as /public/status",
	"GET /public/status/p/{slug}/incidents/{id}":     "opt-in one incident, only if it belongs to the extra status page, off by default, same rate limit, password gate and whitelisted view as /public/status",
	"GET /public/status/p/{slug}/badge.svg":          "opt-in badge of one extra status page or a component on it, off by default, same rate limit, password gate and whitelisted view as /public/status",
	"POST /public/status/subscribe":                  "opt-in status page email signup, off by default, rate limited per IP, honeypot, always answers the same page so the list cannot be probed",
	"GET /public/status/subscribe/confirm":           "shows a confirm button for a single-use emailed token, changes nothing",
	"POST /public/status/subscribe/confirm":          "redeems a single-use emailed token stored hashed, rate limited per IP, uniform error on any mismatch",
	"GET /api/v1/apps/{name}/badge.svg":              "opt-in per-app deploy status badge for READMEs, serves only status and timestamp, 404s like an unknown route when the app's own badge flag is off",
	"GET /public/secret-requests/{token}":            "secret request page, the token is the credential (hashed, single use, rate limited, requester rechecked)",
	"POST /api/v1/csp-report":                        "browsers send CSP violation reports unauthenticated, rate limited per IP, body capped, only known directives kept",
	"POST /public/secret-requests/{token}":           "secret request fill, the token is the credential (hashed, single use, rate limited, requester rechecked)",
	"GET /api/v1/hooks/wallboard":                    "wallboard snapshot, authenticated by the header token",
}

// readOnlyMayMutate lists mutating routes a read-only token may call:
// public routes (not token-gated at all) and pure computations that
// change no state.
var readOnlyMayMutate = map[string]string{ //nolint:gosec // route paths and reasons, not credentials
	"POST /api/v1/apps/{name}/volumes/{volume}/backup-policy/preview": "lists which backups a proposed retention policy would prune, deletes nothing",
	"POST /api/v1/apps/{name}/volumes/{volume}/growth-check":          "disk check of a requested volume size against node free disk, changes nothing",
	"POST /api/v1/pipelines/edit":                                     "rewrites a posted definition and returns it, persists nothing",
	"POST /api/v1/pipelines/graph":                                    "computes the jobs and needs edges of a posted definition, reads nothing and persists nothing",
	"POST /api/v1/sleep/bulk/plan":                                    "dry run of a bulk sleep or wake, reads state and persists nothing",
	"POST /oauth/token":                                               "public OAuth token endpoint, needs a valid code or refresh token, not a token-gated mutation", //nolint:gosec // route path, not a credential
	"POST /api/v1/apps/{name}/abuse/dry-run":                          "replays recent in-memory access records against a draft policy and counts what it would block, persists nothing",
	"POST /api/v1/apps/{name}/budget/dry-run":                         "previews what pausing the app would stop and save, persists nothing",
	"POST /api/v1/app-types/{name}/check":                             "checks a draft app spec against a published app type and returns violations, persists nothing",
	"POST /api/v1/mail/dns/plan":                                      "diffs the mail DNS records against the live zone and returns the plan, persists nothing",
	"POST /api/v1/costs/budgets/{id}/dry-run":                         "previews what pausing a budget's apps would stop and save, persists nothing",
	"POST /api/v1/fixes/{id}/preview":                                 "re-runs the originating check and lists the changes an apply would make, persists nothing",
	"POST /api/v1/system/doctor/checks/{id}/run":                      "re-runs one read-only health check, persists nothing",
	"POST /api/v1/database-migrations/lint":                           "lints submitted SQL text, never executes or stores it",
	"POST /api/v1/pipelines/validate":                                 "validates YAML, persists nothing",
	"POST /api/v1/service-templates/validate":                         "checks a submitted template and compose file against the catalog rules, persists nothing",
	"POST /api/v1/pipelines/filters":                                  "rewrites submitted YAML with path filters, persists nothing",
	"POST /api/v1/apps/{name}/log-pipeline/preview":                   "runs submitted rules over submitted sample lines, persists nothing",
	"POST /api/v1/apps/{name}/exposure/preview":                       "computes the changes an exposure edit would make, persists nothing",
	"POST /api/v1/apps/{name}/exposure/check":                         "probes reachability from the control plane host, persists nothing",
	"POST /api/v1/apps/{name}/preflight":                              "read-only probes of the stored app config, persists nothing",
	"POST /api/v1/apps/{name}/env/contract/check":                     "dry check of the stored contract against current env, persists nothing",
	"POST /api/v1/models/preflight":                                   "queries the public Hugging Face Hub with a caller-supplied token, persists nothing",
	"POST /api/v1/models/fit":                                         "estimates VRAM fit from submitted specs and node facts, persists nothing",
	"POST /api/v1/apply/plan":                                         "computes a plan from live reads, persists nothing",
	"POST /api/v1/stacks/{name}/plan":                                 "computes a stack plan from live reads, persists nothing",
	"POST /api/v1/prometheus/read":                                    "Prometheus remote read is a POST but only queries, gated by AbilityRead",
	"POST /api/v1/iam/resources/match":                                "counts what resource patterns select, persists nothing",
	"POST /api/v1/iam/policies/validate":                              "validates a submitted policy document, persists nothing",
	"POST /api/v1/scheduled-maintenance/plan":                         "computes what a window would mute and what runs inside it, persists nothing",
	"POST /api/v1/maintenance/preview":                                "renders the maintenance page for given text, persists nothing",
	"POST /api/v1/iam/preview":                                        "computes a before and after of a hypothetical policy change, persists nothing",
	"POST /api/v1/iam/policy-templates/{id}/render":                   "expands template parameters into a document, persists nothing",
	"POST /api/v1/deploy-policies/check":                              "dry run of the rules against current apps, persists nothing",
	"POST /api/v1/apps/{name}/git-source/affected":                    "dry run of which services a changed file list would redeploy, persists nothing",
	"POST /api/v1/apps/{name}/validate-spec":                          "validates submitted app.yaml, persists nothing",
	"POST /api/v1/apps/{name}/domains/{domain}/policies/preview":      "explains a draft traffic policy, persists nothing",
	"POST /api/v1/apps/{name}/domains/{domain}/doctor":                "runs read-only diagnostics against this server and public DNS, persists nothing",
	"POST /api/v1/domains/{domain}/diagnose":                          "same read-only diagnostics addressed by domain, persists nothing",
	"POST /api/v1/domains/{domain}/dns-check":                         "fresh DNS lookup addressed by domain, persists nothing",
	"POST /api/v1/apps/{name}/static-routes/test":                     "runs one request through the published rules and files, persists nothing",
	"POST /api/v1/apps/{name}/static-routes/lint":                     "parses submitted _redirects and _headers text, persists nothing",
	"POST /api/v1/network-shares/{id}/test":                           "reachability dial only, gated by AbilityRead, persists nothing",
	"DELETE /api/v1/teams/{id}/members/me":                            "self service: removes only the caller's own team membership",
	"DELETE /api/v1/mobile/devices/{id}":                              "self service: revokes only a phone the caller paired, or any phone for root",
	"POST /api/v1/project-templates/{id}/render":                      "renders starter files from submitted parameters, persists nothing",
	"POST /api/v1/apps/{name}/action-links/inspect":                   "verifies a signed action link and shows its target, spends nothing (only the redeem routes spend it), gated by AbilityRead on the app",
	"POST /ofrep/v1/evaluate/flags/{key}":                             "evaluates a flag for an OpenFeature SDK, gated by AbilityRead plus read access to the flag's app, persists nothing",
	"POST /ofrep/v1/evaluate/flags":                                   "evaluates flags for an OpenFeature SDK, gated by AbilityRead, lists only flags of apps the caller can read, persists nothing",
	"POST /api/v1/docker/lint":                                        "lints a submitted Dockerfile text, never builds or stores it, gated by AbilityRead",
	"POST /api/v1/apps/{name}/health/discover":                        "active HTTP probes of a running container, gated by AbilityRead, persists nothing",
	"PUT /api/v1/apps/{name}/follow":                                  "self service: the caller's own follow setting, app read is rechecked",
	"DELETE /api/v1/apps/{name}/follow":                               "self service: removes only the caller's own follow",
}

// denyExempt lists /apps/{name}/... routes that legitimately do not
// honour a per-app IAM Deny, with the reason.
var denyExempt = map[string]string{
	"GET /api/v1/apps/{name}/badge.svg": "deliberately unauthenticated (see publicRoutes); a per-app IAM Deny has no principal to apply to here, the badge_enabled flag is the only gate",
}

// unresolvedRouteAllowlist lists mux registrations the static scan cannot turn into a method and
// path, keyed by file|function|pattern expression, with why each is still protected.
var unresolvedRouteAllowlist = map[string]string{
	`resource_labels.go|registerResourceLabelRoutes|"GET " + base`:         "loop over apps, databases, stacks; each route wrapped in requireAbilityForResource, covered by the per-kind label tests",
	`resource_labels.go|registerResourceLabelRoutes|"PUT " + base`:         "same loop as GET, AbilityWrite on the resource",
	`resource_labels.go|registerResourceLabelRoutes|"PATCH " + base`:       "same loop as GET, AbilityWrite on the resource",
	`loki.go|registerLokiRoutes|"GET " + base + "/query_range"`:            "loop over two base paths, all wrapped in requireAbility(AbilityRead)",
	`loki.go|registerLokiRoutes|"POST " + base + "/query_range"`:           "loop over two base paths, all wrapped in requireAbility(AbilityRead)",
	`loki.go|registerLokiRoutes|"GET " + base + "/query"`:                  "loop over two base paths, all wrapped in requireAbility(AbilityRead)",
	`loki.go|registerLokiRoutes|"POST " + base + "/query"`:                 "loop over two base paths, all wrapped in requireAbility(AbilityRead)",
	`loki.go|registerLokiRoutes|"GET " + base + "/labels"`:                 "loop over two base paths, all wrapped in requireAbility(AbilityRead)",
	`loki.go|registerLokiRoutes|"GET " + base + "/label/{name}/values"`:    "loop over two base paths, all wrapped in requireAbility(AbilityRead)",
	`routes_platform_settings.go|registerSettingsRoutes|peerbackup.Prefix`: "peer backup DAV tree has no method, authenticated by the peer's own Basic credential inside the handler",
	`routes.go|Handler|rt.authEngine.Prefix() + "/"`:                       "auth engine subtree, authenticates its own requests and is not an ability-gated API route",
}

func loadMatrixRoutes(t *testing.T) []matrixRoute {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no go files found: %v", err)
	}
	fset := token.NewFileSet()
	var parsed []*ast.File
	consts := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		parsed = append(parsed, af)
		collectStringConsts(af, consts)
	}
	seen := map[string]bool{}
	unresolved := map[string]bool{}
	var out []matrixRoute
	for _, af := range parsed {
		for _, d := range af.Decls {
			scope := consts
			fname := ""
			if fd, ok := d.(*ast.FuncDecl); ok {
				fname = fd.Name.Name
				scope = withLocalConsts(fd, consts)
			}
			ast.Inspect(d, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) < 2 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || (sel.Sel.Name != "HandleFunc" && sel.Sel.Name != "Handle") {
					return true
				}
				if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "mux" {
					return true
				}
				// Keys carry file, function and the pattern expression, never a line number.
				key := fset.Position(call.Pos()).Filename + "|" + fname + "|" + types.ExprString(call.Args[0])
				pat, ok := evalStringExpr(call.Args[0], scope)
				if !ok {
					unresolved[key] = true
					return true
				}
				method, path, found := strings.Cut(pat, " ")
				if !found || !strings.HasPrefix(path, "/") || method != strings.ToUpper(method) {
					unresolved[key] = true
					return true
				}
				r := matrixRoute{method: method, pattern: path}
				if !seen[r.key()] {
					seen[r.key()] = true
					out = append(out, r)
				}
				return true
			})
		}
	}
	for k := range unresolved {
		if _, ok := unresolvedRouteAllowlist[k]; !ok {
			t.Errorf("route registration the matrix cannot read: %s (make it resolvable or add it to unresolvedRouteAllowlist with a reason)", k)
		}
	}
	for k := range unresolvedRouteAllowlist {
		if !unresolved[k] {
			t.Errorf("unresolvedRouteAllowlist entry no longer matches a registration, remove it: %s", k)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	if len(out) < 100 {
		t.Fatalf("parsed only %d routes, the route scan has drifted", len(out))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key() < out[j].key() })
	return out
}

// withLocalConsts extends the package consts with string consts declared inside one function body.
func withLocalConsts(fd *ast.FuncDecl, global map[string]string) map[string]string {
	if fd.Body == nil {
		return global
	}
	scope := make(map[string]string, len(global))
	for k, v := range global {
		scope[k] = v
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if ds, ok := n.(*ast.DeclStmt); ok {
			collectStringConsts(&ast.File{Decls: []ast.Decl{ds.Decl}}, scope)
		}
		return true
	})
	return scope
}

// collectStringConsts records package-level string constants so route paths built from them resolve.
func collectStringConsts(af *ast.File, consts map[string]string) {
	for _, d := range af.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, sp := range gd.Specs {
			vs, ok := sp.(*ast.ValueSpec)
			if !ok || len(vs.Names) != len(vs.Values) {
				continue
			}
			for i, nm := range vs.Names {
				if v, ok := evalStringExpr(vs.Values[i], consts); ok {
					consts[nm.Name] = v
				}
			}
		}
	}
}

func evalStringExpr(e ast.Expr, consts map[string]string) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		return s, err == nil
	case *ast.Ident:
		s, ok := consts[v.Name]
		return s, ok
	case *ast.ParenExpr:
		return evalStringExpr(v.X, consts)
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		l, ok := evalStringExpr(v.X, consts)
		if !ok {
			return "", false
		}
		r, ok := evalStringExpr(v.Y, consts)
		return l + r, ok
	}
	return "", false
}

// concretePath fills a route pattern's path parameters. The resource
// name segment for /apps, /databases and /models becomes name so a
// resource-scoped Deny can target it.
func concretePath(pattern, name string) string { return concretePathFor(pattern, "{name}", name) }

// concretePathFor is concretePath for a resource addressed by a different first path parameter, such as {id}.
func concretePathFor(pattern, param, name string) string {
	first := true
	return matrixParamRe.ReplaceAllStringFunc(pattern, func(p string) string {
		if p == param && first {
			first = false
			return name
		}
		return "x1"
	})
}

// probeParallel runs fn over items on a worker pool and returns the
// non-empty results sorted; the probes only read one shared router.
func probeParallel[T any](items []T, fn func(T) string) []string {
	var (
		mu  sync.Mutex
		out []string
		wg  sync.WaitGroup
	)
	jobs := make(chan T)
	// Capped so probes stay inside matrixDo's 2s timeout on a loaded host.
	for range min(runtime.GOMAXPROCS(0), 4) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				if msg := fn(it); msg != "" {
					mu.Lock()
					out = append(out, msg)
					mu.Unlock()
				}
			}
		}()
	}
	for _, it := range items {
		jobs <- it
	}
	close(jobs)
	wg.Wait()
	sort.Strings(out)
	return out
}

// matrixHandlers memoizes one built handler per router so a probe set does
// not rebuild the whole route table for every request.
var matrixHandlers sync.Map

func matrixHandler(rt *Router) http.Handler {
	if h, ok := matrixHandlers.Load(rt); ok {
		return h.(http.Handler)
	}
	h, _ := matrixHandlers.LoadOrStore(rt, rt.Handler())
	return h.(http.Handler)
}

func matrixDo(rt *Router, method, path string, mutate func(*http.Request)) int {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, method, path, nil)
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	matrixHandler(rt).ServeHTTP(rec, req)
	return rec.Code
}

func bearer(token string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
}

func seedMatrixToken(t *testing.T, db *store.DB, id string, abilities []string) string {
	t.Helper()
	plain := "matrix-secret-" + id
	if err := db.SaveAPIToken(context.Background(), store.APIToken{
		ID: id, Name: id, TokenHash: hashToken(plain), Abilities: abilities,
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}
	return plain
}

func TestAuthzMatrix_PublicAllowlistIsCurrent(t *testing.T) {
	registered := map[string]bool{}
	for _, r := range loadMatrixRoutes(t) {
		registered[r.key()] = true
	}
	for k := range publicRoutes {
		if !registered[k] {
			t.Errorf("public allowlist entry %q is not a registered route. Fix: delete it from publicRoutes in internal/api/authz_matrix_test.go, then run: go test ./internal/api -run AuthzMatrix_PublicAllowlistIsCurrent", k)
		}
	}
	for k := range readOnlyMayMutate {
		if !registered[k] {
			t.Errorf("readOnlyMayMutate entry %q is not a registered route. Fix: delete it from readOnlyMayMutate in internal/api/authz_matrix_test.go, then run: go test ./internal/api -run AuthzMatrix_PublicAllowlistIsCurrent", k)
		}
	}
}

func TestAuthzMatrix_UnauthenticatedGets401(t *testing.T) {
	t.Parallel()
	rt, _, _ := newPipelineRouter(t)
	bad := probeParallel(loadMatrixRoutes(t), func(r matrixRoute) string {
		if _, public := publicRoutes[r.key()]; public {
			return ""
		}
		if _, lib := libraryOnlyRoutes[r.key()]; lib {
			return ""
		}
		if got := matrixDo(rt, r.method, concretePath(r.pattern, "web"), nil); got != http.StatusUnauthorized {
			return r.key() + " -> " + http.StatusText(got)
		}
		return ""
	})
	if len(bad) > 0 {
		t.Errorf("routes that do not answer an anonymous request with 401 (add auth or a reasoned publicRoutes entry):\n%s", strings.Join(bad, "\n"))
	}
}

func TestAuthzMatrix_ReadOnlyTokenCannotMutate(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	tok := seedMatrixToken(t, db, "ro", []string{AbilityRead})
	bad := probeParallel(loadMatrixRoutes(t), func(r matrixRoute) string {
		switch r.method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			return ""
		}
		if _, ok := publicRoutes[r.key()]; ok {
			return ""
		}
		if _, ok := readOnlyMayMutate[r.key()]; ok {
			return ""
		}
		if _, lib := libraryOnlyRoutes[r.key()]; lib {
			return ""
		}
		// Session-only routes (requireAuth) answer a bearer token 401, not 403.
		got := matrixDo(rt, r.method, concretePath(r.pattern, "web"), bearer(tok))
		if got != http.StatusForbidden && got != http.StatusUnauthorized {
			return r.key() + " -> " + http.StatusText(got)
		}
		return ""
	})
	if len(bad) > 0 {
		t.Errorf("mutating routes reachable with a read-only token:\n%s", strings.Join(bad, "\n"))
	}
}

// resourceKinds maps a path prefix to the IAM resource prefix its routes
// are scoped by.
var resourceKinds = []struct {
	pathPrefix string
	iamPrefix  string
	label      string
	param      string
}{
	{"/api/v1/apps/{name}", "app:", "app", "{name}"},
	{"/api/v1/databases/{name}", "database:", "database", "{name}"},
	{"/api/v2/apps/{name}", "app:", "app-v2", "{name}"},
	{"/api/v2/databases/{name}", "database:", "database-v2", "{name}"},
	{"/api/v1/models/{name}", "model:", "model", "{name}"},
	{"/api/v1/assets/buckets/{id}", "asset_bucket:", "asset_bucket", "{id}"},
}

func TestAuthzMatrix_ResourceDenyReturns403(t *testing.T) {
	t.Parallel()
	rt, db, _ := newPipelineRouter(t)
	bootstrapTestAdmin(t, db)
	user := storeUserWithAbilitiesForTest(t, db, "deny-matrix@example.com", []string{AbilityRoot})
	cookie := sessionCookieForTest(t, rt, user.ID)
	tokPlain := seedMatrixToken(t, db, "deny-tok", []string{AbilityRoot})

	for _, k := range resourceKinds {
		attachTestPolicy(t, db, "deny-u-"+k.label, "Deny", "*", k.iamPrefix+"victim", store.PrincipalTypeUser, user.ID)
		attachTestPolicy(t, db, "deny-t-"+k.label, "Deny", "*", k.iamPrefix+"victim", store.PrincipalTypeToken, "deny-tok")
	}

	for _, k := range resourceKinds {
		t.Run(k.label, func(t *testing.T) {
			var routes []matrixRoute
			for _, r := range loadMatrixRoutes(t) {
				if !strings.Contains(r.pattern, k.pathPrefix) {
					continue
				}
				if _, ok := denyExempt[r.key()]; ok {
					continue
				}
				routes = append(routes, r)
			}
			checked := len(routes)
			bad := probeParallel(routes, func(r matrixRoute) string {
				victim := concretePathFor(r.pattern, k.param, "victim")
				var msgs []string
				for name, mutate := range map[string]func(*http.Request){
					"session": func(req *http.Request) { req.AddCookie(cookie) },
					"token":   bearer(tokPlain),
				} {
					got := matrixDo(rt, r.method, victim, mutate)
					if got == http.StatusForbidden {
						continue
					}
					msgs = append(msgs, r.key()+" ("+name+") -> "+http.StatusText(got))
				}
				return strings.Join(msgs, "\n")
			})
			if checked == 0 {
				t.Fatalf("no %s routes checked", k.label)
			}
			if len(bad) > 0 {
				t.Errorf("%s routes that ignore a per-resource IAM Deny:\n%s", k.label, strings.Join(bad, "\n"))
			}
		})
	}
}
