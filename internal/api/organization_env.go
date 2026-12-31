package api

import (
	"context"
	"errors"
	"github.com/glincker/levelrail/internal/envrules"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"

	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/store"
)

// sharedEnvScope parameterizes handleGetSharedEnv/handleSetSharedEnv
// across the organization- and project-level env var endpoints, which
// otherwise differ only in which store method backs each of these three
// operations.
type sharedEnvScope struct {
	label       string
	notFoundMsg string
	notFound    error
	load        func(ctx context.Context, id string) error
	listAll     func(ctx context.Context, id string) ([]store.SharedEnvVar, error)
	set         func(ctx context.Context, id string, vars map[string]string) error
}

func (rt *Router) handleGetSharedEnv(w http.ResponseWriter, r *http.Request, scope sharedEnvScope) {
	id := r.PathValue("id")

	if err := scope.load(r.Context(), id); errors.Is(err, scope.notFound) {
		writeError(w, http.StatusNotFound, scope.notFoundMsg)
		return
	} else if err != nil {
		rt.internalError(w, "api: get "+scope.label+" env: load "+scope.label+" failed", err, slog.String("id", id))
		return
	}

	rows, err := scope.listAll(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: get "+scope.label+" env failed", err, slog.String("id", id))
		return
	}
	setSharedEnvETag(w, scope.label, id, rows)
	writeJSON(w, http.StatusOK, redactedEnvMap(plainSharedVars(rows)))
}

func (rt *Router) handleSetSharedEnv(w http.ResponseWriter, r *http.Request, scope sharedEnvScope) {
	id := r.PathValue("id")

	if err := scope.load(r.Context(), id); errors.Is(err, scope.notFound) {
		writeError(w, http.StatusNotFound, scope.notFoundMsg)
		return
	} else if err != nil {
		rt.internalError(w, "api: set "+scope.label+" env: load "+scope.label+" failed", err, slog.String("id", id))
		return
	}

	vars, err := decodeEnvVars(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// Held before the current keys are read, so a key removed meanwhile still counts as changed.
	defer rt.holdRunKeys(r, slices.Collect(maps.Keys(vars)))()
	sharedEnvWriteMu.Lock()
	unlock := sync.OnceFunc(sharedEnvWriteMu.Unlock)
	defer unlock()
	rows, err := scope.listAll(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: set "+scope.label+" env: load current failed", err, slog.String("id", id))
		return
	}
	if sharedEnvStale(r, scope.label, id, rows) {
		writeCodedError(w, http.StatusConflict, "env_changed", envChangedMessage)
		return
	}
	current := plainSharedVars(rows)
	if _, ok := rt.checkEnvWrite(r.Context(), w, vars, envrules.Existing{Plain: current}, envrules.Options{Multiline: true}); !ok {
		return
	}
	if vars, err = envredact.Merge(vars, current); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var removed []string
	for k := range current {
		if _, ok := vars[k]; !ok {
			removed = append(removed, k)
		}
	}
	if !rt.guardSharedKeyRemoval(w, r, scope.label, id, removed) {
		return
	}
	var changed []string
	for k, v := range vars {
		if old, ok := current[k]; !ok || old != v {
			changed = append(changed, k)
		}
	}
	if rt.refuseSharedRunKeys(w, r, scope.label, id, changed) {
		return
	}
	changed = append(changed, removed...)

	if err := scope.set(r.Context(), id, vars); err != nil {
		rt.internalError(w, "api: set "+scope.label+" env failed", err, slog.String("id", id))
		return
	}
	if !rt.sharedKeysMarked(w, r, scope.label, id, changed) {
		return
	}
	// The write is saved, so a failed read only costs the client a fresh GET before its next save.
	if saved, err := scope.listAll(r.Context(), id); err != nil {
		rt.logger.Error("api: set "+scope.label+" env: read revision failed", slog.String("error", err.Error()), slog.String("id", id))
	} else {
		setSharedEnvETag(w, scope.label, id, saved)
	}
	// A client that reads slowly must not hold up every other shared env write.
	unlock()
	writeJSON(w, http.StatusOK, redactedEnvMap(vars))
}

// handleGetOrganizationEnv handles GET /api/v1/organizations/{id}/env.
func (rt *Router) handleGetOrganizationEnv(w http.ResponseWriter, r *http.Request) {
	rt.handleGetSharedEnv(w, r, rt.organizationEnvScope())
}

// handleSetOrganizationEnv handles PUT /api/v1/organizations/{id}/env:
// full replace, mirroring handleSetProjectEnv one tier up.
func (rt *Router) handleSetOrganizationEnv(w http.ResponseWriter, r *http.Request) {
	rt.handleSetSharedEnv(w, r, rt.organizationEnvScope())
}

func (rt *Router) organizationEnvScope() sharedEnvScope {
	return sharedEnvScope{
		label:       "organization",
		notFoundMsg: "organization not found",
		notFound:    store.ErrOrganizationNotFound,
		load: func(ctx context.Context, id string) error {
			_, err := rt.organizations.GetOrganization(ctx, id)
			return err
		},
		listAll: rt.organizations.ListOrganizationEnvVarsDetailed,
		set:     rt.organizations.SetOrganizationEnvVars,
	}
}

func (rt *Router) organizationEnvSecretScope() sharedEnvSecretScope {
	return sharedEnvSecretScope{
		label:       "organization",
		notFoundMsg: "organization not found",
		notFound:    store.ErrOrganizationNotFound,
		load: func(ctx context.Context, id string) error {
			_, err := rt.organizations.GetOrganization(ctx, id)
			return err
		},
		listAll:    rt.organizations.ListOrganizationEnvVarsDetailed,
		listKeys:   rt.organizations.ListOrganizationSecretEnvKeys,
		markSecret: rt.organizations.SetOrganizationSecretEnvVar,
		unmark:     rt.organizations.DeleteOrganizationSecretEnvVar,
		namespace:  store.OrganizationEnvSecretsKey,
	}
}

// handleListOrganizationEnvAll handles GET
// /api/v1/organizations/{id}/env/all.
func (rt *Router) handleListOrganizationEnvAll(w http.ResponseWriter, r *http.Request) {
	rt.handleListSharedEnvAll(w, r, rt.organizationEnvSecretScope())
}

// handleListOrganizationEnvSecretKeys handles GET
// /api/v1/organizations/{id}/env/secrets.
func (rt *Router) handleListOrganizationEnvSecretKeys(w http.ResponseWriter, r *http.Request) {
	rt.handleListSharedEnvSecretKeys(w, r, rt.organizationEnvSecretScope())
}

// handleSetOrganizationEnvSecret handles PUT
// /api/v1/organizations/{id}/env/secrets/{key}.
func (rt *Router) handleSetOrganizationEnvSecret(w http.ResponseWriter, r *http.Request) {
	rt.handleSetSharedEnvSecret(w, r, rt.organizationEnvSecretScope())
}

// handleDeleteOrganizationEnvSecret handles DELETE
// /api/v1/organizations/{id}/env/secrets/{key}.
func (rt *Router) handleDeleteOrganizationEnvSecret(w http.ResponseWriter, r *http.Request) {
	rt.handleDeleteSharedEnvSecret(w, r, rt.organizationEnvSecretScope())
}
