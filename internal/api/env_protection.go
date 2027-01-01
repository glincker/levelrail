package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Secret reveal policies (APP_SECRET_REVEAL).
const (
	revealPolicyStepUp   = runtimesettings.SecretRevealStepUp
	revealPolicyDisabled = runtimesettings.SecretRevealDisabled
	revealPolicyAllow    = runtimesettings.SecretRevealAllow

	envSecretReveal       = "APP_SECRET_REVEAL"        //nolint:gosec // an env var name, not a credential
	envSecretRevealTokens = "APP_SECRET_REVEAL_TOKENS" //nolint:gosec // an env var name, not a credential
	envStepUpTTL          = "APP_SECRET_STEP_UP_TTL"
	envRevealHideAfter    = "APP_SECRET_REVEAL_HIDE_AFTER"

	defaultStepUpTTL       = 5 * time.Minute
	defaultRevealHideAfter = 30 * time.Second
	maxStepUpTTL           = 15 * time.Minute
)

// appEnvSettingsStore is the per-app protection state; *store.DB implements it.
type appEnvSettingsStore interface {
	GetAppEnvSettings(ctx context.Context, name string) (store.AppEnvSettings, error)
	ListAppEnvSettings(ctx context.Context) (map[string]store.AppEnvSettings, error)
	SaveAppEnvSettings(ctx context.Context, s store.AppEnvSettings) error
}

// envProtection groups the env redaction and step-up reveal state.
type envProtection struct {
	settings  appEnvSettingsStore
	changes   envChangeStore
	revisions envRevisionStore
	grants    *stepUpGrants
	limiter   *loginLimiter
}

func (rt *Router) attachEnvProtection(s Store) {
	rt.envProtect.settings, _ = s.(appEnvSettingsStore)
	rt.envProtect.changes, _ = s.(envChangeStore)
	rt.envProtect.revisions, _ = s.(envRevisionStore)
	rt.envProtect.grants = newStepUpGrants(rt.sessionIDOf)
	rt.envProtect.limiter = newLoginLimiter()
}

// revealPolicy is the live auth.secret_reveal setting, seeded by APP_SECRET_REVEAL. An invalid or
// unreadable value fails closed.
func (rt *Router) revealPolicy(ctx context.Context) (policy string, valid bool) {
	svc := rt.runtimeSettings
	if svc == nil {
		svc = runtimesettings.New(nil, os.LookupEnv)
	}
	v, err := svc.StringChecked(ctx, runtimesettings.KeySecretReveal)
	if err != nil {
		return revealPolicyDisabled, false
	}
	return v, true
}

// secretRevealStepUpApp scopes the manage step-up that unlocks weakening the reveal setting.
const secretRevealStepUpApp = "secret-reveal-setting"

// secretRevealWeakeningProven lets only a signed-in person with a fresh step-up weaken auth.secret_reveal:
// a stolen token or an open session must not turn every stored secret readable.
func (rt *Router) secretRevealWeakeningProven(w http.ResponseWriter, r *http.Request, proof *stepUpProof) bool {
	_, session := rt.currentSessionUserID(r)
	if _, pinned := rt.currentPinnedSession(r); !session && !pinned {
		writeCodedError(w, http.StatusForbidden, errCodeStepUpSessionOnly, "weakening secret reveal needs a signed-in person; an API token cannot do it, use the dashboard")
		return false
	}
	_, ok := rt.stepUpOwner(w, r, proof, secretRevealStepUpApp, "weaken secret reveal", "this change")
	return ok
}

// tokenRevealAllowed reads APP_SECRET_REVEAL_TOKENS (default off).
func tokenRevealAllowed() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(envSecretRevealTokens))) {
	case "on", "true", "1", "yes":
		return true
	}
	return false
}

func positiveEnvDuration(name string, def, ceiling time.Duration) time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(name)))
	if err != nil || d <= 0 {
		return def
	}
	if ceiling > 0 && d > ceiling {
		return ceiling
	}
	return d
}

func stepUpTTL() time.Duration {
	return positiveEnvDuration(envStepUpTTL, defaultStepUpTTL, maxStepUpTTL)
}

func revealHideAfter() time.Duration {
	return positiveEnvDuration(envRevealHideAfter, defaultRevealHideAfter, 0)
}

// envSettingsFor loads name's protection state. ok=false means it could not
// be read, and callers must then treat every value as sensitive.
func (rt *Router) envSettingsFor(ctx context.Context, name string) (store.AppEnvSettings, bool) {
	if rt.envProtect.settings == nil {
		return store.AppEnvSettings{AppName: name}, true
	}
	s, err := rt.envProtect.settings.GetAppEnvSettings(ctx, name)
	if err != nil {
		rt.logger.Error("api: load app env settings failed", slog.String("error", err.Error()), slog.String("name", name))
		return store.AppEnvSettings{AppName: name}, false
	}
	return s, true
}

func maskEverything(env map[string]string) map[string]bool {
	out := make(map[string]bool, len(env))
	for k := range env {
		out[k] = true
	}
	return out
}

// redactAppEnvFields masks every value-bearing env field of res from svc.
func redactAppEnvFields(res *appResource, svc store.DesiredService, overrides map[string]bool) {
	res.Env, res.EnvMeta = envredact.Map(svc.Env, overrides)
	res.PreviewEnvOverrides, _ = envredact.Map(res.PreviewEnvOverrides, overrides)
}

// appOut is toAppResource plus the app's own sensitivity overrides.
func (rt *Router) appOut(ctx context.Context, svc store.DesiredService) appResource {
	res := toAppResourceRaw(svc)
	rt.placementResolver(ctx).stampApp(&res)
	rt.redactAppResponse(ctx, &res, svc)
	res.RegistryCredential = rt.registryCredentialName(ctx, svc.RegistryCredentialID)
	return res
}

// registryCredentialName returns the credential's name for the app response; a lookup failure leaves it unset.
func (rt *Router) registryCredentialName(ctx context.Context, id string) string {
	if id == "" || rt.registryCredentials == nil {
		return ""
	}
	cred, err := rt.registryCredentials.GetRegistryCredential(ctx, id)
	if err != nil {
		return ""
	}
	return cred.Name
}

// redactAppResponse masks res's env fields from svc using name's settings,
// masking everything when the settings cannot be read.
func (rt *Router) redactAppResponse(ctx context.Context, res *appResource, svc store.DesiredService) {
	settings, ok := rt.envSettingsFor(ctx, svc.Name)
	overrides := settings.SensitiveOverrides
	if !ok {
		overrides = maskEverything(svc.Env)
		for k := range res.PreviewEnvOverrides {
			overrides[k] = true
		}
	}
	env := svc.Env
	if env == nil && res.Env != nil {
		env = res.Env
	}
	res.Env, res.EnvMeta = envredact.Map(env, overrides)
	res.PreviewEnvOverrides, _ = envredact.Map(res.PreviewEnvOverrides, overrides)
	res.SecretsWriteOnly = settings.SecretsWriteOnly || !ok
}

// appOverridesForList batch-loads overrides for a list response. A failed
// load returns nil, ok=false so each row masks everything.
func (rt *Router) appOverridesForList(ctx context.Context) (map[string]store.AppEnvSettings, bool) {
	if rt.envProtect.settings == nil {
		return nil, true
	}
	all, err := rt.envProtect.settings.ListAppEnvSettings(ctx)
	if err != nil {
		rt.logger.Error("api: list app env settings failed", slog.String("error", err.Error()))
		return nil, false
	}
	return all, true
}

// redactListedApp masks one row of a list response with preloaded settings.
func redactListedApp(res *appResource, svc store.DesiredService, all map[string]store.AppEnvSettings, ok bool) {
	overrides := all[svc.Name].SensitiveOverrides
	if !ok {
		overrides = maskEverything(svc.Env)
	}
	redactAppEnvFields(res, svc, overrides)
	res.SecretsWriteOnly = all[svc.Name].SecretsWriteOnly || !ok
}

// mergeEnvPlaceholders resolves masked placeholders in an update against the
// stored env, writing a 400 when a placeholder has nothing to keep.
func (rt *Router) mergeEnvPlaceholders(w http.ResponseWriter, req *appResource, existing *store.DesiredService) bool {
	merged, err := envredact.Merge(req.Env, existing.Env)
	var pe *envredact.PlaceholderError
	if errors.As(err, &pe) {
		writeError(w, http.StatusBadRequest, pe.Error())
		return false
	}
	req.Env = merged
	if len(req.PreviewEnvOverrides) > 0 {
		mergedPreview, err := envredact.Merge(req.PreviewEnvOverrides, existing.PreviewEnvOverrides)
		if errors.As(err, &pe) {
			writeError(w, http.StatusBadRequest, pe.Error())
			return false
		}
		req.PreviewEnvOverrides = mergedPreview
	}
	return true
}

// copyEnvSettings carries a source app's protection state onto a clone, so
// a variable the operator flagged sensitive stays flagged. On an error the
// caller must remove the clone: without the row its values are revealable.
func (rt *Router) copyEnvSettings(ctx context.Context, from, to string) error {
	src, err := rt.carriedEnvSettings(ctx, from)
	if err != nil {
		return err
	}
	return rt.saveCarriedEnvSettings(ctx, to, src)
}

// carriedEnvSettings loads the protection state a copy of the app must keep, nil when it has none.
func (rt *Router) carriedEnvSettings(ctx context.Context, app string) (*store.AppEnvSettings, error) {
	if rt.envProtect.settings == nil {
		return nil, nil
	}
	src, err := rt.envProtect.settings.GetAppEnvSettings(ctx, app)
	if err != nil {
		return nil, fmt.Errorf("load env settings of %q: %w", app, err)
	}
	if len(src.SensitiveOverrides) == 0 && !src.SecretsWriteOnly {
		return nil, nil
	}
	return &src, nil
}

// saveCarriedEnvSettings writes settings from carriedEnvSettings onto an app that already exists.
func (rt *Router) saveCarriedEnvSettings(ctx context.Context, app string, src *store.AppEnvSettings) error {
	if src == nil {
		return nil
	}
	if rt.envProtect.settings == nil {
		return fmt.Errorf("save env settings of %q: settings store unavailable", app)
	}
	next := *src
	next.AppName = app
	if err := rt.envProtect.settings.SaveAppEnvSettings(ctx, next); err != nil {
		return fmt.Errorf("save env settings of %q: %w", app, err)
	}
	return nil
}

// lockEnvSettings guards a read then save of one app's protection settings. It is a leaf lock, apart from
// the app name lock, because a preview deploy already holds that one when it merges.
func lockEnvSettings(app string) func() {
	return lockAppName("env-settings/" + app)
}

// mergeEnvSettings adds src's protection to an app that may have its own: a choice made on the app stays.
func (rt *Router) mergeEnvSettings(ctx context.Context, app string, src *store.AppEnvSettings) error {
	if src == nil {
		return nil
	}
	defer lockEnvSettings(app)()
	own, err := rt.carriedEnvSettings(ctx, app)
	if err != nil {
		return err
	}
	if own == nil {
		return rt.saveCarriedEnvSettings(ctx, app, src)
	}
	next := store.AppEnvSettings{SensitiveOverrides: maps.Clone(src.SensitiveOverrides), SecretsWriteOnly: own.SecretsWriteOnly || src.SecretsWriteOnly}
	if next.SensitiveOverrides == nil {
		next.SensitiveOverrides = make(map[string]bool, len(own.SensitiveOverrides))
	}
	maps.Copy(next.SensitiveOverrides, own.SensitiveOverrides)
	return rt.saveCarriedEnvSettings(ctx, app, &next)
}

// redactedEnvMap masks a shared env layer (organization, project,
// environment) by automatic classification.
func redactedEnvMap(vars map[string]string) map[string]string {
	out, _ := envredact.Map(vars, nil)
	return out
}
