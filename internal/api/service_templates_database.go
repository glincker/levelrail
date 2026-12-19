package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/store"
)

// templateManagedDatabase describes the swap a template detail offers.
type templateManagedDatabase struct {
	Engine  string `json:"engine"`
	Version string `json:"version"`
	Service string `json:"service"`
}

func managedDatabaseInfo(templateID string) *templateManagedDatabase {
	// ref: 75de49b414af
	b, ok := catalog.DatabaseBindingFor(templateID)
	if !ok {
		return nil
	}
	return &templateManagedDatabase{Engine: b.Engine, Version: b.Version, Service: b.Service}
}

type managedDatabaseCreate struct {
	Name    string `json:"name"`
	Engine  string `json:"engine"`
	Version string `json:"version"`
	// NodeID is always sent: an absent key would let placement pick a node away from the app.
	NodeID    string `json:"node_id"`
	ProjectID string `json:"project_id,omitempty"`
}

// managedDatabaseName is hyphen free so it never matches a derived "<app>-<service>" name.
func managedDatabaseName(app, requested string) (string, error) {
	if requested == "" {
		return strings.ReplaceAll(app, "-", "") + "db", nil
	}
	if requested == app || strings.HasPrefix(requested, app+"-") {
		return "", errors.New("database_name must differ from the app name and must not start with it followed by a dash")
	}
	return requested, nil
}

// managedDatabaseFree writes a refusal and returns false when name is already a database.
func (rt *Router) managedDatabaseFree(w http.ResponseWriter, r *http.Request, name string) bool {
	_, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		taken, terr := rt.nameTakenByOtherKind(r.Context(), name, store.NameKindDatabase, true)
		if terr != nil {
			rt.internalError(w, "api: install template: check database name failed", terr, slog.String("database", name))
			return false
		}
		if taken {
			writeError(w, http.StatusConflict, "database_name "+name+" is not available; choose another")
			return false
		}
		return true
	}
	if err != nil {
		rt.internalError(w, "api: install template: check database failed", err, slog.String("database", name))
		return false
	}
	rt.writeDatabaseNameTaken(w, r, "a database named "+name+" already exists; choose another database_name", name)
	return false
}

// createManagedDatabase goes through the REST route so authz, quota, audit and agent limits apply.
func (rt *Router) createManagedDatabase(w http.ResponseWriter, r *http.Request, req managedDatabaseCreate) bool {
	code, body, err := rt.callAsCaller(r, http.MethodPost, "/api/v1/databases", req)
	if err != nil {
		rt.internalError(w, "api: install template: create database failed", err, slog.String("database", req.Name))
		return false
	}
	switch {
	case code == http.StatusAccepted:
		writeError(w, http.StatusConflict, "creating database "+req.Name+" is waiting for approval; approving it leaves an unused database, so remove it or install with another database_name")
		return false
	case code != http.StatusCreated:
		writeError(w, code, "managed database: "+errorMessage(body, code))
		return false
	}
	return true
}

// removeUnusedDatabase undoes a create from this request after the app deploy failed.
// It keeps the database, and returns false, if a service links to it or removal is refused.
func (rt *Router) removeUnusedDatabase(r *http.Request, name string) bool {
	users, err := rt.appsUsingDatabase(context.WithoutCancel(r.Context()), name)
	if err != nil || len(users) > 0 {
		rt.logger.Warn("api: install template: kept database after failed deploy", slog.String("database", name), slog.Int("apps", len(users)))
		return false
	}
	path := "/api/v1/databases/" + url.PathEscape(name)
	// Purge first: a kept volume would block a retry under the same name.
	code, _, err := rt.callAsCaller(r, http.MethodDelete, path+"?delete_data=true&confirm="+url.QueryEscape(name), nil)
	if err == nil && code != http.StatusNoContent {
		code, _, err = rt.callAsCaller(r, http.MethodDelete, path, nil)
	}
	if err != nil || code != http.StatusNoContent {
		rt.logger.Warn("api: install template: remove database after failed deploy failed", slog.String("database", name), slog.Int("status", code))
		return false
	}
	return true
}

// deployErrorBuffer holds a deploy error until cleanup is known.
type deployErrorBuffer struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (b *deployErrorBuffer) Header() http.Header         { return b.header }
func (b *deployErrorBuffer) WriteHeader(code int)        { b.code = code }
func (b *deployErrorBuffer) Write(p []byte) (int, error) { return b.body.Write(p) }

// failManagedInstall removes the new database and relays the deploy error, naming a leftover.
func (rt *Router) failManagedInstall(w http.ResponseWriter, r *http.Request, failed *deployErrorBuffer, name string) {
	code := cmp.Or(failed.code, http.StatusInternalServerError)
	if !rt.removeUnusedDatabase(r, name) {
		writeError(w, code, errorMessage(failed.body.Bytes(), code)+"; database "+name+" was left behind, remove it if unused")
		return
	}
	maps.Copy(w.Header(), failed.header)
	w.WriteHeader(code)
	if _, err := w.Write(failed.body.Bytes()); err != nil {
		rt.logger.Warn("api: install template: write deploy error failed", slog.String("database", name), slog.String("error", err.Error()))
	}
}

// managedDatabaseLinks turns a binding into per service database env refs.
func managedDatabaseLinks(b catalog.DatabaseBinding, database string) map[string]map[string]store.DatabaseEnvRef {
	out := make(map[string]map[string]store.DatabaseEnvRef, len(b.Env))
	for svc, vars := range b.Env {
		refs := make(map[string]store.DatabaseEnvRef, len(vars))
		for v, field := range vars {
			refs[v] = store.DatabaseEnvRef{Database: database, Field: field}
		}
		out[svc] = refs
	}
	return out
}

// applyDatabaseLinks keeps the links a previous deploy had for variables the compose file
// does not set, then adds the links this install asked for.
func applyDatabaseLinks(app string, services, previous []store.DesiredService, links map[string]map[string]store.DatabaseEnvRef) {
	prev := make(map[string]map[string]store.DatabaseEnvRef, len(previous))
	for _, p := range previous {
		prev[p.Name] = p.DatabaseEnv
	}
	for i := range services {
		svc := &services[i]
		set := func(v string, ref store.DatabaseEnvRef) {
			if svc.DatabaseEnv == nil {
				svc.DatabaseEnv = map[string]store.DatabaseEnvRef{}
			}
			svc.DatabaseEnv[v] = ref
		}
		for v, ref := range prev[svc.Name] {
			_, plain := svc.Env[v]
			if _, linked := svc.DatabaseEnv[v]; !plain && !linked && !slices.ContainsFunc(svc.SecretEnv, func(r store.SecretEnvRef) bool { return r.Name == v }) {
				set(v, ref)
			}
		}
		for v, ref := range links[strings.TrimPrefix(svc.Name, app+"-")] {
			set(v, ref)
		}
	}
}

// keepManagedDatabase strips the bundled database again when a managed stack is redeployed
// from the template, so an upgrade cannot bring back an empty one.
func keepManagedDatabase(app, templateID string, body []byte, previous []store.DesiredService) ([]byte, error) {
	b, ok := catalog.DatabaseBindingFor(templateID)
	if !ok {
		return body, nil
	}
	linked := false
	for _, svc := range previous {
		if svc.Name == app+"-"+b.Service {
			return body, nil
		}
		for v := range b.Env[strings.TrimPrefix(svc.Name, app+"-")] {
			_, ok := svc.DatabaseEnv[v]
			linked = linked || ok
		}
	}
	if !linked {
		return body, nil
	}
	out, err := b.Strip(body, false)
	if err != nil {
		return nil, fmt.Errorf("keep managed database for %q: %w", app, err)
	}
	return out, nil
}
