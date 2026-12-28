package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/dbadvisor"
	"github.com/glincker/levelrail/internal/store"
)

const (
	indexFixCreate    = "create"
	indexFixDrop      = "drop"
	indexFixListLimit = 20
)

type indexFixStore interface {
	SaveIndexFix(ctx context.Context, f store.IndexFix) error
	GetIndexFix(ctx context.Context, database, id string) (store.IndexFix, error)
	ListIndexFixes(ctx context.Context, database string, limit int) ([]store.IndexFix, error)
}

type indexFixRequest struct {
	Action string `json:"action"`
	Schema string `json:"schema"`
	// Index is the index to drop.
	Index string `json:"index,omitempty"`
	// Table and Constraint name the foreign key that needs an index.
	Table      string `json:"table,omitempty"`
	Constraint string `json:"constraint,omitempty"`
}

type indexFixResource struct {
	ID         string `json:"id"`
	Action     string `json:"action"`
	Schema     string `json:"schema"`
	Table      string `json:"table,omitempty"`
	Index      string `json:"index"`
	Definition string `json:"definition,omitempty"`
	State      string `json:"state"`
	Error      string `json:"error,omitempty"`
	CreatedAt  string `json:"created_at"`
}

func toIndexFixResource(f store.IndexFix) indexFixResource {
	return indexFixResource{ID: f.ID, Action: f.Action, Schema: f.Schema, Table: f.Table, Index: f.Index, Definition: f.Definition, State: f.State, Error: f.Error, CreatedAt: f.CreatedAt.UTC().Format(time.RFC3339)}
}

func (rt *Router) indexFixTarget(w http.ResponseWriter, r *http.Request) (dbaccess.Postgres, indexFixStore, bool) {
	st, ok := rt.databases.(indexFixStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "index changes are not available on this control plane")
		return dbaccess.Postgres{}, nil, false
	}
	pg, _, ok := rt.dbAccessTarget(w, r)
	return pg, st, ok
}

// runIndexFix records the change and applies script in the background.
func (rt *Router) runIndexFix(w http.ResponseWriter, r *http.Request, pg dbaccess.Postgres, st indexFixStore, fix store.IndexFix, script, doneState string) {
	fix.State, fix.Error = store.IndexFixRunning, ""
	if err := st.SaveIndexFix(r.Context(), fix); err != nil {
		rt.internalError(w, "api: index fix: record failed", err, slog.String("database", fix.Database))
		return
	}
	ctx := context.WithoutCancel(r.Context())
	accepted := toIndexFixResource(fix)
	go func() {
		fix.State = doneState
		if _, err := pg.RunScript(ctx, script); err != nil {
			fix.State, fix.Error = store.IndexFixFailed, err.Error()
			if fix.Action == indexFixCreate {
				rt.dropInvalidIndex(ctx, pg, fix.Schema, fix.Index)
			}
		}
		if err := st.SaveIndexFix(ctx, fix); err != nil {
			rt.logger.Warn("api: index fix: finish failed", slog.String("id", fix.ID), slog.String("error", err.Error()))
		}
	}()
	rt.auditDatabaseAccess(r, "database.index_fix", fix.Database, fix.Action+" "+fix.Schema+"."+fix.Index, http.StatusAccepted)
	writeJSON(w, http.StatusAccepted, accepted)
}

// dropInvalidIndex removes the leftover of a failed concurrent build, and only that.
func (rt *Router) dropInvalidIndex(ctx context.Context, pg dbaccess.Postgres, schema, index string) {
	out, err := pg.RunScript(ctx, dbadvisor.IndexDefScript(schema, index))
	if info, ok := dbadvisor.ParseIndexInfo(out); err == nil && ok && !info.Valid {
		_, err = pg.RunScript(ctx, dbadvisor.DropIndexScript(schema, index))
	}
	if err != nil {
		rt.logger.Warn("api: index fix: cleanup failed", slog.String("index", index), slog.String("error", err.Error()))
	}
}

// handleStartIndexFix starts one reviewed index change on the database.
func (rt *Router) handleStartIndexFix(w http.ResponseWriter, r *http.Request) {
	var req indexFixRequest
	if !decodeReq(w, r, &req) {
		return
	}
	drop := req.Action == indexFixDrop && req.Index != ""
	create := req.Action == indexFixCreate && req.Table != "" && req.Constraint != ""
	if req.Schema == "" || (!drop && !create) {
		writeError(w, http.StatusBadRequest, "set action drop with schema and index, or create with schema, table and constraint")
		return
	}
	id, err := store.NewDatabaseAccessID()
	if err != nil {
		rt.internalError(w, "api: index fix: new id failed", err)
		return
	}
	pg, st, ok := rt.indexFixTarget(w, r)
	if !ok {
		return
	}
	fix := store.IndexFix{ID: id, Database: r.PathValue("name"), Schema: req.Schema, Table: req.Table, Index: req.Index, Action: req.Action, RequestedBy: rt.accessActor(r).name, CreatedAt: time.Now()}
	var script string
	if drop {
		out, err := pg.RunScript(r.Context(), dbadvisor.IndexDefScript(req.Schema, req.Index))
		if err != nil {
			rt.internalError(w, "api: index fix: read index failed", err)
			return
		}
		info, found := dbadvisor.ParseIndexInfo(out)
		if !found {
			writeError(w, http.StatusNotFound, "no such index")
			return
		}
		if info.Protected {
			writeError(w, http.StatusConflict, "this index enforces a key or constraint and cannot be dropped here")
			return
		}
		fix.Definition, script = info.Definition, dbadvisor.DropIndexScript(req.Schema, req.Index)
	} else {
		out, err := pg.RunScript(r.Context(), dbadvisor.FKColumnsScript(req.Schema, req.Table, req.Constraint))
		if err != nil {
			rt.internalError(w, "api: index fix: read constraint failed", err)
			return
		}
		cols := dbadvisor.ParseColumns(out)
		if len(cols) == 0 {
			writeError(w, http.StatusNotFound, "no such foreign key")
			return
		}
		fix.Index = dbadvisor.IndexName(req.Table, cols)
		script = dbadvisor.CreateIndexScript(req.Schema, req.Table, fix.Index, cols)
	}
	rt.runIndexFix(w, r, pg, st, fix, script, store.IndexFixSucceeded)
}

// handleUndoIndexFix reverses one succeeded index change.
func (rt *Router) handleUndoIndexFix(w http.ResponseWriter, r *http.Request) {
	pg, st, ok := rt.indexFixTarget(w, r)
	if !ok {
		return
	}
	fix, err := st.GetIndexFix(r.Context(), r.PathValue("name"), r.PathValue("id"))
	if errors.Is(err, store.ErrIndexFixNotFound) {
		writeError(w, http.StatusNotFound, "no such index change")
		return
	}
	if err != nil {
		rt.internalError(w, "api: index fix: load failed", err)
		return
	}
	if fix.State != store.IndexFixSucceeded {
		writeError(w, http.StatusConflict, "only a finished change can be undone")
		return
	}
	script := dbadvisor.DropIndexScript(fix.Schema, fix.Index)
	if fix.Action == indexFixDrop {
		script, err = dbadvisor.RecreateIndexScript(fix.Definition)
		if err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
	}
	rt.runIndexFix(w, r, pg, st, fix, script, store.IndexFixUndone)
}

// handleListIndexFixes lists index changes and whether each can be undone.
func (rt *Router) handleListIndexFixes(w http.ResponseWriter, r *http.Request) {
	out := []indexFixResource{}
	if st, ok := rt.databases.(indexFixStore); ok {
		fixes, err := st.ListIndexFixes(r.Context(), r.PathValue("name"), indexFixListLimit)
		if err != nil {
			rt.internalError(w, "api: index fix: list failed", err)
			return
		}
		for _, f := range fixes {
			out = append(out, toIndexFixResource(f))
		}
	}
	writeJSON(w, http.StatusOK, map[string][]indexFixResource{"fixes": out})
}
