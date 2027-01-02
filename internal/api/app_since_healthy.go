package api

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sincehealthy"
	"github.com/glincker/levelrail/internal/store"
)

const (
	sinceHealthyRows         = 500
	sinceHealthyNotPermitted = "not_permitted"
)

type sinceHealthyUpgradeLister interface {
	ListDBUpgradeRuns(ctx context.Context, databaseName string, limit int) ([]store.DBUpgradeRun, error)
}

type sinceHealthyRotationReader interface {
	GetDatabasePasswordRotation(ctx context.Context, name string) (store.DatabasePasswordRotation, error)
}

// handleGetAppSinceHealthy handles GET /api/v1/apps/{name}/since-healthy: what
// was recorded as changing since the app last worked, names only, and only from
// sources the caller may read.
func (rt *Router) handleGetAppSinceHealthy(w http.ResponseWriter, r *http.Request) {
	// ref: 80382efc20cc
	name := r.PathValue("name")
	if !rt.requireReadableApp(w, r, name) {
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: since healthy: load app failed", err, slog.String("name", name))
		return
	}

	in := sincehealthy.Input{App: name, Now: time.Now().UTC()}
	denied := map[string]bool{}
	ctx := r.Context()

	if rt.deployAttempts != nil {
		rows, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
		in.Deploys = sinceHealthySource(rt, sincehealthy.SourceDeploys, rows, 0, err)
	}
	if events := rt.appEvents(); events != nil {
		rows, err := events.ListAppEvents(ctx, name, nil, time.Time{}, nil, sinceHealthyRows)
		in.Events = sinceHealthySource(rt, sincehealthy.SourceEvents, rows, sinceHealthyRows, err)
	}
	if rt.envProtect.changes != nil {
		rows, err := rt.envProtect.changes.ListEnvChanges(ctx, name, sinceHealthyRows, 0)
		in.Env = sinceHealthySource(rt, sincehealthy.SourceEnv, rows, sinceHealthyRows, err)
	}
	if lister, ok := rt.apps.(restartEventLister); ok {
		keep := rt.RuntimeSettings().Int(ctx, runtimesettings.KeyRestartHistoryKeep)
		rows, err := lister.ListRestartEvents(ctx, name, keep)
		in.Restarts = sinceHealthySource(rt, sincehealthy.SourceRestarts, rows, keep, err)
	}
	// Domain writes are only in the audit log, which is root only.
	if !rt.callerHasAbility(r, AbilityRoot) {
		denied[sincehealthy.SourceDomains] = true
	} else if rt.auditLog != nil {
		rows, err := rt.auditLog.ListAuditEntries(ctx, sinceHealthyRows, nil, store.AuditEntryFilter{Search: "/api/v1/apps/" + name + "/domains/"})
		in.Domains = sinceHealthySource(rt, sincehealthy.SourceDomains, rows, sinceHealthyRows, err)
	}
	dbs, hidden, err := rt.sinceHealthyDatabases(r, svc)
	if err != nil {
		rt.internalError(w, "api: since healthy: authorize linked databases failed", err, slog.String("name", name))
		return
	}
	in.Databases = dbs
	if hidden {
		denied[sincehealthy.SourceDatabases] = true
	}

	res := sincehealthy.Build(in)
	res.Notes = sinceHealthyNotes(res.Notes, denied)
	writeJSON(w, http.StatusOK, res)
}

// sinceHealthySource wraps one read; a failed read is reported as not recorded.
func sinceHealthySource[T any](rt *Router, source string, rows []T, limit int, err error) sincehealthy.Source[T] {
	if err != nil {
		rt.logger.Warn("api: since healthy: read failed", slog.String("source", source), slog.String("error", err.Error()))
		return sincehealthy.Source[T]{}
	}
	return sincehealthy.Source[T]{Rows: rows, Recorded: true, Limit: limit}
}

// sinceHealthyNotes marks sources left out for lack of access, which Build
// can only see as missing.
func sinceHealthyNotes(notes []sincehealthy.Note, denied map[string]bool) []sincehealthy.Note {
	seen := map[string]bool{}
	for i := range notes {
		if denied[notes[i].Source] {
			notes[i].State = sinceHealthyNotPermitted
			seen[notes[i].Source] = true
		}
	}
	for _, source := range slices.Sorted(maps.Keys(denied)) {
		if !seen[source] {
			notes = append(notes, sincehealthy.Note{Source: source, State: sinceHealthyNotPermitted})
		}
	}
	return notes
}

// sinceHealthyDatabases reads changes to the linked databases, each under the
// rule of its own read route. hidden is true when anything was left out.
func (rt *Router) sinceHealthyDatabases(r *http.Request, svc *store.DesiredService) (src sincehealthy.Source[sincehealthy.DatabaseChange], hidden bool, err error) {
	src.Recorded = true
	names := map[string]bool{}
	for _, ref := range databaseEnvRefs(svc) {
		names[ref.Database] = true
	}
	for _, db := range slices.Sorted(maps.Keys(names)) {
		denied, err := rt.firstDeniedRef(r, AbilityRead, databaseRefs([]string{db}))
		if err != nil {
			return src, false, err
		}
		if denied != nil {
			hidden = true
			continue
		}
		sensitive := rt.callerHasAbility(r, AbilityReadSensitive) &&
			rt.stillAuthorizedForDatabase(r.Context(), r, dbauthz.ActionRead, "database:"+db)
		hidden = hidden || !sensitive
		rows, err := rt.sinceHealthyDatabaseRows(r.Context(), db, sensitive)
		if err != nil {
			rt.logger.Warn("api: since healthy: database read failed", slog.String("database", db), slog.String("error", err.Error()))
			src.Recorded = false
		}
		src.Rows = append(src.Rows, rows...)
	}
	return src, hidden, nil
}

// sinceHealthyDatabaseRows returns version upgrades and, when sensitive, schema
// changes and the latest password rotation. No values are read.
func (rt *Router) sinceHealthyDatabaseRows(ctx context.Context, db string, sensitive bool) ([]sincehealthy.DatabaseChange, error) {
	var out []sincehealthy.DatabaseChange
	add := func(at time.Time, what, actor string) {
		if !at.IsZero() {
			out = append(out, sincehealthy.DatabaseChange{At: at.UTC(), Database: db, What: what, Actor: actor})
		}
	}
	upgrades, ok := rt.databases.(sinceHealthyUpgradeLister)
	if !ok {
		return nil, errors.New("upgrade history is not available")
	}
	runs, err := upgrades.ListDBUpgradeRuns(ctx, db, sinceHealthyRows)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		at, err := time.Parse(time.RFC3339, run.FinishedAt)
		if err != nil {
			at, _ = time.Parse(time.RFC3339, run.CreatedAt)
		}
		add(at, "version "+run.FromVersion+" to "+run.ToVersion+" ("+run.State+")", run.RequestedBy)
	}
	if !sensitive {
		return out, nil
	}
	if st, ok := rt.databases.(SchemaHistoryStore); ok {
		changes, err := st.ListDatabaseSchemaChanges(ctx, db, sinceHealthyRows)
		if err != nil {
			return out, err
		}
		for _, c := range changes {
			at, _ := time.Parse(time.RFC3339, c.At)
			add(at, "schema", "")
		}
	}
	if st, ok := rt.databases.(sinceHealthyRotationReader); ok {
		rotation, err := st.GetDatabasePasswordRotation(ctx, db)
		if err != nil {
			return out, err
		}
		add(rotation.LastRotatedAt, "password_rotated", "")
	}
	return out, nil
}
