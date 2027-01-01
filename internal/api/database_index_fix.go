package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/dbadvisor"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

const (
	indexFixCreate    = "create"
	indexFixDrop      = "drop"
	indexFixListLimit = 20

	msgIndexFixBusy = "an index change is already running on this database; wait for it to finish"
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
	// ref: 599fc2decf40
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

// liveIndexFixes holds the changes this process is executing, so a restart cannot leave one "running" forever.
var liveIndexFixes sync.Map

// closeAbandonedIndexFixes fails changes recorded as running that this process is not executing.
func (rt *Router) closeAbandonedIndexFixes(ctx context.Context, st indexFixStore, database string) {
	fixes, err := st.ListIndexFixes(ctx, database, indexFixListLimit)
	if err != nil {
		rt.logger.Warn("api: index fix: list failed", slog.String("database", database), slog.String("error", err.Error()))
		return
	}
	for _, f := range fixes {
		if _, live := liveIndexFixes.Load(f.ID); f.State != store.IndexFixRunning || live {
			continue
		}
		f.State, f.Error = store.IndexFixFailed, "the control plane restarted during this change"
		if err := st.SaveIndexFix(ctx, f); err != nil {
			rt.logger.Warn("api: index fix: close failed", slog.String("id", f.ID), slog.String("error", err.Error()))
		}
	}
}

// runIndexFix records the change and applies its scripts in order in the background. failState is
// where it ends when one fails, so a failed undo can be tried again.
func (rt *Router) runIndexFix(w http.ResponseWriter, r *http.Request, pg dbaccess.Postgres, st indexFixStore, fix store.IndexFix, scripts []string, doneState, failState string) {
	rt.closeAbandonedIndexFixes(r.Context(), st, fix.Database)
	fix.State, fix.Error = store.IndexFixRunning, ""
	// Marked live before the row says running, so a concurrent list cannot call it abandoned.
	if _, busy := liveIndexFixes.LoadOrStore(fix.ID, struct{}{}); busy {
		writeError(w, http.StatusConflict, msgIndexFixBusy)
		return
	}
	if err := st.SaveIndexFix(r.Context(), fix); err != nil {
		liveIndexFixes.Delete(fix.ID)
		if errors.Is(err, store.ErrIndexFixBusy) {
			writeError(w, http.StatusConflict, msgIndexFixBusy)
			return
		}
		rt.internalError(w, "api: index fix: record failed", err, slog.String("database", fix.Database))
		return
	}
	ctx := context.WithoutCancel(r.Context())
	accepted := toIndexFixResource(fix)
	go func() {
		defer liveIndexFixes.Delete(fix.ID)
		defer safego.RecoverThen("index fix", func() {
			fix.State, fix.Error = failState, panicRunMessage
			rt.logPanicRowError(fix.ID, st.SaveIndexFix(context.Background(), fix))
		})
		fix.State = doneState
		for _, script := range scripts {
			if _, err := pg.RunScript(ctx, script); err != nil {
				fix.State, fix.Error = failState, err.Error()
				// A name that was taken in the meantime is not this change's leftover.
				if fix.Action == indexFixCreate && doneState == store.IndexFixSucceeded && !strings.Contains(fix.Error, "already exists") {
					rt.dropInvalidIndex(ctx, pg, fix.Schema, fix.Index)
				}
				break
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
		if info.Used {
			writeError(w, http.StatusConflict, "queries use this index, so it is not dropped here; run the advisor again")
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
		out, err = pg.RunScript(r.Context(), dbadvisor.IndexDefScript(req.Schema, fix.Index))
		if err != nil {
			rt.internalError(w, "api: index fix: read index failed", err)
			return
		}
		if info, found := dbadvisor.ParseIndexInfo(out); found && info.Valid {
			writeError(w, http.StatusConflict, "this index already exists")
			return
		} else if found {
			writeError(w, http.StatusConflict, "this index is still being built, or an earlier build failed; wait, or undo the failed change first")
			return
		}
		script = dbadvisor.CreateIndexScript(req.Schema, req.Table, fix.Index, cols)
	}
	rt.runIndexFix(w, r, pg, st, fix, []string{script}, store.IndexFixSucceeded, store.IndexFixFailed)
}

// undoIndexScripts are the steps that take fix back from what the catalog shows now. A refusal is a
// message for the caller.
func undoIndexScripts(fix store.IndexFix, now dbadvisor.IndexInfo, found bool) (scripts []string, refusal string) {
	drop := dbadvisor.DropIndexScript(fix.Schema, fix.Index)
	if fix.Action == indexFixCreate {
		switch {
		case !found:
			return nil, ""
		case fix.State == store.IndexFixFailed && now.Valid:
			return nil, "this index is complete and may not come from this change; drop it as an unused index instead"
		}
		return []string{drop}, ""
	}
	if found && now.Valid {
		return nil, ""
	}
	recreate, err := dbadvisor.RecreateIndexScript(fix.Definition)
	if err != nil {
		return nil, err.Error()
	}
	if found {
		// A drop that stopped partway leaves an index that is no longer used but keeps the name.
		return []string{drop, recreate}, ""
	}
	return []string{recreate}, ""
}

// handleUndoIndexFix reverses one succeeded index change.
// A failed change can be undone too: it may have left an unusable index behind.
func (rt *Router) handleUndoIndexFix(w http.ResponseWriter, r *http.Request) {
	pg, st, ok := rt.indexFixTarget(w, r)
	if !ok {
		return
	}
	rt.closeAbandonedIndexFixes(r.Context(), st, r.PathValue("name"))
	fix, err := st.GetIndexFix(r.Context(), r.PathValue("name"), r.PathValue("id"))
	if errors.Is(err, store.ErrIndexFixNotFound) {
		writeError(w, http.StatusNotFound, "no such index change")
		return
	}
	if err != nil {
		rt.internalError(w, "api: index fix: load failed", err)
		return
	}
	if fix.State != store.IndexFixSucceeded && fix.State != store.IndexFixFailed {
		writeError(w, http.StatusConflict, "only a finished or failed change can be undone")
		return
	}
	out, err := pg.RunScript(r.Context(), dbadvisor.IndexDefScript(fix.Schema, fix.Index))
	if err != nil {
		rt.internalError(w, "api: index fix: read index failed", err)
		return
	}
	info, found := dbadvisor.ParseIndexInfo(out)
	scripts, refusal := undoIndexScripts(fix, info, found)
	if refusal != "" {
		writeError(w, http.StatusConflict, refusal)
		return
	}
	rt.runIndexFix(w, r, pg, st, fix, scripts, store.IndexFixUndone, fix.State)
}

// handleListIndexFixes lists index changes and whether each can be undone.
func (rt *Router) handleListIndexFixes(w http.ResponseWriter, r *http.Request) {
	out := []indexFixResource{}
	if st, ok := rt.databases.(indexFixStore); ok {
		rt.closeAbandonedIndexFixes(r.Context(), st, r.PathValue("name"))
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
