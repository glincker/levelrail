package api

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/secrets"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// Pending change kinds and apply actions.
const (
	pendingKindEnv    = "env"
	pendingKindSecret = "secret"
	pendingKindConfig = "config"

	pendingApplyRestart = "restart"
)

type pendingChange struct {
	Kind  string   `json:"kind"`
	Keys  []string `json:"keys,omitempty"`
	Since string   `json:"since"`
}

type pendingChangesResource struct {
	Pending     bool            `json:"pending"`
	Changes     []pendingChange `json:"changes"`
	ApplyAction string          `json:"apply_action"`
	// Released is set where saved changes need an approved deploy and the settings of the last release are kept.
	Released *releasedStatus `json:"released,omitempty"`
}

// computePendingChanges compares desired state with the last release that
// went live. A snapshot naming an older release still counts: a rollout in
// flight has not made anything live yet. Without any snapshot (a container
// from before snapshots) only the env_dirty latch and secret events are known.
func (rt *Router) computePendingChanges(ctx context.Context, svc store.DesiredService) (pendingChangesResource, error) {
	res := pendingChangesResource{Changes: []pendingChange{}, ApplyAction: pendingApplyRestart}
	events := rt.appEvents()
	// A static site has no container to restart, so there is nothing to apply.
	if svc.Suspended || events == nil || rt.isStaticSiteApp(ctx, svc.Name) {
		return res, nil
	}
	applied, err := events.GetAppliedConfig(ctx, svc.Name)
	if err != nil {
		return res, err
	}
	var envKeys, secretKeys, configKeys []string
	switch {
	case applied != nil:
		wantEnv, unresolved := rt.desiredEnvHashes(ctx, svc)
		hashes := make(map[string]string, len(applied.EnvHashes))
		for k, h := range applied.EnvHashes {
			if !slices.Contains(unresolved, k) {
				hashes[k] = h
			}
		}
		snapshot := *applied
		snapshot.EnvHashes = hashes
		drift := store.DiffApplied(&snapshot, wantEnv, store.AppliedFields(svc))
		secretSet := append(slices.Collect(maps.Keys(svc.VaultEnv)), store.SecretEnvNames(svc.SecretEnv)...)
		secretSet = append(secretSet, strings.Split(applied.Fields[store.AppliedFieldSecretKeys], ",")...)
		for _, k := range drift.EnvKeys {
			if slices.Contains(secretSet, k) {
				secretKeys = append(secretKeys, k)
			} else {
				envKeys = append(envKeys, k)
			}
		}
		configKeys = drift.ConfigKeys
	default:
		if svc.EnvDirty {
			res.Changes = append(res.Changes, pendingChange{Kind: pendingKindEnv, Since: rt.pendingSince(ctx, events, svc.Name, nil, store.AppEventEnvChange)})
		}
		if secretEvents, err := events.ListAppEvents(ctx, svc.Name, nil, time.Time{}, []string{store.AppEventSecretChange}, 1); err == nil && len(secretEvents) > 0 {
			res.Changes = append(res.Changes, pendingChange{Kind: pendingKindSecret, Since: rt.pendingSince(ctx, events, svc.Name, nil, store.AppEventSecretChange)})
		}
	}

	// Changes the hashes cannot see (a database pooler toggle alters resolved
	// link values) latch env_dirty, so honor it when no key already drifted.
	if applied != nil && svc.EnvDirty && len(envKeys) == 0 && len(secretKeys) == 0 {
		res.Changes = append(res.Changes, pendingChange{Kind: pendingKindEnv, Since: rt.pendingSince(ctx, events, svc.Name, applied, store.AppEventEnvChange)})
	}

	add := func(kind string, keys []string, eventKind string) {
		if len(keys) == 0 {
			return
		}
		res.Changes = append(res.Changes, pendingChange{Kind: kind, Keys: keys, Since: rt.pendingSince(ctx, events, svc.Name, applied, eventKind)})
	}
	add(pendingKindEnv, envKeys, store.AppEventEnvChange)
	add(pendingKindSecret, secretKeys, store.AppEventSecretChange)
	add(pendingKindConfig, configKeys, store.AppEventConfigChange)
	res.Pending = len(res.Changes) > 0
	return res, nil
}

// desiredEnvHashes hashes the env svc's next container gets from the app itself,
// without the keys in unresolved.
func (rt *Router) desiredEnvHashes(ctx context.Context, svc store.DesiredService) (hashes map[string]string, unresolved []string) {
	secretValues, unresolved := rt.declaredSecretValues(ctx, svc)
	hashes = store.AppEnvHashes(svc.Name, svc.Env, secretValues)
	maps.Copy(hashes, store.VaultEnvHashes(svc.Name, svc.VaultEnv))
	for _, k := range unresolved {
		delete(hashes, k)
	}
	return hashes, unresolved
}

// recreateMark is what a redeploy recreated an app with: the restart nonce of
// the new container and the hashed config it was made from.
type recreateMark struct {
	nonce      string
	env        map[string]string
	fields     map[string]string
	unresolved []string
}

func (rt *Router) newRecreateMark(ctx context.Context, svc store.DesiredService) recreateMark {
	env, unresolved := rt.desiredEnvHashes(ctx, svc)
	return recreateMark{nonce: svc.RestartNonce, env: env, fields: store.AppliedFields(svc), unresolved: unresolved}
}

// recreateInFlight reports whether a redeploy already recreates stored's
// container with want's config and that container is not live yet.
func (rt *Router) recreateInFlight(ctx context.Context, want, stored store.DesiredService) bool {
	v, ok := rt.recreates.Load(stored.Name)
	events := rt.appEvents()
	if !ok || events == nil {
		return false
	}
	want.RestartNonce = stored.RestartNonce
	if !reflect.DeepEqual(v, rt.newRecreateMark(ctx, want)) {
		return false
	}
	applied, err := events.GetAppliedConfig(ctx, stored.Name)
	if err != nil {
		return false
	}
	return applied == nil || applied.Release != application.ContainerName(stored.Name, application.NameImage(stored), stored.RestartNonce)
}

// declaredSecretValues resolves the app's declared secrets for hashing only.
// unresolved names keys whose value could not be read, which the comparison
// then ignores instead of reporting as removed.
func (rt *Router) declaredSecretValues(ctx context.Context, svc store.DesiredService) (values map[string]string, unresolved []string) {
	values = map[string]string{}
	for _, ref := range svc.SecretEnv {
		if rt.secrets == nil {
			unresolved = append(unresolved, ref.Name)
			continue
		}
		if secrets.AppNamespace(svc.Name) != nil {
			unresolved = append(unresolved, ref.Name)
			continue
		}
		exists, err := rt.secrets.Exists(ctx, svc.Name, ref.Name)
		if err != nil {
			unresolved = append(unresolved, ref.Name)
			continue
		}
		if !exists {
			continue
		}
		v, err := rt.secrets.Resolve(ctx, svc.Name, ref.Name)
		if err != nil {
			unresolved = append(unresolved, ref.Name)
			continue
		}
		values[ref.Name] = v
	}
	return values, unresolved
}

// pendingSince is when the oldest still-unapplied change of eventKind was
// made: the first such event after the container was created, else the
// creation time itself.
func (rt *Router) pendingSince(ctx context.Context, events appEventStore, name string, applied *store.AppliedConfig, eventKind string) string {
	var after time.Time
	if applied != nil {
		after = applied.AppliedAt
	}
	fallback := time.Now()
	if applied != nil {
		fallback = applied.AppliedAt
	}
	list, err := events.ListAppEvents(ctx, name, nil, after, []string{eventKind}, timelineMaxLimit)
	if err == nil && len(list) > 0 {
		fallback = list[len(list)-1].CreatedAt
	}
	return fallback.UTC().Format(time.RFC3339)
}

// handlePendingChanges handles GET /api/v1/apps/{name}/pending-changes.
func (rt *Router) handlePendingChanges(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: pending changes: load app failed", err, slog.String("name", name))
		return
	}
	res, err := rt.computePendingChanges(r.Context(), *svc)
	if err != nil {
		rt.internalError(w, "api: pending changes failed", err, slog.String("name", name))
		return
	}
	res.Changes = rt.nameInheritedChanges(r.Context(), *svc, res.Changes)
	if res.Released, err = rt.releasedStatusOf(r.Context(), *svc); err != nil {
		rt.internalError(w, "api: pending changes: read released settings failed", err, slog.String("name", name))
		return
	}
	if res.Released != nil {
		if res.Released.CanRelease = rt.callerHasAbility(r, AbilityRoot); !res.Released.CanRelease {
			res.Released.Plan = ""
		}
	}
	writeJSON(w, http.StatusOK, res)
}

// msgPendingUnknown refuses a restart in a protected environment when the pending state cannot be read.
const msgPendingUnknown = "could not read whether this app has saved changes waiting, and a restart in a protected environment must not release them: retry later"

// hintRestartReleasesChanges names the way out: an approved deploy also applies the saved changes.
const hintRestartReleasesChanges = "this app has saved changes and a restart would release them without approval: deploy it with POST /api/v1/apps/{name}/deploys so they go through approval, or have an admin lift the protection first"

// protectedRestartReason says why restarting svc would release saved changes past the approval flow,
// "" when it may restart. An error means the environment itself could not be checked.
func (rt *Router) protectedRestartReason(ctx context.Context, svc store.DesiredService) (string, error) {
	return rt.protectedReleaseReason(ctx, svc, hintRestartReleasesChanges, msgPendingUnknown)
}

// msgStartPendingUnknown refuses a start in a protected environment when the pending state cannot be read.
const msgStartPendingUnknown = "could not read whether this app has saved changes waiting, and a start in a protected environment must not release them: retry later, or ask an administrator to start it"

// hintStartReleasesChanges names the way back up for a stopped app with saved changes. An approved deploy is not
// one: what it approved is not recorded, so a later save cannot be told apart from it.
const hintStartReleasesChanges = "this app has saved changes and a start would release them without approval: ask an administrator to start it, which releases them and is recorded in the audit log"

const (
	holdChangesPending        = "changes_pending"
	auditStartReleasedChanges = "app.start_released_changes"
	msgStartReleasedChanges   = "started, and its saved changes were released without approval"
	msgAlreadyRunning         = "app is already running"
)

// protectedStartReason is protectedRestartReason for bringing svc up on its saved settings. Stopping removed its
// container, so without a released copy a start can only use those.
func (rt *Router) protectedStartReason(ctx context.Context, svc store.DesiredService) (string, error) {
	// A stopped app reports nothing pending, but its start applies what was saved.
	svc.Suspended = false
	return rt.protectedReleaseReason(ctx, svc, hintStartReleasesChanges, msgStartPendingUnknown)
}

// startGate decides a start by hand. With a released copy the default start uses it and releases nothing. releases
// means a root caller's start makes the saved changes live, which must be audited and said.
func (rt *Router) startGate(r *http.Request, svc store.DesiredService) (refusal string, releases bool, err error) {
	if svc.Suspended {
		if hold, err := rt.volumeWorkHold(r.Context(), svc.Name); err != nil || hold != "" {
			return hold, false, err
		}
	}
	reason, err := rt.protectedStartReason(r.Context(), svc)
	if err != nil || reason == "" {
		return "", false, err
	}
	root := rt.callerHasAbility(r, AbilityRoot)
	rec, err := rt.releasedCopy(r.Context(), svc)
	if err != nil {
		return "", false, err
	}
	if rec != nil {
		plan := r.URL.Query().Get(queryReleaseChanges)
		switch {
		case plan == "" && !rt.releasedReadable(r.Context(), rec):
			return msgReleasedUnreadable, false, nil
		case plan == "":
			return "", false, nil
		case !root:
			return msgReleaseNeedsRoot, false, nil
		}
		now, err := rt.releasePlan(r.Context(), svc, rec)
		if err != nil {
			return "", false, err
		}
		if !hmac.Equal([]byte(plan), []byte(now)) {
			return msgReleasePlanStale, false, nil
		}
	}
	if root {
		return "", true, nil
	}
	return reason, false, nil
}

// auditStartRelease records that a root caller's start released name's saved changes.
func (rt *Router) auditStartRelease(r *http.Request, name string) {
	rt.auditNamedDetail(r, auditStartReleasedChanges, "/api/v1/apps/"+url.PathEscape(name)+"/start", http.StatusOK, msgStartReleasedChanges)
}

// SavedChangesHold says why bringing name up now would release saved changes without approval, "" when it may start.
func (rt *Router) SavedChangesHold(ctx context.Context, name string) (string, error) {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return rt.unattendedStartReason(ctx, *svc)
}

func (rt *Router) protectedReleaseReason(ctx context.Context, svc store.DesiredService, hint, unknown string) (string, error) {
	env, protected, err := rt.protectedEnvironmentOf(ctx, svc.Name)
	if err != nil || !protected {
		return "", err
	}
	releases, err := rt.restartReleasesChanges(ctx, svc)
	if err != nil {
		rt.logger.Error("api: check pending changes in a protected environment failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
		return unknown, nil
	}
	if releases {
		return approvalStateText(env) + hint, nil
	}
	return "", nil
}

// restartReleasesChanges reports whether a restart would make saved changes live. Without a snapshot only
// env_dirty counts: a secret event there may be long applied and would block every restart for good.
func (rt *Router) restartReleasesChanges(ctx context.Context, svc store.DesiredService) (bool, error) {
	events := rt.appEvents()
	if events == nil {
		return svc.EnvDirty, nil
	}
	applied, err := events.GetAppliedConfig(ctx, svc.Name)
	if err != nil {
		return false, err
	}
	if applied == nil {
		return svc.EnvDirty, nil
	}
	// The comparison leaves unreadable secrets out, so they are an error here.
	if _, unresolved := rt.declaredSecretValues(ctx, svc); len(unresolved) > 0 {
		return false, fmt.Errorf("%d declared secrets could not be read", len(unresolved))
	}
	res, err := rt.computePendingChanges(ctx, svc)
	return res.Pending, err
}

// applyReasonEnvOnSet marks a restart the CLI made because the runtime setting asked for it.
const applyReasonEnvOnSet = "env_apply_on_set"

type applyPendingResult struct {
	AttemptID string `json:"attempt_id,omitempty"`
}

// handleApplyPending handles POST /api/v1/apps/{name}/apply-pending: recreates
// the container so it picks up the pending env, secret and config changes.
// Nothing pending is a no-op that still answers 202.
func (rt *Router) handleApplyPending(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	res, ok := rt.checkApplyPending(w, r, name)
	switch {
	case !ok:
	case !res.Pending:
		writeJSON(w, http.StatusAccepted, applyPendingResult{})
	default:
		rt.applyPending(w, r, name, res)
	}
}

// checkApplyPending runs every refusal of apply-pending; ok false means w holds the refusal. It changes nothing.
func (rt *Router) checkApplyPending(w http.ResponseWriter, r *http.Request, name string) (res pendingChangesResource, ok bool) {
	if rt.refuseIfProtectedEnvironment(w, r, name, hintRuntimeChangeProtected) {
		return res, false
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return res, false
	}
	if err != nil {
		rt.internalError(w, "api: apply pending: load app failed", err, slog.String("name", name))
		return res, false
	}
	res, err = rt.computePendingChanges(r.Context(), *svc)
	if err != nil {
		rt.internalError(w, "api: apply pending failed", err, slog.String("name", name))
		return res, false
	}
	if !res.Pending {
		return res, true
	}
	res.Changes = rt.nameInheritedChanges(r.Context(), *svc, res.Changes)
	// A stopped app has nothing pending and was answered above; one stopped just now still gets its nonce.
	svc, ok = rt.loadRestartable(w, r, name)
	if !ok || rt.refuseRestartNow(w, r, *svc) || rt.refuseNodeFull(r.Context(), w, svc.NodeID) {
		return res, false
	}
	return res, true
}

// applyPending restarts an app that passed checkApplyPending and records it.
func (rt *Router) applyPending(w http.ResponseWriter, r *http.Request, name string, res pendingChangesResource) {
	if err := rt.restartService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: apply pending: restart failed", err, slog.String("name", name))
		return
	}
	var keys []string
	var kinds []string
	for _, c := range res.Changes {
		kinds = append(kinds, c.Kind)
		keys = append(keys, c.Keys...)
	}
	slices.Sort(keys)
	detail := "restarted to apply " + strings.Join(kinds, ", ")
	// Only a known reason is echoed, so the query cannot inject audit text.
	if r.URL.Query().Get("reason") == applyReasonEnvOnSet {
		detail += " (apps.env_apply_on_set is on)"
	}
	rt.recordAppEvent(r, store.AppEvent{
		AppName: name, Kind: store.AppEventRestart, Keys: keys,
		Title:  "Applied pending changes",
		Detail: detail,
	})
	rt.nudgeReconciler()
	writeJSON(w, http.StatusAccepted, applyPendingResult{})
}
