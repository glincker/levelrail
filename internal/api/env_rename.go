package api

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// envValueResolver reads a stored secret server side; the value is re-sealed, never returned.
type envValueResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// secretCiphertextReader reads a stored value still sealed; *store.DB satisfies it.
type secretCiphertextReader interface {
	GetSecretValue(ctx context.Context, serviceName, envKey string) ([]byte, error)
}

// envRenameCarry is what a rename keeps beside the values it moves.
type envRenameCarry struct {
	sensitive map[string]bool
	// source is the ciphertext each secret was read from, so the store can refuse an outdated copy.
	source map[string][]byte
}

// pinEnvVersion makes a rename conditional on the version it reads, so a value
// written by another path in between is never overwritten with the older one.
func (rt *Router) pinEnvVersion(w http.ResponseWriter, r *http.Request, st envApplyStore, name string, req *envApplyRequest) bool {
	if req.ExpectedVersion != nil {
		return true
	}
	v, err := st.EnvVersion(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return false
	}
	if err != nil {
		rt.internalError(w, "api: env rename: read version failed", err, slog.String("name", name))
		return false
	}
	req.ExpectedVersion = &v
	return true
}

// expandEnvRenames turns each rename into the set and delete parts of the
// plan, so it passes every gate an edit of the same variable does. It returns
// the state the store needs to keep each new name masked and up to date.
func (rt *Router) expandEnvRenames(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, req *envApplyRequest) (envRenameCarry, bool) {
	carry := envRenameCarry{sensitive: map[string]bool{}, source: map[string][]byte{}}
	if len(req.Rename) == 0 {
		return envRenameCarry{}, true
	}
	settings, ok := rt.envSettingsFor(r.Context(), svc.Name)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "could not read this app's protection settings, try again")
		return envRenameCarry{}, false
	}
	secretNames := store.SecretEnvNames(svc.SecretEnv)
	taken := func(k string) bool {
		_, plain := svc.Env[k]
		_, vault := svc.VaultEnv[k]
		_, db := svc.DatabaseEnv[k]
		return plain || vault || db || slices.Contains(secretNames, k)
	}
	req.Set, req.SecretSet, req.VaultSet = nonNilCopy(req.Set), nonNilCopy(req.SecretSet), nonNilCopy(req.VaultSet)
	for from, to := range req.Rename {
		if taken(to) {
			writeError(w, http.StatusConflict, "a variable named "+to+" already exists on this app")
			return envRenameCarry{}, false
		}
		value, plain := svc.Env[from]
		ref, vault := svc.VaultEnv[from]
		secret := slices.Contains(secretNames, from)
		if (secret || vault) && !rt.callerHasAbility(r, AbilityWriteSensitive) {
			writeError(w, http.StatusForbidden, "secret and vault changes need the write:sensitive ability")
			return envRenameCarry{}, false
		}
		switch {
		case plain && (secret || vault), secret && vault:
			writeCodedError(w, http.StatusConflict, EnvApplyCodeDualHome, from+" is stored twice on this app; remove one copy before renaming it")
			return envRenameCarry{}, false
		case plain:
			req.Set[to] = value
			req.Unset = append(req.Unset, from)
			carrySensitivity(carry.sensitive, settings.SensitiveOverrides, from, to, value)
		case secret:
			v, sealed, ok := rt.resolveForRename(w, r, svc.Name, from)
			if !ok {
				return envRenameCarry{}, false
			}
			req.SecretSet[to] = v
			carry.source[from] = sealed
			req.SecretDelete = append(req.SecretDelete, from)
		case vault:
			req.VaultSet[to] = setAppVaultEnvRequest{Conn: ref.Conn, Path: ref.Path, Key: ref.Key, Version: ref.Version}
			req.VaultClear = append(req.VaultClear, from)
		default:
			if _, db := svc.DatabaseEnv[from]; db {
				writeError(w, http.StatusConflict, from+" comes from a linked database; change its name on the database link")
				return envRenameCarry{}, false
			}
			writeError(w, http.StatusNotFound, "no variable named "+from+" is set on this app")
			return envRenameCarry{}, false
		}
	}
	return carry, true
}

// carrySensitivity keeps a value masked when only its old name marked it sensitive.
func carrySensitivity(out, overrides map[string]bool, from, to, value string) {
	if v, ok := overrides[from]; ok {
		out[to] = v
		return
	}
	was, _ := envredact.Classify(from, value, nil)
	if now, _ := envredact.Classify(to, value, nil); was && !now {
		out[to] = true
	}
}

func (rt *Router) resolveForRename(w http.ResponseWriter, r *http.Request, name, key string) (string, []byte, bool) {
	if refuseReservedApp(w, name) {
		return "", nil, false
	}
	resolver, canResolve := rt.secrets.(envValueResolver)
	reader, canRead := rt.apps.(secretCiphertextReader)
	if !canResolve || !canRead {
		writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
		return "", nil, false
	}
	// Read before the value: a write in between then fails the store's comparison.
	sealed, err := reader.GetSecretValue(r.Context(), name, key)
	v := ""
	if err == nil {
		v, err = resolver.Resolve(r.Context(), name, key)
	}
	if errors.Is(err, store.ErrSecretValueNotFound) || errors.Is(err, secrets.ErrValueNotFound) || (err == nil && v == "") {
		writeError(w, http.StatusConflict, key+" has no stored value yet; set it under the new name instead")
		return "", nil, false
	}
	if err != nil {
		rt.internalError(w, "api: env rename: read secret failed", err, slog.String("name", name), slog.String("key", key))
		return "", nil, false
	}
	return v, sealed, true
}

func nonNilCopy[V any](m map[string]V) map[string]V {
	out := make(map[string]V, len(m))
	maps.Copy(out, m)
	return out
}

// withoutRenamedKeys hides the old names, so a change of case only is not seen as a duplicate.
func withoutRenamedKeys(svc *store.DesiredService, rename map[string]string) *store.DesiredService {
	if len(rename) == 0 {
		return svc
	}
	out := envContractTarget(svc)
	for from := range rename {
		delete(out.Env, from)
		out.SecretEnv = dropSecretEnvRef(out.SecretEnv, from)
	}
	return out
}

// withRenamedVaultRefs shows each reference under its new name, so an
// unchanged path is judged as already held rather than as newly added.
func withRenamedVaultRefs(svc *store.DesiredService, rename map[string]string) *store.DesiredService {
	if len(rename) == 0 || len(svc.VaultEnv) == 0 {
		return svc
	}
	out := envContractTarget(svc)
	for from, to := range rename {
		if ref, ok := out.VaultEnv[from]; ok {
			out.VaultEnv[to] = ref
		}
	}
	return out
}

func envApplyTitle(req envApplyRequest) string {
	if len(req.Rename) == 0 {
		return "Env applied"
	}
	pairs := make([]string, 0, len(req.Rename))
	for from, to := range req.Rename {
		pairs = append(pairs, from+" to "+to)
	}
	slices.Sort(pairs)
	return keysTitle("Renamed", pairs)
}
