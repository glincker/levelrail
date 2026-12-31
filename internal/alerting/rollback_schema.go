package alerting

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const rollbackSchemaRows = 100

type schemaChangeReader interface {
	ListDatabaseSchemaChanges(ctx context.Context, database string, limit int) ([]store.DatabaseSchemaChange, error)
}

// JudgeSchemaChanges counts the recorded changes since app's release that may break it. internal/api
// registers it, so this package does not carry the schema judge to everything that imports it.
var JudgeSchemaChanges func(rows []store.DatabaseSchemaChange, app string, since, next time.Time) (int, error)

// rollbackSchemaWarning says from stored history alone whether the release of image may break against
// app's databases. It never blocks a rollback, and carries counts only since it leaves the server.
func rollbackSchemaWarning(ctx context.Context, st AutoRollbackStore, svc store.DesiredService, attempts []store.DeployAttempt, image string, logger *slog.Logger) string {
	// ref: 3f49a0d2ad50
	history, ok := st.(schemaChangeReader)
	if !ok {
		return ""
	}
	if JudgeSchemaChanges == nil {
		logger.Warn("alerting: auto-rollback: schema history not judged, no judge registered", slog.String("name", svc.Name))
		return ""
	}
	var since time.Time
	for _, a := range attempts {
		if a.Status == store.DeployAttemptStatusSucceeded && a.Image == image {
			since = a.StartedAt
			if a.FinishedAt != nil {
				since = *a.FinishedAt
			}
			break
		}
	}
	if since.IsZero() {
		return ""
	}
	var next time.Time
	for _, a := range attempts {
		if a.StartedAt.After(since) && (next.IsZero() || a.StartedAt.Before(next)) {
			next = a.StartedAt
		}
	}
	linked := map[string]bool{}
	for _, ref := range svc.DatabaseEnv {
		linked[ref.Database] = true
	}
	if svc.DatabaseAttachment != nil {
		linked[svc.DatabaseAttachment.DatabaseName] = true
	}
	changes, databases := 0, 0
	for database := range linked {
		rows, err := history.ListDatabaseSchemaChanges(ctx, database, rollbackSchemaRows)
		var breaking int
		if err == nil {
			breaking, err = JudgeSchemaChanges(rows, svc.Name, since, next)
		}
		if err != nil {
			logger.Warn("alerting: auto-rollback: schema history unreadable", slog.String("name", svc.Name), slog.String("database", database), slog.String("error", err.Error()))
			continue
		}
		if breaking > 0 {
			changes += breaking
			databases++
		}
	}
	if changes == 0 {
		return ""
	}
	return fmt.Sprintf("The database schema changed after the release rolled back to, which may break it (%d breaking changes in %d databases).", changes, databases)
}

// sendRollbackWarning follows a rule's alert with what the automatic rollback may break.
func (e *Engine) sendRollbackWarning(ctx context.Context, r Rule, warning string) {
	if warning == "" || !r.Enabled {
		return
	}
	// SLONotice is rendered as a plain line by every channel, whatever the rule kind.
	ev := Event{Rule: r, SLONotice: warning}
	if e.noise == nil {
		_ = e.sendEvent(ctx, ev)
		return
	}
	e.noise.Route(ctx, ev, time.Now(), e.sendEvent)
}
