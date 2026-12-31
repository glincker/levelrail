package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// Env copy actions (environmentEnvCopyResult.Action).
const (
	envCopyAdd       = "add"
	envCopyOverwrite = "overwrite"
	envCopySkip      = "skip"
	// envCopyDeclared marks a secret key added with no value because the caller cannot read secrets.
	envCopyDeclared = "declared"
)

type environmentEnvCopyRequest struct {
	FromEnvironmentID string   `json:"from_environment_id"`
	Keys              []string `json:"keys"`
	Overwrite         bool     `json:"overwrite"`
	DryRun            bool     `json:"dry_run"`
}

type environmentEnvCopyResult struct {
	Key    string `json:"key"`
	Action string `json:"action"`
	Secret bool   `json:"secret"`
}

type environmentEnvCopyResponse struct {
	FromEnvironmentID string                     `json:"from_environment_id"`
	EnvironmentID     string                     `json:"environment_id"`
	DryRun            bool                       `json:"dry_run"`
	Results           []environmentEnvCopyResult `json:"results"`
}

// handleCopyEnvironmentEnv handles POST /api/v1/environments/{id}/env/copy:
// copies chosen shared env keys from another environment of the same
// project. Values move server side only and never appear in the response.
func (rt *Router) handleCopyEnvironmentEnv(w http.ResponseWriter, r *http.Request) {
	// ref: 114b8c4c5ce0
	targetID := r.PathValue("id")
	req, ok := decodeJSON[environmentEnvCopyRequest](w, r, 1<<16)
	if !ok {
		return
	}
	if req.FromEnvironmentID == "" || len(req.Keys) == 0 {
		writeError(w, http.StatusBadRequest, "from_environment_id and keys are required")
		return
	}
	if req.FromEnvironmentID == targetID {
		writeError(w, http.StatusBadRequest, "from_environment_id must differ from the target environment")
		return
	}
	if !checkEnvKeys(w, req.Keys) {
		return
	}
	if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusForbidden, "no read access to the source environment"), environmentRef(req.FromEnvironmentID)) {
		return
	}

	// Secret values need read:sensitive on the source; without it only the keys move.
	denied, err := rt.firstDeniedRef(r, AbilityReadSensitive, []resourceRef{environmentRef(req.FromEnvironmentID)})
	if err != nil {
		rt.internalError(w, "api: copy environment env: secret read check failed", err)
		return
	}
	canReadSecrets := denied == nil

	ctx := r.Context()
	source, err := rt.environments.GetEnvironment(ctx, req.FromEnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		writeError(w, http.StatusNotFound, "source environment not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: copy environment env: load source failed", err, slog.String("environment_id", req.FromEnvironmentID))
		return
	}
	target, err := rt.environments.GetEnvironment(ctx, targetID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		writeError(w, http.StatusNotFound, "environment not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: copy environment env: load target failed", err, slog.String("environment_id", targetID))
		return
	}
	if source.ProjectID != target.ProjectID {
		writeError(w, http.StatusBadRequest, "source and target environments must belong to the same project")
		return
	}

	// The whole target is rewritten from what is read here, so the reads are held too.
	if !req.DryRun && !rt.callerHasAbility(r, AbilityRoot) {
		defer lockRunKeys()()
	}
	if !req.DryRun {
		sharedEnvWriteMu.Lock()
		defer sharedEnvWriteMu.Unlock()
	}
	srcPlain, err := rt.environments.ListEnvironmentEnvVars(ctx, source.ID)
	if err != nil {
		rt.internalError(w, "api: copy environment env: list source vars failed", err, slog.String("environment_id", source.ID))
		return
	}
	srcSecretKeys, err := rt.environments.ListEnvironmentSecretEnvKeys(ctx, source.ID)
	if err != nil {
		rt.internalError(w, "api: copy environment env: list source secret keys failed", err, slog.String("environment_id", source.ID))
		return
	}
	dstPlain, err := rt.environments.ListEnvironmentEnvVars(ctx, target.ID)
	if err != nil {
		rt.internalError(w, "api: copy environment env: list target vars failed", err, slog.String("environment_id", target.ID))
		return
	}
	dstSecretKeys, err := rt.environments.ListEnvironmentSecretEnvKeys(ctx, target.ID)
	if err != nil {
		rt.internalError(w, "api: copy environment env: list target secret keys failed", err, slog.String("environment_id", target.ID))
		return
	}

	keys := slices.Clone(req.Keys)
	sort.Strings(keys)
	keys = slices.Compact(keys)

	var missing []string
	results := make([]environmentEnvCopyResult, 0, len(keys))
	for _, k := range keys {
		_, isPlain := srcPlain[k]
		isSecret := slices.Contains(srcSecretKeys, k)
		if !isPlain && !isSecret {
			missing = append(missing, k)
			continue
		}
		_, dstHasPlain := dstPlain[k]
		exists := dstHasPlain || slices.Contains(dstSecretKeys, k)
		action := envCopyAdd
		switch {
		case exists && !req.Overwrite:
			action = envCopySkip
		// Without the value, overwriting would only replace a working plain value with an empty secret.
		case isSecret && dstHasPlain && !canReadSecrets:
			action = envCopySkip
		case exists:
			action = envCopyOverwrite
		}
		// The preview must name what the real run does: only the key is declared.
		if isSecret && !canReadSecrets && action != envCopySkip {
			action = envCopyDeclared
		}
		results = append(results, environmentEnvCopyResult{Key: k, Action: action, Secret: isSecret})
	}
	if len(missing) > 0 {
		writeError(w, http.StatusBadRequest, "keys not set on the source environment: "+strings.Join(missing, ", "))
		return
	}

	if !req.DryRun {
		var changed []string
		results, changed, ok = rt.applyEnvironmentEnvCopy(w, r, source.ID, target.ID, canReadSecrets, srcPlain, dstPlain, results)
		// A copy that failed half way still changed values apps inherit.
		if !ok {
			if err := rt.markSharedKeysChanged(ctx, sharedKindEnvironment, target.ID, changed); err != nil {
				rt.logger.Error("api: mark apps after environment env copy failed", slog.String("error", err.Error()), slog.String("environment_id", target.ID))
			}
			return
		}
		applied := make([]string, 0, len(results))
		for _, res := range results {
			if res.Action != envCopySkip {
				applied = append(applied, res.Key)
			}
		}
		if len(applied) > 0 {
			actorType, actorID, _, _ := rt.currentActor(r)
			rt.auditSystemEvent(ctx, actorType+":"+actorID, "environment.env.copy", fmt.Sprintf("%s -> %s keys: %s", source.ID, target.ID, strings.Join(applied, ",")))
		}
		if !rt.sharedKeysMarked(w, r, sharedKindEnvironment, target.ID, changed) {
			return
		}
	}

	writeJSON(w, http.StatusOK, environmentEnvCopyResponse{
		FromEnvironmentID: source.ID,
		EnvironmentID:     target.ID,
		DryRun:            req.DryRun,
		Results:           results,
	})
}

// applyEnvironmentEnvCopy writes every non-skipped result onto the target.
// A secret whose source ciphertext is gone downgrades to skip so no empty
// secret is declared. changed names the keys whose value is new, also when ok is
// false, in which case it already wrote the error response.
func (rt *Router) applyEnvironmentEnvCopy(w http.ResponseWriter, r *http.Request, sourceID, targetID string, canReadSecrets bool, srcPlain, dstPlain map[string]string, results []environmentEnvCopyResult) (_ []environmentEnvCopyResult, changed []string, ok bool) {
	ctx := r.Context()
	merged := make(map[string]string, len(dstPlain))
	for k, v := range dstPlain {
		merged[k] = v
	}
	plainCopied := false
	var chosen []string
	for _, res := range results {
		if res.Action != envCopySkip && (res.Secret || dstPlain[res.Key] != srcPlain[res.Key]) {
			chosen = append(chosen, res.Key)
		}
	}
	if rt.refuseSharedRunKeys(w, r, sharedKindEnvironment, targetID, chosen) {
		return nil, nil, false
	}
	for _, res := range results {
		if res.Action != envCopySkip && !res.Secret {
			if old, ok := dstPlain[res.Key]; !ok || old != srcPlain[res.Key] {
				changed = append(changed, res.Key)
			}
			merged[res.Key] = srcPlain[res.Key]
			plainCopied = true
		}
	}
	// Plain keys go first: SetEnvironmentEnvVars would turn a secret marker
	// written earlier for the same key back into a plain row.
	if plainCopied {
		if err := rt.environments.SetEnvironmentEnvVars(ctx, targetID, merged); err != nil {
			rt.internalError(w, "api: copy environment env: write target vars failed", err, slog.String("environment_id", targetID))
			return nil, changed, false
		}
	}

	scope := rt.environmentEnvSecretScope()
	declared, err := scope.listKeys(ctx, targetID)
	if err != nil {
		rt.internalError(w, "api: copy environment env: list target secret keys failed", err, slog.String("environment_id", targetID))
		return nil, changed, false
	}
	for i, res := range results {
		if res.Action == envCopySkip || !res.Secret {
			continue
		}
		if !canReadSecrets {
			if !slices.Contains(declared, res.Key) {
				changed = append(changed, res.Key)
			}
			// Declared as a needs-value key, no plaintext crosses.
			if err := rt.environments.SetEnvironmentSecretEnvVar(ctx, targetID, res.Key); err != nil {
				rt.internalError(w, "api: copy environment env: mark target secret failed", err, slog.String("environment_id", targetID), slog.String("key", res.Key))
				return nil, changed, false
			}
			continue
		}
		if rt.secrets == nil {
			writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
			return nil, changed, false
		}
		value, err := rt.secrets.Resolve(ctx, store.EnvironmentEnvSecretsKey(sourceID), res.Key)
		if errors.Is(err, secrets.ErrValueNotFound) {
			results[i].Action = envCopySkip
			continue
		}
		if err != nil {
			rt.internalError(w, "api: copy environment env: resolve source secret failed", err, slog.String("environment_id", sourceID), slog.String("key", res.Key))
			return nil, changed, false
		}
		unchanged, err := rt.sharedSecretUnchanged(ctx, scope, targetID, res.Key, value)
		if err != nil {
			rt.internalError(w, "api: copy environment env: load target secret failed", err, slog.String("environment_id", targetID), slog.String("key", res.Key))
			return nil, changed, false
		}
		if !unchanged {
			changed = append(changed, res.Key)
		}
		if err := rt.secrets.SetValueGuarded(ctx, store.EnvironmentEnvSecretsKey(targetID), res.Key, value, true); err != nil {
			rt.internalError(w, "api: copy environment env: write target secret failed", err, slog.String("environment_id", targetID), slog.String("key", res.Key))
			return nil, changed, false
		}
		if err := rt.environments.SetEnvironmentSecretEnvVar(ctx, targetID, res.Key); err != nil {
			rt.internalError(w, "api: copy environment env: mark target secret failed", err, slog.String("environment_id", targetID), slog.String("key", res.Key))
			return nil, changed, false
		}
	}
	return results, changed, true
}
