package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/store"
)

// Audit actions for the Postgres extension manager.
const (
	AuditActionDatabaseExtensionEnable  = "database.extension.enable"
	AuditActionDatabaseExtensionDisable = "database.extension.disable"
)

const errExtensionsPostgresOnly = "extensions are managed for PostgreSQL databases only"

type databaseExtensionsResponse struct {
	Database   string               `json:"database"`
	Extensions []dbaccess.Extension `json:"extensions"`
}

// extensionsTarget resolves the running Postgres container, writing the error response itself on failure.
func (rt *Router) extensionsTarget(w http.ResponseWriter, r *http.Request) (dbaccess.Postgres, *store.DesiredDatabase, bool) {
	// ref: 8f0517bf8ac1
	var none dbaccess.Postgres
	desired, ok := rt.dbAccessDatabase(w, r)
	if !ok {
		return none, nil, false
	}
	if desired.Engine != store.EnginePostgres {
		writeError(w, http.StatusBadRequest, errExtensionsPostgresOnly)
		return none, desired, false
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "exec is not configured on this control plane")
		return none, desired, false
	}
	nodeRuntime, state, ok := rt.resolveDatabaseExecContainer(w, r, desired.Name, desired.NodeID)
	if !ok {
		return none, desired, false
	}
	return dbaccess.Postgres{Exec: nodeRuntime, ContainerID: state.ID, Admin: desired.Name, Database: desired.Name}, desired, true
}

func (rt *Router) writeExtensionError(w http.ResponseWriter, name string, err error) {
	var se *dbaccess.StatementError
	switch {
	case errors.Is(err, dbaccess.ErrExtensionName):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, dbaccess.ErrExtensionUnknown):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, dbaccess.ErrExtensionNotLoaded), errors.Is(err, dbaccess.ErrExtensionProtected):
		writeError(w, http.StatusConflict, err.Error())
	case errors.As(err, &se):
		// The engine's own text names the dependent objects, so the operator sees why a drop was refused.
		writeError(w, http.StatusConflict, se.Message)
	default:
		rt.internalError(w, "api: database extensions failed", err, slog.String("name", name))
	}
}

// handleListDatabaseExtensions lists every extension the server ships, with its default and installed version.
func (rt *Router) handleListDatabaseExtensions(w http.ResponseWriter, r *http.Request) {
	pg, d, ok := rt.extensionsTarget(w, r)
	if !ok {
		return
	}
	exts, err := pg.ListExtensions(r.Context())
	if err != nil {
		rt.writeExtensionError(w, d.Name, err)
		return
	}
	writeJSON(w, http.StatusOK, databaseExtensionsResponse{Database: d.Name, Extensions: exts})
}

// handleEnableDatabaseExtension installs an available PostgreSQL extension such as vector or pg_trgm.
func (rt *Router) handleEnableDatabaseExtension(w http.ResponseWriter, r *http.Request) {
	pg, d, ok := rt.extensionsTarget(w, r)
	if !ok {
		return
	}
	ext, err := pg.EnableExtension(r.Context(), r.PathValue("ext"))
	if err != nil {
		rt.writeExtensionError(w, d.Name, err)
		return
	}
	rt.auditDatabaseExtension(r, AuditActionDatabaseExtensionEnable, AbilityWrite, d.Name, ext.Name, false)
	writeJSON(w, http.StatusOK, ext)
}

// handleDisableDatabaseExtension drops an installed extension and refuses while objects depend on it.
// Query cascade=true also drops them, which needs the sensitive write ability.
// ?cascade=true also drops dependent objects, so it needs the sensitive write ability.
func (rt *Router) handleDisableDatabaseExtension(w http.ResponseWriter, r *http.Request) {
	cascade := r.URL.Query().Get("cascade") == "true"
	if cascade && !rt.callerHasAbility(r, AbilityWriteSensitive) {
		writeError(w, http.StatusForbidden, "dropping with cascade needs the sensitive write ability")
		return
	}
	pg, d, ok := rt.extensionsTarget(w, r)
	if !ok {
		return
	}
	name := r.PathValue("ext")
	if err := pg.DisableExtension(r.Context(), name, cascade); err != nil {
		rt.writeExtensionError(w, d.Name, err)
		return
	}
	ability := AbilityWrite
	if cascade {
		ability = AbilityWriteSensitive
	}
	rt.auditDatabaseExtension(r, AuditActionDatabaseExtensionDisable, ability, d.Name, name, cascade)
	writeJSON(w, http.StatusOK, dbaccess.Extension{Name: name})
}

func (rt *Router) auditDatabaseExtension(r *http.Request, action, ability, database, ext string, cascade bool) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: database extension audit id failed", slog.String("error", err.Error()))
		return
	}
	detail, _ := json.Marshal(map[string]any{"database": database, "extension": ext, "cascade": cascade})
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: ability, Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     action, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: database extension audit save failed", slog.String("error", err.Error()), slog.String("name", database))
	}
}
