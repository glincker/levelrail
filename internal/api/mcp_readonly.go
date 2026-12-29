package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
)

// readOnlyPlanRoutes are the only non-GET routes a read-only connection reaches.
// Where a route can also apply, the check requires the request to ask for a preview.
var readOnlyPlanRoutes = map[string]func(*http.Request) bool{
	"POST /api/v1/apps/{name}/domains/go-live/plan":              planOnly,
	"POST /api/v1/apps/{name}/env/code-scan":                     planOnly,
	"POST /api/v1/imports/plan":                                  planOnly,
	"POST /api/v1/imports/platform/discover":                     planOnly,
	"POST /api/v1/nodes/{id}/profile/preview":                    planOnly,
	"POST /api/v1/apply/plan":                                    planOnly,
	"POST /api/v1/apps/{name}/domains/{domain}/doctor":           planOnly,
	"POST /api/v1/apps/{name}/preflight":                         planOnly,
	"POST /api/v1/apps/{name}/domains/{domain}/policies/preview": planOnly,
	"POST /api/v1/compose/preview":                               planOnly,
	"POST /api/v1/docker/lint":                                   planOnly,
	"POST /api/v1/models/fit":                                    planOnly,
	"POST /api/v1/models/preflight":                              planOnly,
	"POST /api/v1/stacks/{name}/plan":                            planOnly,
	"POST /api/v1/storage/buckets/{id}/presign": func(r *http.Request) bool {
		// A presigned PUT uploads objects, only a download link reads.
		var req presignRequest
		return peekJSON(r, &req) && (req.Method == "" || req.Method == http.MethodGet)
	},
	"POST /api/v1/images/gc": func(r *http.Request) bool {
		var req imageGCRequest
		return peekJSON(r, &req) && req.DryRun
	},
	"POST /api/v1/builds/cache/prune": func(r *http.Request) bool {
		var req buildCachePruneRequest
		return peekJSON(r, &req) && !req.Apply
	},
	"POST /api/v1/import/k8s/cluster/{name}": func(r *http.Request) bool {
		return r.URL.Query().Get("dry_run") == "true"
	},
}

func planOnly(*http.Request) bool { return true }

const readOnlyPeekLimit = 64 << 10

// peekJSON decodes the body the way the handler will and puts it back.
func peekJSON(r *http.Request, into any) bool {
	if r.Body == nil {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, readOnlyPeekLimit+1))
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	if err != nil || len(body) > readOnlyPeekLimit {
		return false
	}
	return json.NewDecoder(bytes.NewReader(body)).Decode(into) == nil
}

type readOnlyRequestKey struct{}

// withReadOnlyLimit limits a request to reading, whatever its token allows.
// Only code inside this package can set it.
func withReadOnlyLimit(ctx context.Context) context.Context {
	return context.WithValue(ctx, readOnlyRequestKey{}, true)
}

func readOnlyLimited(ctx context.Context) bool {
	v, _ := ctx.Value(readOnlyRequestKey{}).(bool)
	return v
}

// readOnlySensitiveGets are the reads gated above read:sensitive that a
// read-only connection may still make, because a read tool needs them.
var readOnlySensitiveGets = map[string]bool{
	"GET /api/v1/agent-activity":                     true,
	"GET /api/v1/apps/{name}/compose/move":           true,
	"GET /api/v1/apps/{name}/compose/move/preview":   true,
	"GET /api/v1/apps/{name}/migration-rehearsals":   true,
	"GET /api/v1/archives":                           true,
	"GET /api/v1/audit-log":                          true,
	"GET /api/v1/audit-log/verify":                   true,
	"GET /api/v1/backup-targets/{id}/forecast":       true,
	"GET /api/v1/control-plane/rehydrate/report":     true,
	"GET /api/v1/domains/{domain}/firewall-fix":      true,
	"GET /api/v1/event-webhooks":                     true,
	"GET /api/v1/export/destinations":                true,
	"GET /api/v1/node-moves":                         true,
	"GET /api/v1/nodes":                              true,
	"GET /api/v1/nodes/placement-simulation":         true,
	"GET /api/v1/nodes/zones":                        true,
	"GET /api/v1/nodes/{id}":                         true,
	"GET /api/v1/nodes/{id}/accounts":                true,
	"GET /api/v1/nodes/{id}/disks":                   true,
	"GET /api/v1/nodes/{id}/disks/{disk}/plan":       true,
	"GET /api/v1/nodes/{id}/events":                  true,
	"GET /api/v1/nodes/{id}/health":                  true,
	"GET /api/v1/nodes/{id}/patch-safety":            true,
	"GET /api/v1/nodes/{id}/runtime-update":          true,
	"GET /api/v1/nodes/{id}/storage-pools":           true,
	"GET /api/v1/nodes/{id}/threats":                 true,
	"GET /api/v1/outages":                            true,
	"GET /api/v1/plugin-marketplace":                 true,
	"GET /api/v1/plugins":                            true,
	"GET /api/v1/plugins/{name}":                     true,
	"GET /api/v1/proxmox/backups":                    true,
	"GET /api/v1/reverse-dns":                        true,
	"GET /api/v1/security/reachability":              true,
	"GET /api/v1/sso/group-mappings":                 true,
	"GET /api/v1/sso/saml/connections":               true,
	"GET /api/v1/sso/scim/tokens":                    true,
	"GET /api/v1/sso/settings":                       true,
	"GET /api/v1/system/backups":                     true,
	"GET /api/v1/system/volumes/{name}/fs-snapshots": true,
	"GET /api/v1/updates/rollback-plan":              true,
}

// ReadOnlyAllows reports whether a read-only connection may make this request
// to a route gated at ability. Anything that is not a GET must be listed.
func ReadOnlyAllows(r *http.Request, ability string) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		privileged := ability == AbilityRoot || ability == AbilityWriteSensitive
		return !privileged || readOnlySensitiveGets[r.Pattern]
	}
	return readOnlyRouteListed(r)
}

// readOnlyRouteListed reports whether r is a listed non-GET preview. A route
// with no ability gate is never listed.
func readOnlyRouteListed(r *http.Request) bool {
	preview, ok := readOnlyPlanRoutes[r.Pattern]
	return ok && preview(r)
}
