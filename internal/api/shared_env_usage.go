package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const sharedEnvInUseCode = "shared_env_in_use"

// sharedKeyUsage lists the apps inheriting one shared key. Apps the caller
// may not read are only counted.
type sharedKeyUsage struct {
	Key        string   `json:"key"`
	Apps       []string `json:"apps"`
	HiddenApps int      `json:"hidden_apps"`
}

func (u sharedKeyUsage) used() bool { return len(u.Apps)+u.HiddenApps > 0 }

type sharedEnvInUseResource struct {
	Error string           `json:"error"`
	Code  string           `json:"code"`
	Keys  []sharedKeyUsage `json:"keys"`
}

// sharedScopeServices returns the apps filed under one shared scope.
func (rt *Router) sharedScopeServices(ctx context.Context, kind, id string) ([]store.DesiredService, error) {
	// ref: 1e25e7b720d9
	switch kind {
	case sharedKindProject:
		return rt.apps.ListDesiredServicesByProject(ctx, id)
	case sharedKindEnvironment:
		return rt.apps.ListDesiredServicesByEnvironment(ctx, id)
	case sharedKindOrganization:
		projects, err := rt.projects.ListProjects(ctx)
		if err != nil {
			return nil, err
		}
		all, err := rt.apps.ListDesiredServices(ctx)
		if err != nil {
			return nil, err
		}
		byProject := map[string][]store.DesiredService{}
		for _, s := range all {
			byProject[s.ProjectID] = append(byProject[s.ProjectID], s)
		}
		var out []store.DesiredService
		for _, p := range projects {
			if p.OrgID == id {
				out = append(out, byProject[p.ID]...)
			}
		}
		return out, nil
	default:
		return nil, errUnknownSharedScope
	}
}

// sharedTierKeys is the set of keys one higher tier defines, cached per lookup.
type sharedTierKeys struct {
	rt    *Router
	cache map[string]map[string]bool
}

func (c *sharedTierKeys) keys(ctx context.Context, kind, id string) (map[string]bool, error) {
	if id == "" {
		return nil, nil
	}
	if got, ok := c.cache[kind+":"+id]; ok {
		return got, nil
	}
	list := c.rt.projects.ListProjectEnvVarsDetailed
	if kind == sharedKindEnvironment {
		list = c.rt.environments.ListEnvironmentEnvVarsDetailed
	}
	vars, err := list(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list %s shared vars: %w", kind, err)
	}
	out := make(map[string]bool, len(vars))
	for _, v := range vars {
		// A secret marker only takes effect where secrets can be resolved.
		if !v.Secret || c.rt.secrets != nil {
			out[v.Key] = true
		}
	}
	c.cache[kind+":"+id] = out
	return out, nil
}

// sharedKeyOverridden reports whether svc gets key from a source above this tier.
func (rt *Router) sharedKeyOverridden(ctx context.Context, tiers *sharedTierKeys, kind string, svc store.DesiredService, key string) (bool, error) {
	if _, ok := svc.Env[key]; ok {
		return true, nil
	}
	if _, ok := svc.VaultEnv[key]; ok {
		return true, nil
	}
	if _, ok := svc.DatabaseEnv[key]; ok {
		return true, nil
	}
	if a := svc.DatabaseAttachment; a != nil && a.EnvVar == key {
		return true, nil
	}
	if rt.secrets != nil && secrets.AppNamespace(svc.Name) == nil && slices.ContainsFunc(svc.SecretEnv, func(r store.SecretEnvRef) bool { return r.Name == key }) {
		ok, err := rt.secrets.Exists(ctx, svc.Name, key)
		if err != nil || ok {
			return ok, err
		}
	}
	if kind == sharedKindOrganization {
		keys, err := tiers.keys(ctx, sharedKindProject, svc.ProjectID)
		if err != nil || keys[key] {
			return keys[key], err
		}
	}
	if kind != sharedKindEnvironment {
		keys, err := tiers.keys(ctx, sharedKindEnvironment, svc.EnvironmentID)
		return keys[key], err
	}
	return false, nil
}

// sharedKeyUsages reports, per key, which apps of the scope inherit it.
func (rt *Router) sharedKeyUsages(r *http.Request, kind, id string, keys []string) ([]sharedKeyUsage, error) {
	ctx := r.Context()
	svcs, err := rt.sharedScopeServices(ctx, kind, id)
	if err != nil {
		return nil, fmt.Errorf("list scope apps: %w", err)
	}
	readable, err := rt.authorizeReadableServices(r, svcs)
	if err != nil {
		return nil, err
	}
	visible := make(map[string]bool, len(readable))
	for _, s := range readable {
		visible[s.Name] = true
	}
	tiers := &sharedTierKeys{rt: rt, cache: map[string]map[string]bool{}}
	out := make([]sharedKeyUsage, 0, len(keys))
	for _, key := range keys {
		u := sharedKeyUsage{Key: key, Apps: []string{}}
		for _, svc := range svcs {
			over, err := rt.sharedKeyOverridden(ctx, tiers, kind, svc, key)
			if err != nil {
				return nil, fmt.Errorf("check app %q: %w", svc.Name, err)
			}
			switch {
			case over:
			case visible[svc.Name]:
				u.Apps = append(u.Apps, svc.Name)
			default:
				u.HiddenApps++
			}
		}
		sort.Strings(u.Apps)
		out = append(out, u)
	}
	return out, nil
}

type envDirtyMarker interface {
	MarkServicesEnvDirty(ctx context.Context, names []string) error
}

const sharedEnvNotMarkedMessage = "the change was saved, but the apps using it could not be marked for a restart; restart them to apply it"

// markSharedKeysChanged latches a pending restart on every app of the scope
// that inherits one of keys. It runs after the write, so it ignores a client
// that hung up, and it restarts nothing itself.
func (rt *Router) markSharedKeysChanged(ctx context.Context, kind, id string, keys []string) error {
	marker, ok := rt.apps.(envDirtyMarker)
	if !ok || len(keys) == 0 {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	svcs, err := rt.sharedScopeServices(ctx, kind, id)
	if err != nil {
		return fmt.Errorf("list scope apps: %w", err)
	}
	tiers := &sharedTierKeys{rt: rt, cache: map[string]map[string]bool{}}
	var names []string
	for _, svc := range svcs {
		for _, key := range keys {
			over, err := rt.sharedKeyOverridden(ctx, tiers, kind, svc, key)
			if err != nil {
				return fmt.Errorf("check app %q: %w", svc.Name, err)
			}
			if !over {
				names = append(names, svc.Name)
				break
			}
		}
	}
	return marker.MarkServicesEnvDirty(ctx, names)
}

// sharedKeysMarked is markSharedKeysChanged for a handler: false means it
// already wrote the error.
func (rt *Router) sharedKeysMarked(w http.ResponseWriter, r *http.Request, kind, id string, keys []string) bool {
	err := rt.markSharedKeysChanged(r.Context(), kind, id, keys)
	if err == nil {
		return true
	}
	rt.logger.Error("api: mark apps after shared env change failed", slog.String("error", err.Error()), slog.String("scope", kind), slog.String("id", id))
	rt.partialFailure(w, sharedEnvNotMarkedMessage)
	return false
}

func sharedEnvInUseMessage(used []sharedKeyUsage) string {
	parts := make([]string, 0, len(used))
	for _, u := range used {
		who := strings.Join(u.Apps, ", ")
		if u.HiddenApps > 0 {
			hidden := fmt.Sprintf("%d you cannot read", u.HiddenApps)
			if who == "" {
				who = hidden
			} else {
				who += " and " + hidden
			}
		}
		parts = append(parts, u.Key+" is used by "+who)
	}
	return "shared variable " + strings.Join(parts, "; ") + "; pass force=true to remove anyway"
}

// guardSharedKeyRemoval writes a 409 and returns false when a key about to be
// removed is still inherited by an app, unless the request carries force=true.
func (rt *Router) guardSharedKeyRemoval(w http.ResponseWriter, r *http.Request, kind, id string, keys []string) bool {
	if force, _ := strconv.ParseBool(r.URL.Query().Get("force")); force || len(keys) == 0 {
		return true
	}
	sort.Strings(keys)
	usages, err := rt.sharedKeyUsages(r, kind, id, keys)
	if err != nil {
		rt.internalError(w, "api: check shared env usage failed", err, slog.String("scope", kind), slog.String("id", id))
		return false
	}
	used := slices.DeleteFunc(usages, func(u sharedKeyUsage) bool { return !u.used() })
	if len(used) == 0 {
		return true
	}
	writeJSON(w, http.StatusConflict, sharedEnvInUseResource{Error: sharedEnvInUseMessage(used), Code: sharedEnvInUseCode, Keys: used})
	return false
}

// handleSharedEnvUsage handles GET /api/v1/{scope}/{id}/env/usage[?key=].
func (rt *Router) handleSharedEnvUsage(w http.ResponseWriter, r *http.Request, scope sharedEnvSecretScope) {
	id := r.PathValue("id")
	if !rt.loadSharedEnvScope(w, r, scope, id, "list") {
		return
	}
	vars, err := scope.listAll(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: shared env usage: list vars failed", err, slog.String("id", id))
		return
	}
	only := r.URL.Query().Get("key")
	keys := make([]string, 0, len(vars))
	for _, v := range vars {
		if only == "" || v.Key == only {
			keys = append(keys, v.Key)
		}
	}
	if only != "" && len(keys) == 0 {
		writeError(w, http.StatusNotFound, "no shared variable with this key")
		return
	}
	sort.Strings(keys)
	out, err := rt.sharedKeyUsages(r, scope.label, id, keys)
	if errors.Is(err, errUnknownSharedScope) {
		writeError(w, http.StatusNotFound, "unknown shared variable scope")
		return
	}
	if err != nil {
		rt.internalError(w, "api: shared env usage failed", err, slog.String("id", id))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) handleProjectEnvUsage(w http.ResponseWriter, r *http.Request) {
	rt.handleSharedEnvUsage(w, r, rt.projectEnvSecretScope())
}

func (rt *Router) handleOrganizationEnvUsage(w http.ResponseWriter, r *http.Request) {
	rt.handleSharedEnvUsage(w, r, rt.organizationEnvSecretScope())
}

func (rt *Router) handleEnvironmentEnvUsage(w http.ResponseWriter, r *http.Request) {
	rt.handleSharedEnvUsage(w, r, rt.environmentEnvSecretScope())
}
