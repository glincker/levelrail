package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// appDatabasePreset marks the logins this file made, the only ones it may drop with their data.
	appDatabasePreset    = "app_database"
	bindPasswordVar      = "DBLOGIN"
	bindURLVar           = "DBURL"
	msgExistingDBMissing = "database not found"
)

type appLoginRequest struct {
	Name string `json:"name"`
}

type appLoginResponse struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

type existingDatabaseOptions struct {
	Engine    string   `json:"engine,omitempty"`
	Databases []string `json:"databases"`
}

func (rt *Router) registerTemplateBindRoutes(mux *http.ServeMux) {
	// ref: 63c030456422
	// Existing databases a template install can reuse.
	mux.HandleFunc("GET /api/v1/service-templates/{id}/existing-databases", rt.requireAbility(AbilityRoot, rt.handleListExistingDatabases))
	// Creates a new database and the login that owns it.
	mux.HandleFunc("POST /api/v1/databases/{name}/app-logins", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionUserCreate, rt.handleCreateAppLogin))
	// Drops an app login and the data it owns.
	mux.HandleFunc("DELETE /api/v1/databases/{name}/app-logins/{login}", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleDeleteAppLogin))
}

// handleListExistingDatabases handles GET /api/v1/service-templates/{id}/existing-databases.
func (rt *Router) handleListExistingDatabases(w http.ResponseWriter, r *http.Request) {
	out := existingDatabaseOptions{Databases: []string{}}
	binding, ok := catalog.DatabaseBindingFor(r.PathValue("id"))
	if ok {
		out.Engine = binding.Engine
		all, err := rt.databases.ListDesiredDatabases(r.Context())
		if err != nil {
			rt.internalError(w, "api: list existing databases failed", err)
			return
		}
		for _, d := range all {
			if d.Engine == binding.Engine {
				out.Databases = append(out.Databases, d.Name)
			}
		}
		slices.Sort(out.Databases)
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) appDatabases(w http.ResponseWriter, r *http.Request) (dbaccess.AppDatabases, *store.DesiredDatabase, bool) {
	users, desired, ok := rt.dbUserTarget(w, r)
	if !ok {
		return nil, nil, false
	}
	apps, ok := users.(dbaccess.AppDatabases)
	if !ok {
		writeError(w, http.StatusBadRequest, "only Postgres, MySQL and MariaDB can hold an app database")
		return nil, nil, false
	}
	return apps, desired, true
}

// handleCreateAppLogin handles POST /api/v1/databases/{name}/app-logins: a new database and its owner.
func (rt *Router) handleCreateAppLogin(w http.ResponseWriter, r *http.Request) {
	var req appLoginRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, errBadBody)
		return
	}
	apps, desired, ok := rt.appDatabases(w, r)
	if !ok {
		return
	}
	password, err := apps.CreateAppDatabase(r.Context(), req.Name)
	if err != nil {
		rt.writeDatabaseAccessError(w, "api: create app database failed", desired.Name, err)
		return
	}
	rec := store.DatabaseAccessUser{
		Database: desired.Name, Role: req.Name, Kind: store.DatabaseAccessKindUser, Preset: appDatabasePreset,
		CreatedBy: rt.accessActor(r).name, CreatedAt: time.Now().UTC().Format(store.DatabaseAccessTimeLayout),
	}
	if rec.ID, err = store.NewDatabaseAccessID(); err == nil {
		err = rt.dbAccess.RecordDatabaseAccessUser(r.Context(), rec)
	}
	if err != nil {
		_ = apps.DropAppDatabase(context.WithoutCancel(r.Context()), req.Name)
		rt.internalError(w, "api: create app database: record failed, rolled back", err, slog.String("name", desired.Name), slog.String("role", req.Name))
		return
	}
	rt.auditDatabaseAccess(r, dbaccess.ActionUserCreate, desired.Name, req.Name, http.StatusCreated)
	noStore(w)
	writeJSON(w, http.StatusCreated, appLoginResponse{Name: req.Name, Password: password})
}

// handleDeleteAppLogin handles DELETE /api/v1/databases/{name}/app-logins/{login}; it drops the data.
func (rt *Router) handleDeleteAppLogin(w http.ResponseWriter, r *http.Request) {
	login := r.PathValue("login")
	if r.URL.Query().Get("confirm") != login {
		writeError(w, http.StatusBadRequest, "pass confirm="+login+" to delete this database and its data")
		return
	}
	apps, desired, ok := rt.appDatabases(w, r)
	if !ok {
		return
	}
	rec, err := rt.dbAccess.GetDatabaseAccessUser(r.Context(), desired.Name, login)
	if err != nil || rec == nil || rec.Preset != appDatabasePreset {
		writeError(w, http.StatusNotFound, "no app database by that name")
		return
	}
	if err := apps.DropAppDatabase(r.Context(), login); err != nil {
		rt.writeDatabaseAccessError(w, "api: delete app database failed", desired.Name, err)
		return
	}
	if err := rt.dbAccess.MarkDatabaseAccessUserRevoked(r.Context(), desired.Name, login, time.Now()); err != nil {
		rt.logger.Warn("api: delete app database: record update failed", slog.String("database", desired.Name), slog.String("error", err.Error()))
	}
	rt.auditDatabaseAccess(r, dbaccess.ActionUserDelete, desired.Name, login, http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}

// existingBindTarget checks the chosen database can serve this template where it will run.
func (rt *Router) existingBindTarget(w http.ResponseWriter, r *http.Request, binding catalog.DatabaseBinding, name, nodeID string) (*store.DesiredDatabase, bool) {
	d, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	switch {
	case errors.Is(err, store.ErrDatabaseNotFound):
		writeError(w, http.StatusBadRequest, msgExistingDBMissing)
	case err != nil:
		rt.internalError(w, "api: install template: check database failed", err, slog.String("database", name))
	case d.Engine != binding.Engine:
		writeError(w, http.StatusBadRequest, "this template needs a "+binding.Engine+" database")
	case d.NodeID != nodeID:
		writeError(w, http.StatusBadRequest, "database "+name+" runs on another server, install the app there or pick another database")
	case rt.composeSecrets == nil:
		writeError(w, http.StatusBadRequest, "no secrets master key is configured")
	default:
		return d, true
	}
	return nil, false
}

// bindExistingDatabase makes the app's own login and database, then points the compose file at them.
// undo removes both again, for a deploy that did not happen.
func (rt *Router) bindExistingDatabase(w http.ResponseWriter, r *http.Request, app string, binding catalog.DatabaseBinding, d *store.DesiredDatabase, body []byte) (out []byte, undo func(), ok bool) {
	login := strings.ReplaceAll(app, "-", "_")
	path := "/api/v1/databases/" + url.PathEscape(d.Name) + "/app-logins"
	code, raw, err := rt.callAsCaller(r, http.MethodPost, path, appLoginRequest{Name: login})
	if err != nil {
		rt.internalError(w, "api: install template: create app database failed", err, slog.String("database", d.Name))
		return nil, nil, false
	}
	if code != http.StatusCreated {
		writeError(w, code, "existing database: "+errorMessage(raw, code))
		return nil, nil, false
	}
	undo = func() {
		c, _, derr := rt.callAsCaller(r, http.MethodDelete, path+"/"+url.PathEscape(login)+"?confirm="+url.QueryEscape(login), nil)
		if derr != nil || c != http.StatusNoContent {
			rt.logger.Warn("api: install template: remove app database after failed deploy failed", slog.String("database", d.Name), slog.String("role", login), slog.Int("status", c))
		}
	}
	var created appLoginResponse
	if err := json.Unmarshal(raw, &created); err != nil {
		undo()
		rt.internalError(w, "api: install template: read app database reply failed", err)
		return nil, nil, false
	}
	tls := rt.databaseTLSEnabled(r.Context(), *d)
	mode := pgSSLModePrefer
	if tls {
		mode = pgSSLModeRequire
	}
	port, _ := database.ContainerPort(d.Engine)
	if p, has := database.TLSContainerPort(d.Engine); tls && has && p != 0 {
		port = p
	}
	host := database.ContainerName(d.Name)
	secretValues := map[string]string{
		bindPasswordVar: created.Password,
		bindURLVar:      databaseUserURL(d.Engine, login, created.Password, host, port, login, mode),
	}
	if err := secrets.AppNamespace(app); err != nil {
		undo()
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, nil, false
	}
	for key, value := range secretValues {
		if err := rt.composeSecrets.SetValue(r.Context(), app, composeSecretStorageKey("PASSWORD", key), value); err != nil {
			undo()
			rt.internalError(w, "api: install template: store database credential failed", err, slog.String("name", app))
			return nil, nil, false
		}
	}
	out, err = binding.BindExisting(body, existingBindingValues(host, port, login))
	if err != nil {
		undo()
		rt.internalError(w, "api: install template: apply database binding failed", err, slog.String("name", app))
		return nil, nil, false
	}
	return out, undo, true
}

// existingBindingValues gives each bound field its value; credentials arrive through secrets.
func existingBindingValues(host string, port int, login string) func(string) (string, bool) {
	return func(field string) (string, bool) {
		switch field {
		case "host":
			return host, true
		case "port":
			return strconv.Itoa(port), true
		case "database", "username":
			return login, true
		case catalog.BindingFieldPassword:
			return "${SERVICE_PASSWORD_" + bindPasswordVar + "}", true
		case catalog.BindingFieldURL:
			return "${SERVICE_PASSWORD_" + bindURLVar + "}", true
		}
		return "", false
	}
}
