package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/store"
)

const (
	recipeStateAvailable = "available"
	recipeStateApplied   = "applied"
	// recipeStateNoAccess means the caller may not change hooks, so nothing about the saved ones is said.
	recipeStateNoAccess = "no_access"

	recipeFingerprintBytes = 8
)

// backupRecipePolicy is the saved policy with the recipe merged in, ready to send to the backup-policy PUT.
type backupRecipePolicy struct {
	Excludes []string `json:"excludes"`
	PreHook  string   `json:"pre_hook"`
	PostHook string   `json:"post_hook"`
	Quiesce  string   `json:"quiesce"`
}

// backupRecipeResource is the catalog's advice for one volume of an app installed from a template.
type backupRecipeResource struct {
	TemplateID   string                  `json:"template_id"`
	TemplateName string                  `json:"template_name"`
	State        string                  `json:"state"`
	Excludes     []catalog.BackupExclude `json:"excludes"`
	SqlitePath   string                  `json:"sqlite_path,omitempty"`
	PreHook      string                  `json:"pre_hook,omitempty"`
	PostHook     string                  `json:"post_hook,omitempty"`
	Pause        bool                    `json:"pause"`
	AfterRestore []string                `json:"after_restore"`
	// HooksKept is set when the volume has its own hooks, which a recipe never replaces.
	HooksKept bool                `json:"hooks_kept,omitempty"`
	Proposed  *backupRecipePolicy `json:"proposed,omitempty"`
	// Fingerprint names exactly the proposed policy, so an apply can prove what was shown.
	Fingerprint string `json:"fingerprint,omitempty"`
}

// mergeBackupRecipe adds a recipe to a policy. Saved hooks win as a pair: mixing one of
// them with a recipe's other half could leave the app frozen or in maintenance mode.
func mergeBackupRecipe(p store.VolumeBackupPolicy, rec catalog.BackupRecipe) (next store.VolumeBackupPolicy, hooksKept bool) {
	// ref: fd49a85ecadd
	next = p
	next.Excludes = slices.Clone(p.Excludes)
	for _, e := range rec.Excludes {
		if !slices.Contains(next.Excludes, e.Path) {
			next.Excludes = append(next.Excludes, e.Path)
		}
	}
	if rec.Pause {
		next.Quiesce = store.VolumeQuiescePause
	}
	if rec.PreHook == "" && rec.PostHook == "" {
		return next, false
	}
	if p.PreHook == "" && p.PostHook == "" {
		next.PreHook, next.PostHook = rec.PreHook, rec.PostHook
		return next, false
	}
	return next, p.PreHook != rec.PreHook || p.PostHook != rec.PostHook
}

func recipeFingerprint(p backupRecipePolicy) string {
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:recipeFingerprintBytes])
}

// volumeRecipe returns the template's recipe for a volume against its saved policy, nil when there is none.
func (rt *Router) volumeRecipe(r *http.Request, app, volume string, saved store.VolumeBackupPolicy) *backupRecipeResource {
	svc, err := rt.apps.GetDesiredService(r.Context(), app)
	if err != nil {
		// The recipe is advice: the policy itself must still load.
		rt.logger.Warn("api: backup recipe: load service failed", slog.String("app", app), slog.String("error", err.Error()))
		return nil
	}
	rec, ok := catalog.BackupRecipeFor(svc.TemplateID, volume)
	if !ok {
		return nil
	}
	name := svc.TemplateID
	if tpl, found := catalog.TemplateByID(svc.TemplateID); found {
		name = tpl.Name
	}
	res := &backupRecipeResource{
		TemplateID: svc.TemplateID, TemplateName: name, State: recipeStateNoAccess,
		Excludes: append([]catalog.BackupExclude{}, rec.Excludes...), SqlitePath: rec.SqlitePath,
		PreHook: rec.PreHook, PostHook: rec.PostHook, Pause: rec.Pause, AfterRestore: nonNilStrings(rec.AfterRestore),
	}
	if !rt.callerMayEditBackupHooks(r, app) {
		return res
	}
	next, kept := mergeBackupRecipe(saved, rec)
	res.HooksKept, res.State = kept, recipeStateAvailable
	if slices.Equal(next.Excludes, saved.Excludes) && next.PreHook == saved.PreHook && next.PostHook == saved.PostHook && next.Quiesce == saved.Quiesce {
		res.State = recipeStateApplied
	}
	res.Proposed = &backupRecipePolicy{Excludes: nonNilStrings(next.Excludes), PreHook: next.PreHook, PostHook: next.PostHook, Quiesce: next.Quiesce}
	res.Fingerprint = recipeFingerprint(*res.Proposed)
	return res
}

// loadVolumeRecipe reads the saved policy and the recipe against it.
func (rt *Router) loadVolumeRecipe(r *http.Request, app, volume string) (*backupRecipeResource, store.VolumeBackupPolicy, error) {
	if rt.backupProtectionStore == nil {
		return nil, store.VolumeBackupPolicy{}, nil
	}
	saved, err := rt.backupProtectionStore.GetVolumeBackupPolicy(r.Context(), app, volume)
	if err != nil && !errors.Is(err, store.ErrVolumeBackupPolicyNotFound) {
		return nil, saved, fmt.Errorf("load volume backup policy: %w", err)
	}
	return rt.volumeRecipe(r, app, volume, saved), saved, nil
}
