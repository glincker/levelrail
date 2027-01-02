package apiclient

import (
	"bytes"
	"context"
	"net/http"
	"regexp"
	"strings"
	"sync"
)

// replayRoutes are the restore and retry routes where the server honours Idempotency-Key.
// Backup, restart and job run are left out: repeating one in a CI run is deliberate.
var replayRoutes = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^/api/v1/(` + strings.Join([]string{
		`apps/[^/]+/(jobs|scheduled-tasks)/[^/]+/runs/[^/]+/rerun`,
		`databases/[^/]+/(restore|pitr-restore|restore-as-new|restore-table)`,
		`apps/[^/]+/volumes/[^/]+/(restore|restore-as-new|restore-to)`,
		`apps/[^/]+/restore-to-node`,
		`apps/[^/]+/compose-db-services/[^/]+/backups/[^/]+/restore`,
		`projects/[^/]+/restore-points(/[^/]+/restore)?`,
		`apps/[^/]+/builds/[^/]+/retry`,
		`(apps/[^/]+|instance)/pipelines/[^/]+/runs`,
		`projects/[^/]+/scoped-pipelines/[^/]+/runs`,
		`(apps/[^/]+|instance)/pipeline-runs/[^/]+/(rerun|jobs/[^/]+/retry)`,
		`projects/[^/]+/scoped-pipeline-runs/[^/]+/(rerun|jobs/[^/]+/retry)`,
		`function-invocations/[^/]+/retry`,
		`notification-channels/[^/]+/deliveries/[^/]+/retry`,
		`release-groups/[^/]+/runs(/[^/]+/rollback)?`,
	}, "|") + `)$`)
})

// WithReplayKeys sends key(path, body) as the Idempotency-Key of a replayable POST that has none.
// The path keeps its query, so two variants of one route get different keys.
// replayed is called when such a key was answered from an earlier request.
func WithReplayKeys(key func(path string, payload []byte) string, replayed func()) Option {
	// ref: 69c2d2a34c2e
	return func(c *Client) { c.replayKey, c.onReplay = key, replayed }
}

func (c *Client) withReplayKey(ctx context.Context, method, path string, payload []byte) context.Context {
	if c.replayKey == nil || method != http.MethodPost || idempotencyKeyFrom(ctx) != "" {
		return ctx
	}
	route, _, _ := strings.Cut(path, "?")
	// A preview or dry run changes nothing and must answer with current state.
	if !replayRoutes().MatchString(route) || bytes.Contains(payload, []byte(`"dry_run":true`)) || bytes.Contains(payload, []byte(`"preview":true`)) {
		return ctx
	}
	return context.WithValue(WithIdempotencyKey(ctx, c.replayKey(path, payload)), autoKeyCtx{}, true)
}

type autoKeyCtx struct{}

func isAutoKeyed(ctx context.Context) bool {
	auto, _ := ctx.Value(autoKeyCtx{}).(bool)
	return auto
}
