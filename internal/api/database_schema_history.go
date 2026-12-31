package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbschema"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const schemaHistoryList = 100

// A schema read that did not happen, so the stored check says nothing about now.
var (
	errSchemaReadBusy   = errors.New("the schema is already being read")
	errSchemaNotRunning = errors.New("the database is not running")
)

// SchemaHistoryStore persists schema snapshots and the changes between them.
type SchemaHistoryStore interface {
	GetDatabaseSchemaState(ctx context.Context, database string) (string, time.Time, error)
	SaveDatabaseSchemaState(ctx context.Context, database, snapshot string, change *store.DatabaseSchemaChange, keep int) error
	ListDatabaseSchemaChanges(ctx context.Context, database string, limit int) ([]store.DatabaseSchemaChange, error)
	ListDesiredDatabases(ctx context.Context) ([]store.DesiredDatabase, error)
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
	LatestDeployActivity(ctx context.Context) (map[string]time.Time, error)
}

type schemaChangeResource struct {
	At      string            `json:"at"`
	Deploys []string          `json:"deploys"`
	Changes []dbschema.Change `json:"changes"`
}

type schemaHistoryResource struct {
	CheckedAt string                 `json:"checked_at,omitempty"`
	Changes   []schemaChangeResource `json:"changes"`
}

// handleGetSchemaHistory returns the schema change timeline of a database.
// handleGetSchemaHistory handles GET /api/v1/databases/{name}/schema-history.
func (rt *Router) handleGetSchemaHistory(w http.ResponseWriter, r *http.Request) {
	// ref: d4e6ecd35642
	st, ok := rt.databases.(SchemaHistoryStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "schema history is not configured")
		return
	}
	name := r.PathValue("name")
	_, checked, err := st.GetDatabaseSchemaState(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: schema history: load state failed", err, slog.String("name", name))
		return
	}
	rows, err := st.ListDatabaseSchemaChanges(r.Context(), name, schemaHistoryList)
	if err != nil {
		rt.internalError(w, "api: list schema history failed", err, slog.String("name", name))
		return
	}
	out := schemaHistoryResource{Changes: make([]schemaChangeResource, 0, len(rows))}
	if !checked.IsZero() {
		out.CheckedAt = checked.UTC().Format(time.RFC3339)
	}
	for _, row := range rows {
		c := schemaChangeResource{At: row.At}
		if err := json.Unmarshal([]byte(row.Changes), &c.Changes); err != nil {
			rt.internalError(w, "api: schema history: decode changes failed", err, slog.String("name", name))
			return
		}
		if err := json.Unmarshal([]byte(row.Deploys), &c.Deploys); err != nil {
			rt.internalError(w, "api: schema history: decode deploys failed", err, slog.String("name", name))
			return
		}
		// An empty entry only marks where the history begins.
		if len(c.Changes) > 0 {
			out.Changes = append(out.Changes, c)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func schemaHistoryDialect(engine string) (dbviewer.Dialect, bool) {
	switch engine {
	case store.EnginePostgres:
		return dbviewer.DialectPostgres, true
	case store.EngineMySQL:
		return dbviewer.DialectMySQL, true
	case store.EngineMariaDB:
		return dbviewer.DialectMariaDB, true
	}
	return "", false
}

// RunSchemaHistory reads managed PostgreSQL, MySQL and MariaDB schemas after deploys and on an interval, until ctx ends.
func (rt *Router) RunSchemaHistory(ctx context.Context) {
	st, ok := rt.databases.(SchemaHistoryStore)
	if !ok || rt.execRuntime == nil {
		return
	}
	every := func(ctx context.Context) time.Duration {
		return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDatabasesSchemaHistoryCheckSeconds)) * time.Second
	}
	footprint.AfterVar(ctx, every(ctx), every, func(ctx context.Context) {
		if err := rt.schemaHistoryPass(ctx, st, time.Now()); err != nil && ctx.Err() == nil {
			rt.logger.Warn("api: schema history pass failed", slog.String("error", err.Error()))
		}
	})
}

func (rt *Router) schemaHistoryPass(ctx context.Context, st SchemaHistoryStore, now time.Time) error {
	databases, err := st.ListDesiredDatabases(ctx)
	if err != nil {
		return fmt.Errorf("list databases: %w", err)
	}
	services, err := st.ListDesiredServices(ctx)
	if err != nil {
		return fmt.Errorf("list apps: %w", err)
	}
	activity, err := st.LatestDeployActivity(ctx)
	if err != nil {
		return fmt.Errorf("list deploy activity: %w", err)
	}
	interval := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDatabasesSchemaHistoryIntervalHours)) * time.Hour
	for _, d := range databases {
		if _, ok := schemaHistoryDialect(d.Engine); !ok || d.Suspended {
			continue
		}
		var apps []string
		for _, s := range services {
			for _, ref := range s.DatabaseEnv {
				if ref.Database == d.Name {
					apps = append(apps, s.Name)
					break
				}
			}
		}
		_, checked, err := st.GetDatabaseSchemaState(ctx, d.Name)
		if err != nil {
			return err
		}
		deployed := dbschema.DeploysSince(apps, activity, checked)
		if !dbschema.SnapshotDue(checked, now, interval, deployed) {
			continue
		}
		if err := rt.readSchema(ctx, st, d, apps, activity); err != nil && !errors.Is(err, errSchemaReadBusy) && !errors.Is(err, errSchemaNotRunning) {
			rt.logger.Warn("api: schema history: read failed", slog.String("database", d.Name), slog.String("error", err.Error()))
		}
	}
	return nil
}

// readSchema reads d now and records what changed. A database already being read
// is left to that read and returns errSchemaReadBusy.
func (rt *Router) readSchema(ctx context.Context, st SchemaHistoryStore, d store.DesiredDatabase, apps []string, activity map[string]time.Time) error {
	if _, busy := rt.schemaReads.LoadOrStore(d.Name, true); busy {
		return errSchemaReadBusy
	}
	defer rt.schemaReads.Delete(d.Name)
	previous, checked, err := st.GetDatabaseSchemaState(ctx, d.Name)
	if err != nil {
		return err
	}
	return rt.recordSchema(ctx, st, d, previous, dbschema.DeploysSince(apps, activity, checked))
}

func (rt *Router) recordSchema(ctx context.Context, st SchemaHistoryStore, d store.DesiredDatabase, previous string, deployed []string) error {
	node, err := rt.execRuntime(d.NodeID)
	if err != nil {
		return err
	}
	state, err := node.InspectByName(ctx, databaseContainerName(d.Name))
	if err != nil {
		return err
	}
	if state == nil || !state.Running {
		return errSchemaNotRunning
	}
	timeout := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDatabasesSchemaDiffTimeoutSeconds)) * time.Second
	limits := rt.databaseViewerLimits(ctx)
	limits.Timeout = timeout
	readCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dialect, _ := schemaHistoryDialect(d.Engine)
	read := dbschema.Read
	if dialect != dbviewer.DialectPostgres {
		read = dbschema.ReadMySQL
	}
	snap, err := read(readCtx, dbviewer.Target{
		Exec: node, ContainerID: state.ID, Dialect: dialect, Limits: limits,
		SuperuserReads: rt.runtimeSettings.ExplorerSuperuserReads(ctx),
	}, rt.runtimeSettings.Int(ctx, runtimesettings.KeyDatabasesSchemaDiffMaxObjects))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	var change *store.DatabaseSchemaChange
	var dropped []string
	if previous != "" {
		var base dbschema.Snapshot
		if err := json.Unmarshal([]byte(previous), &base); err != nil {
			return fmt.Errorf("decode previous snapshot: %w", err)
		}
		if diff := dbschema.Diff(base, snap); len(diff.Changes) > 0 {
			changes, err := json.Marshal(diff.Changes)
			if err != nil {
				return err
			}
			deploys, err := json.Marshal(deployed)
			if err != nil {
				return err
			}
			change = &store.DatabaseSchemaChange{Changes: string(changes), Deploys: string(deploys)}
			dropped = dbschema.DroppedData(diff.Changes)
		}
	}
	if change == nil {
		rows, err := st.ListDatabaseSchemaChanges(ctx, d.Name, 1)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			// The first entry proves from when on "no change" means something.
			change = &store.DatabaseSchemaChange{Changes: "[]", Deploys: "[]"}
		}
	}
	if err := st.SaveDatabaseSchemaState(ctx, d.Name, string(raw), change, rt.runtimeSettings.Int(ctx, runtimesettings.KeyDatabasesSchemaHistoryKeep)); err != nil {
		return err
	}
	if len(dropped) > 0 {
		text := fmt.Sprintf("Database %s: data was dropped from the schema (%s)", d.Name, strings.Join(dropped, ", "))
		if len(deployed) > 0 {
			text += " after a deploy of " + strings.Join(deployed, ", ")
		}
		rt.sendSecurityNotice(text)
	}
	return nil
}
