package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/compose/promptarg"
	"github.com/glincker/levelrail/internal/integrations"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/sharedenv"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// pendingKindShared names changed variables of the organization, project, environment or an integration.
const pendingKindShared = "shared"

// Names of settings only the released copy can compare, listed beside the applied field names.
const (
	releasedKeyDatabase = "database"
	releasedKeyStorage  = "storage"
	releasedKeyEmail    = "email"
	releasedKeyModels   = "models"
)

// inheritedInputs are the parts of a start that the hashes of the app's own env and fields do not cover. It holds
// plaintext, so it only ever goes into the plan's HMAC or a comparison.
type inheritedInputs struct {
	EnvDirty bool
	// Tiers are the shared variables by scope, as a new container would get them.
	Tiers map[string]map[string]string
	// Slots are the secret file contents and prompted argument values by slot.
	Slots    map[string]string
	Database *store.DatabaseAttachment
	Storage  string
	Models   []store.AppModelAttachment
	Email    *store.AppEmailAttachment
}

func (rt *Router) inheritedInputs(ctx context.Context, svc store.DesiredService) (inheritedInputs, error) {
	// ref: 906f2f77b09c
	in := inheritedInputs{
		EnvDirty: svc.EnvDirty, Database: svc.DatabaseAttachment, Storage: svc.StorageTargetID,
		Tiers: map[string]map[string]string{}, Slots: map[string]string{},
	}
	if err := rt.readSharedTiers(ctx, svc, in.Tiers); err != nil {
		return in, err
	}
	for _, slot := range secretSlots(svc) {
		v, ok, err := rt.storedSecret(ctx, svc.Name, slot)
		if err != nil {
			return in, fmt.Errorf("read secret slot: %w", err)
		}
		if ok {
			in.Slots[slot] = v
		}
	}
	if db, ok := rt.apps.(interface {
		ListAppModelAttachments(ctx context.Context, app string) ([]store.AppModelAttachment, error)
	}); ok {
		var err error
		if in.Models, err = db.ListAppModelAttachments(ctx, svc.Name); err != nil {
			return in, fmt.Errorf("list attached models: %w", err)
		}
	}
	if db, ok := rt.apps.(interface {
		GetAppEmailAttachment(ctx context.Context, app string) (store.AppEmailAttachment, error)
	}); ok {
		a, err := db.GetAppEmailAttachment(ctx, svc.Name)
		switch {
		case err == nil:
			in.Email = &a
		case !errors.Is(err, store.ErrAppEmailNotFound):
			return in, fmt.Errorf("read email attachment: %w", err)
		}
	}
	return in, nil
}

// readSharedTiers fills tiers the way a container create resolves them.
func (rt *Router) readSharedTiers(ctx context.Context, svc store.DesiredService, tiers map[string]map[string]string) error {
	projectID := svc.ProjectID
	if svc.Labels[spec.NoSharedEnvLabel] != "" {
		projectID = ""
	}
	if st, ok := rt.apps.(sharedenv.Store); ok {
		manager, _ := rt.secrets.(*secrets.Manager)
		shared := sharedenv.NewResolver(st, manager)
		for _, t := range []struct {
			tier, id string
			list     func(ctx context.Context, id string) (map[string]string, error)
		}{
			{store.ReleasedTierOrganization, projectID, shared.ListOrganizationEnvVarsForProject},
			{store.ReleasedTierProject, projectID, shared.ListProjectEnvVars},
			{store.ReleasedTierEnvironment, svc.EnvironmentID, shared.ListEnvironmentEnvVars},
		} {
			if t.id == "" {
				continue
			}
			vars, err := t.list(ctx, t.id)
			if err != nil {
				return fmt.Errorf("read %s variables: %w", t.tier, err)
			}
			tiers[t.tier] = vars
		}
	}
	if rt.appIntegrations == nil {
		return nil
	}
	attached, err := rt.appIntegrations.ListAppIntegrationsForService(ctx, svc.Name)
	if err != nil {
		return fmt.Errorf("list attached integrations: %w", err)
	}
	vars := map[string]string{}
	for _, row := range attached {
		def, ok := integrations.Get(row.IntegrationKey)
		if !ok {
			continue
		}
		for _, field := range def.EnvVars {
			v, ok, err := rt.storedSecret(ctx, store.AppIntegrationSecretsKey(svc.Name, row.IntegrationKey), field.Name)
			if err != nil {
				return fmt.Errorf("read integration %q: %w", row.IntegrationKey, err)
			}
			if !ok {
				v, ok = field.Default, field.Default != ""
			}
			if ok {
				vars[field.Name] = v
			}
		}
	}
	tiers[store.ReleasedTierIntegrations] = vars
	return nil
}

func (rt *Router) storedSecret(ctx context.Context, namespace, key string) (string, bool, error) {
	if rt.secrets == nil {
		return "", false, nil
	}
	if err := secrets.AppNamespace(namespace); err != nil {
		return "", false, err
	}
	exists, err := rt.secrets.Exists(ctx, namespace, key)
	if err != nil || !exists {
		return "", false, err
	}
	v, err := rt.secrets.Resolve(ctx, namespace, key)
	return v, err == nil, err
}

// secretSlots lists the slots of svc that hold a secret file or a prompted command value.
func secretSlots(svc store.DesiredService) []string {
	var out []string
	for _, f := range svc.Files {
		if f.Secret {
			out = append(out, store.FileSecretKey(f.Path))
		}
	}
	return append(out, promptedSlots(svc)...)
}

func promptedSlots(svc store.DesiredService) []string {
	var out []string
	for _, entry := range slices.Concat(svc.Command, svc.Entrypoint) {
		for _, v := range promptarg.Find(entry) {
			out = append(out, promptarg.SecretKey(v.Key))
		}
	}
	return out
}

// changedSince names what differs between the released settings and in: shared variables and settings, no values.
func (in inheritedInputs) changedSince(svc store.DesiredService, s store.ReleasedSettings, releasedAt time.Time) (shared, config []string) {
	for _, tier := range []string{store.ReleasedTierOrganization, store.ReleasedTierProject, store.ReleasedTierEnvironment, store.ReleasedTierIntegrations} {
		was, now := s.Tiers[tier], in.Tiers[tier]
		for k, v := range now {
			if old, ok := was[k]; !ok || old != v {
				shared = append(shared, k)
			}
		}
		for k := range was {
			if _, ok := now[k]; !ok {
				shared = append(shared, k)
			}
		}
	}
	changed := func(slot string) bool {
		old, had := s.Secrets[slot]
		now, has := in.Slots[slot]
		return had != has || old != now
	}
	for _, f := range svc.Files {
		if f.Secret && changed(store.FileSecretKey(f.Path)) {
			config = append(config, store.AppliedFieldFiles)
		}
	}
	if slices.ContainsFunc(promptedSlots(svc), changed) {
		config = append(config, store.AppliedFieldCommand)
	}
	if !reflect.DeepEqual(in.Database, s.DatabaseAttachment) {
		config = append(config, releasedKeyDatabase)
	}
	if in.Storage != s.StorageTargetID {
		config = append(config, releasedKeyStorage)
	}
	// The copy keeps the variable names of attachments, not which one gave them.
	var models, attached []string
	for _, m := range in.Models {
		models = append(models, m.EnvVars()...)
	}
	attached = append(attached, models...)
	if in.Email != nil {
		attached = append(attached, appSMTPEnvNames...)
	}
	released := func(k string) bool { return slices.Contains(s.Platform, k) }
	if slices.ContainsFunc(in.Models, func(m store.AppModelAttachment) bool { return m.CreatedAt.After(releasedAt) }) ||
		slices.ContainsFunc(models, func(k string) bool { return !released(k) }) ||
		slices.ContainsFunc(s.Platform, func(k string) bool { return !slices.Contains(attached, k) && !slices.Contains(appSMTPEnvNames, k) }) {
		config = append(config, releasedKeyModels)
	}
	if (in.Email != nil && (in.Email.CreatedAt.After(releasedAt) || !slices.ContainsFunc(appSMTPEnvNames, released))) ||
		(in.Email == nil && slices.ContainsFunc(s.Platform, func(k string) bool { return slices.Contains(appSMTPEnvNames, k) && !slices.Contains(models, k) })) {
		config = append(config, releasedKeyEmail)
	}
	slices.Sort(shared)
	slices.Sort(config)
	return slices.Compact(shared), slices.Compact(config)
}

// withInheritedChanges adds shared and config to the changes a release would make. The env latch without a key only
// said that something of the kind changed, so named keys replace it.
func withInheritedChanges(changes []pendingChange, shared, config []string, since string) []pendingChange {
	if len(shared)+len(config) == 0 {
		return changes
	}
	out := slices.DeleteFunc(slices.Clone(changes), func(c pendingChange) bool { return c.Kind == pendingKindEnv && len(c.Keys) == 0 })
	if len(config) > 0 {
		i := slices.IndexFunc(out, func(c pendingChange) bool { return c.Kind == pendingKindConfig })
		if i < 0 {
			out, i = append(out, pendingChange{Kind: pendingKindConfig, Since: since}), len(out)
		}
		keys := slices.Concat(out[i].Keys, config)
		slices.Sort(keys)
		out[i].Keys = slices.Compact(keys)
	}
	if len(shared) > 0 {
		out = append(out, pendingChange{Kind: pendingKindShared, Keys: shared, Since: since})
	}
	return out
}

// nameInheritedChanges adds the names behind the env latch: what a restart of svc also takes from its project,
// environment and attachments. Without a readable copy of the live settings the names are unknown.
func (rt *Router) nameInheritedChanges(ctx context.Context, svc store.DesiredService, changes []pendingChange) []pendingChange {
	if !svc.EnvDirty || len(changes) == 0 {
		return changes
	}
	rec, err := rt.matchingCopy(ctx, svc)
	if err == nil && rec == nil {
		return changes
	}
	var settings store.ReleasedSettings
	if err == nil {
		settings, err = rt.openReleased(ctx, rec)
	}
	var in inheritedInputs
	if err == nil {
		in, err = rt.inheritedInputs(ctx, svc)
	}
	if err != nil {
		rt.logger.Warn("api: name inherited changes failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return changes
	}
	_, config := in.changedSince(svc, settings, rec.ReleasedAt)
	own, unresolved := rt.desiredEnvHashes(ctx, svc)
	was, now := effectiveTiers(settings.Tiers), effectiveTiers(in.Tiers)
	var shared []string
	names := maps.Clone(was)
	maps.Copy(names, now)
	for k := range names {
		old, had := was[k]
		v, has := now[k]
		_, hidden := own[k]
		_, linked := svc.DatabaseEnv[k]
		// A name the app sets itself wins, so a shared change of it never arrives.
		if (had == has && old == v) || hidden || linked || slices.Contains(unresolved, k) {
			continue
		}
		shared = append(shared, k)
	}
	slices.Sort(shared)
	return withInheritedChanges(changes, shared, config, rec.ReleasedAt.UTC().Format(time.RFC3339))
}

// effectiveTiers merges the shared tiers in the order a container create does: the later one wins.
func effectiveTiers(tiers map[string]map[string]string) map[string]string {
	out := map[string]string{}
	for _, tier := range []string{store.ReleasedTierOrganization, store.ReleasedTierProject, store.ReleasedTierEnvironment, store.ReleasedTierIntegrations} {
		maps.Copy(out, tiers[tier])
	}
	return out
}

// releasePlan identifies everything a start on the saved settings of svc would use, for a confirm that must not
// cover a later change. It is keyed with the sealed copy, so nobody can test guesses of a secret against it.
func (rt *Router) releasePlan(ctx context.Context, svc store.DesiredService, rec *store.ReleasedRecord) (string, error) {
	env, unresolved := rt.desiredEnvHashes(ctx, svc)
	slices.Sort(unresolved)
	in, err := rt.inheritedInputs(ctx, svc)
	if err != nil {
		return "", err
	}
	// An empty tier and a missing one start the same container.
	maps.DeleteFunc(in.Tiers, func(_ string, vars map[string]string) bool { return len(vars) == 0 })
	raw, err := json.Marshal([]any{rec.ReleaseKey, env, store.AppliedFields(svc), unresolved, in})
	if err != nil {
		return "", errors.New("encode release plan")
	}
	mac := hmac.New(sha256.New, rec.Sealed)
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil)), nil
}
