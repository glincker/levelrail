package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/store"
)

// sharedEnvVarResource is the wire shape for one shared env var in the
// combined GET .../env/all view: Value is always "" for a secret entry,
// matching secretKeyResource's own "never echo a value" rule
// (internal/api/secrets.go). UpdatedAt/Stale are only meaningful (and
// only populated) when Secret is true: a plain shared var's own
// updated_at reflects the last full-replace PUT, not a rotation-relevant
// event, so surfacing an age/staleness signal on it would be misleading.
type sharedEnvVarResource struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	Secret    bool   `json:"secret"`
	UpdatedAt string `json:"updated_at,omitempty"`
	Stale     bool   `json:"stale,omitempty"`
}

func (rt *Router) sharedEnvVarResources(vars []store.SharedEnvVar) []sharedEnvVarResource {
	out := make([]sharedEnvVarResource, len(vars))
	for i, v := range vars {
		shown, _ := envredact.Value(v.Key, v.Value, nil)
		r := sharedEnvVarResource{Key: v.Key, Value: shown, Secret: v.Secret}
		if v.Secret {
			r.UpdatedAt = v.UpdatedAt.UTC().Format(time.RFC3339)
			r.Stale = rt.secretIsStale(v.UpdatedAt)
		}
		out[i] = r
	}
	return out
}

// sharedEnvSecretScope parameterizes handleListSharedEnvAll/
// handleListSharedEnvSecretKeys/handleSetSharedEnvSecret/
// handleDeleteSharedEnvSecret across the project/organization/
// environment secret-var endpoints, the secret-capable counterpart to
// sharedEnvScope (project_env.go).
type sharedEnvSecretScope struct {
	label       string
	notFoundMsg string
	notFound    error
	load        func(ctx context.Context, id string) error
	ref         func(id string) resourceRef // optional owner check, set where the path gate does not cover IAM
	listAll     func(ctx context.Context, id string) ([]store.SharedEnvVar, error)
	listKeys    func(ctx context.Context, id string) ([]string, error)
	markSecret  func(ctx context.Context, id, key string) error
	unmark      func(ctx context.Context, id, key string) error
	namespace   func(id string) string
}

func (rt *Router) loadSharedEnvScope(w http.ResponseWriter, r *http.Request, scope sharedEnvSecretScope, id, verb string) bool {
	if scope.ref != nil {
		ability := AbilityWrite
		if verb == "list" {
			ability = AbilityRead
		}
		if !rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, scope.notFoundMsg), scope.ref(id)) {
			return false
		}
	}
	err := scope.load(r.Context(), id)
	if errors.Is(err, scope.notFound) {
		writeError(w, http.StatusNotFound, scope.notFoundMsg)
		return false
	}
	if err != nil {
		rt.internalError(w, "api: "+verb+" "+scope.label+" env: load "+scope.label+" failed", err, slog.String("id", id))
		return false
	}
	return true
}

// handleListSharedEnvAll handles GET /api/v1/{scope}/{id}/env/all: every
// shared env var, plain and secret-marked alike, one combined list for a
// settings page to render without stitching two separate calls together
// itself.
func (rt *Router) handleListSharedEnvAll(w http.ResponseWriter, r *http.Request, scope sharedEnvSecretScope) {
	id := r.PathValue("id")
	if !rt.loadSharedEnvScope(w, r, scope, id, "list") {
		return
	}

	vars, err := scope.listAll(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: list "+scope.label+" env failed", err, slog.String("id", id))
		return
	}
	writeJSON(w, http.StatusOK, rt.sharedEnvVarResources(vars))
}

// handleListSharedEnvSecretKeys handles GET
// /api/v1/{scope}/{id}/env/secrets: every secret-marked shared env var
// key, never a value, mirroring handleListSecrets' own "names only"
// shape for per-app secrets.
func (rt *Router) handleListSharedEnvSecretKeys(w http.ResponseWriter, r *http.Request, scope sharedEnvSecretScope) {
	id := r.PathValue("id")
	if !rt.loadSharedEnvScope(w, r, scope, id, "list") {
		return
	}

	keys, err := scope.listKeys(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: list "+scope.label+" secret env keys failed", err, slog.String("id", id))
		return
	}
	if keys == nil {
		keys = []string{}
	}
	writeJSON(w, http.StatusOK, keys)
}

type setSharedEnvSecretRequest struct {
	Value string `json:"value"`
}

// handleSetSharedEnvSecret handles PUT
// /api/v1/{scope}/{id}/env/secrets/{key}: encrypts value under
// scope.namespace(id) via Router.secrets (internal/secrets.Manager,
// reused unchanged, not a second encryption path), then marks the key
// secret in the shared-env table. No response body beyond the status,
// matching handleSetSecret's own "never echo a value back" rule.
func (rt *Router) handleSetSharedEnvSecret(w http.ResponseWriter, r *http.Request, scope sharedEnvSecretScope) {
	if rt.secrets == nil {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return
	}

	id := r.PathValue("id")
	key := r.PathValue("key")
	if !rt.loadSharedEnvScope(w, r, scope, id, "set") {
		return
	}

	var req setSharedEnvSecretRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Value == "" {
		writeError(w, http.StatusBadRequest, "value is required")
		return
	}
	if refuseAppRefSecret(w, req.Value) {
		return
	}
	if !rt.checkSharedSecretEnv(r.Context(), w, scope, id, key, req.Value) {
		return
	}
	if !rt.allowProviderRefs(w, r, req.Value) {
		return
	}
	// After the body is read, so a slow request cannot act on an old answer.
	defer rt.holdRunKeys(r, []string{key})()
	if rt.refuseSharedRunKeys(w, r, scope.label, id, []string{key}) {
		return
	}

	sharedEnvWriteMu.Lock()
	defer sharedEnvWriteMu.Unlock()
	unchanged, err := rt.sharedSecretUnchanged(r.Context(), scope, id, key, req.Value)
	if err != nil {
		rt.internalError(w, "api: set "+scope.label+" secret env var: load current failed", err, slog.String("id", id), slog.String("key", key))
		return
	}

	if err := rt.saveSharedSecret(r.Context(), scope, id, key, req.Value); err != nil {
		rt.internalError(w, "api: set "+scope.label+" secret env var failed", err, slog.String("id", id), slog.String("key", key))
		return
	}
	if !unchanged && !rt.sharedKeysMarked(w, r, scope.label, id, []string{key}) {
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// saveSharedSecret seals value and marks key secret; the caller holds sharedEnvWriteMu.
// An owner deleted in between fails the mark, and then the sealed value is erased again.
func (rt *Router) saveSharedSecret(ctx context.Context, scope sharedEnvSecretScope, id, key, value string) error {
	// overwriteLocked is always true: shared secrets have no per-key lock to bypass.
	if err := rt.secrets.SetValueGuarded(ctx, scope.namespace(id), key, value, true); err != nil {
		return fmt.Errorf("seal value: %w", err)
	}
	err := scope.markSecret(ctx, id, key)
	if err == nil {
		return nil
	}
	err = fmt.Errorf("mark secret: %w", err)
	if eerr := rt.eraseUnmarkedSharedSecret(context.WithoutCancel(ctx), scope, id, key); eerr != nil {
		err = errors.Join(err, fmt.Errorf("erase unmarked value: %w", eerr))
	}
	return err
}

type sharedSecretEraser interface {
	secretValueDeleter
	DeleteServiceSecrets(ctx context.Context, serviceName string) error
}

// eraseUnmarkedSharedSecret removes a value whose key is not marked, and the data key once the owner
// is gone and holds nothing else. A key that was already marked is live and stays.
func (rt *Router) eraseUnmarkedSharedSecret(ctx context.Context, scope sharedEnvSecretScope, id, key string) error {
	eraser, ok := rt.apps.(sharedSecretEraser)
	if !ok {
		return errors.New("secret deletion is not supported by this store")
	}
	marked, err := scope.listKeys(ctx, id)
	if err != nil || slices.Contains(marked, key) {
		return err
	}
	ns := scope.namespace(id)
	if _, err := eraser.DeleteSecretValue(ctx, ns, key); err != nil {
		return err
	}
	err = scope.load(ctx, id)
	if !errors.Is(err, scope.notFound) {
		return err
	}
	left, err := rt.secrets.ListKeys(ctx, ns)
	if err != nil || len(left) > 0 {
		return err
	}
	return eraser.DeleteServiceSecrets(ctx, ns)
}

// sharedSecretUnchanged reports whether key is already an active secret of the
// scope holding value. A value that cannot be read counts as changed.
func (rt *Router) sharedSecretUnchanged(ctx context.Context, scope sharedEnvSecretScope, id, key, value string) (bool, error) {
	keys, err := scope.listKeys(ctx, id)
	if err != nil || !slices.Contains(keys, key) {
		return false, err
	}
	old, err := rt.secrets.Resolve(ctx, scope.namespace(id), key)
	return err == nil && old == value, nil
}

// handleDeleteSharedEnvSecret handles DELETE
// /api/v1/{scope}/{id}/env/secrets/{key}. Only the shared-env table's
// marker row is removed: the underlying ciphertext in
// service_secret_values is left in place, unreachable once the marker
// is gone, the same orphaned-ciphertext tolerance
// store.DeleteServiceSecrets' own doc comment already accepts.
// Idempotent, so this never needs Router.secrets configured either. A key
// apps still inherit is refused without ?force=true.
func (rt *Router) handleDeleteSharedEnvSecret(w http.ResponseWriter, r *http.Request, scope sharedEnvSecretScope) {
	id := r.PathValue("id")
	key := r.PathValue("key")
	if !checkEnvKeys(w, []string{key}) {
		return
	}
	if !rt.loadSharedEnvScope(w, r, scope, id, "delete") {
		return
	}

	sharedEnvWriteMu.Lock()
	defer sharedEnvWriteMu.Unlock()
	secretKeys, err := scope.listKeys(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: delete "+scope.label+" secret env var: list keys failed", err, slog.String("id", id))
		return
	}
	if slices.Contains(secretKeys, key) && !rt.guardSharedKeyRemoval(w, r, scope.label, id, []string{key}) {
		return
	}

	if err := scope.unmark(r.Context(), id, key); err != nil {
		rt.internalError(w, "api: delete "+scope.label+" secret env var failed", err, slog.String("id", id), slog.String("key", key))
		return
	}
	if slices.Contains(secretKeys, key) && !rt.sharedKeysMarked(w, r, scope.label, id, []string{key}) {
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
