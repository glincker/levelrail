package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/secrets"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// handleDeleteApp deletes an app and its containers, routes and certificates.
//
// handleDeleteApp handles DELETE /api/v1/apps/{name}. 204 means containers are
// gone; 202 means desired state is deleted but teardown is retried by a
// tombstone (application.DeleteFinalizer). An emptied store.App row is removed too.
// ?cleanup=webhook,alerts,status,monitors (or all) also removes those, reported per item in "cleanup".
func (rt *Router) handleDeleteApp(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	cleanupKinds, err := parseRemovalKinds(r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if rt.refuseIfProtected(w, r, name) {
		return
	}
	// An unreadable app must not skip the site check or the approval hold below.
	svc, serr := rt.apps.GetDesiredService(r.Context(), name)
	if serr != nil && !errors.Is(serr, store.ErrServiceNotFound) {
		rt.internalError(w, "api: delete app: load failed", serr, slog.String("name", name))
		return
	}
	// Checked for the requester; an approved replay has no caller of its own.
	if serr == nil && r.Context().Value(riskyApprovedKey{}) == nil {
		if denied, derr := rt.siteDeniedWithApp(r, *svc); derr != nil {
			rt.internalError(w, "api: delete app: check static sites failed", derr, slog.String("name", name))
			return
		} else if denied != "" {
			writeError(w, http.StatusForbidden, deniedSiteMessage(denied))
			return
		}
	}
	// The approval hold goes first so an opted-in project parks the delete; an approved replay skips both.
	if serr == nil && rt.holdRiskyAction(w, r, svc.EnvironmentID, name, store.DeployApprovalActionDeleteApp, rt.heldDeletePath(r, name, cleanupKinds)) {
		return
	}
	if r.Context().Value(riskyApprovedKey{}) == nil && rt.refuseIfProtectedEnvironment(w, r, name, hintDeleteProtected) {
		return
	}
	retained, err := rt.retainedDeployServicesStrict(r.Context())
	if err != nil {
		rt.internalError(w, "api: delete app: list retained copies failed", err, slog.String("name", name))
		return
	}
	if retained[name] {
		writeError(w, http.StatusConflict, "this is a retained copy of an earlier deploy that the platform manages; it is removed automatically")
		return
	}
	purge, targets, ok := rt.appDeleteDataPlan(w, r, name)
	if !ok {
		return
	}
	if err := store.CheckWriteGuard(r.Context()); err != nil {
		rt.internalError(w, "api: delete app not run", err, slog.String("name", name))
		return
	}
	if rt.detachAppForDelete(w, r, name) {
		return
	}
	// Read while the app exists; nothing outside is touched before the delete succeeded.
	var cleanup *appCleanup
	if len(cleanupKinds) > 0 {
		if svc, err := rt.apps.GetDesiredService(r.Context(), name); err == nil {
			cleanup = rt.prepareAppCleanup(r, *svc, cleanupKinds)
		}
	}
	var undo *store.DesiredService
	if !purge {
		// Without this read the delete would have no undo entry.
		if undo, err = rt.apps.GetDesiredService(r.Context(), name); err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.internalError(w, "api: delete app: read for undo failed", err, slog.String("name", name))
			return
		}
	}
	// A closed tab must not stop the cleanup halfway and leave orphaned rows.
	delCtx := context.WithoutCancel(r.Context())
	removeDNS := r.URL.Query().Get("remove_dns") == "true"
	if removeDNS {
		delCtx = context.WithValue(delCtx, removeDNSKey{}, true)
	}
	var dnsResults []removalResult
	if removeDNS {
		delCtx = context.WithValue(delCtx, dnsReportKey{}, &dnsResults)
	}
	var willNotRestore []string
	if st := rt.recentlyDeleted(); undo != nil && st != nil && rt.recentlyDeletedWindow(delCtx) > 0 {
		// Without its protection the undone app would show values that were hidden.
		envSettings, err := rt.carriedEnvSettings(delCtx, name)
		if err != nil {
			rt.internalError(w, "api: delete app: read for undo failed", err, slog.String("name", name))
			return
		}
		willNotRestore = append(rt.undoLostCategories(delCtx, *undo), cleanup.undoCategories()...)
		marks := appUndoMarks{Needs: willNotRestore, RemoveDNS: removeDNS, FirewallRules: rt.undoFirewallRules(delCtx, name), FunctionRoutes: rt.undoFunctionRoutes(delCtx, name), Sleep: rt.undoAppSleep(delCtx, name), EnvSettings: envSettings}
		if entry, ok := rt.deletedEntry(r, store.RecentlyDeletedApp, name, appUndoSnapshot{DesiredService: *undo, Undo: marks}, ""); ok {
			// The reservation is written under the name lock, in deleteAppGuarded, before history is relied on.
			if removeDNS {
				dnsResults = rt.scheduledDNSRemoval(delCtx, *undo)
			}
			delCtx = withSoftDelete(store.WithKeptRevisions(delCtx), func(c context.Context) error { return st.AddRecentlyDeleted(c, entry) })
		}
	}
	teardownErr, err := rt.deleteAppGuarded(delCtx, name, rt.approvedTargetGuard(delCtx))
	var superseded *deployApprovalDecisionError
	if errors.As(err, &superseded) {
		writeError(w, superseded.status, superseded.reason)
		return
	}
	if errors.Is(err, store.ErrServiceNotFound) {
		if rt.repeatAppCleanup(w, r, name, cleanupKinds) {
			return
		}
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete app failed", err, slog.String("name", name))
		return
	}
	// A failed teardown keeps the app retrying, so its schedules stay too.
	if teardownErr == nil {
		rt.dropVolumeBackups(context.WithoutCancel(r.Context()), name)
	}
	var kept []unremovedVolume
	if purge && teardownErr == nil {
		kept = rt.removeDataVolumes(context.WithoutCancel(r.Context()), "app/"+name, targets)
	} else if purge {
		for _, t := range targets {
			kept = append(kept, unremovedVolume{Name: t.name, NodeID: t.node, NodeName: rt.volumeNodeName(r.Context(), t.node), Reason: "containers are not removed yet"})
		}
	}
	rt.changes.Publish(changeApps, name)
	rt.purgeAppAccess(name)
	rt.nudgeReconciler()
	cleaned := append(rt.runAppCleanups(r, cleanup), dnsResults...)
	answer := func(status int, body map[string]any) {
		if len(cleaned) > 0 {
			body["cleanup"] = cleaned
		}
		writeJSON(w, status, body)
	}
	if teardownErr != nil {
		answer(http.StatusAccepted, map[string]any{
			"status":           statusTeardownPending,
			"message":          "app deleted, but its containers are not removed yet; teardown retries automatically",
			"error":            teardownErr.Error(),
			"will_not_restore": nonNilStrings(willNotRestore),
			"volumes_kept":     kept,
		})
		return
	}
	if len(kept) > 0 {
		answer(http.StatusOK, dataKeptBody(kept))
		return
	}
	if len(willNotRestore) > 0 || len(cleaned) > 0 {
		answer(http.StatusOK, map[string]any{"status": "deleted", "will_not_restore": nonNilStrings(willNotRestore)})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// dropVolumeBackups removes the schedules of a deleted app: the API cannot clear them once the app is gone.
func (rt *Router) dropVolumeBackups(ctx context.Context, name string) {
	st, ok := rt.serviceVolumeBackupSchedule.(interface {
		DeleteServiceVolumeBackups(ctx context.Context, serviceName string) error
	})
	if !ok {
		return
	}
	if err := st.DeleteServiceVolumeBackups(ctx, name); err != nil {
		rt.logger.Warn("api: delete app: remove volume backup schedules failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}

type softDeleteKey struct{}

// removeDNSKey marks a delete whose caller opted in to removing the platform's DNS records.
type removeDNSKey struct{}

// dnsReportKey carries a *[]removalResult that receives the outcome per DNS record.
type dnsReportKey struct{}

// withSoftDelete carries the undo reservation write into deleteAppGuarded.
func withSoftDelete(ctx context.Context, reserve func(context.Context) error) context.Context {
	return context.WithValue(ctx, softDeleteKey{}, reserve)
}

// appNameLocks serializes a delete's row removal and credential erase with a
// create's secret writes for the same name. Entries are dropped when unused.
var appNameLocks = struct {
	mu sync.Mutex
	m  map[string]*appNameLock
}{m: map[string]*appNameLock{}}

type appNameLock struct {
	mu   sync.Mutex
	refs int
}

func refAppNameLock(name string) *appNameLock {
	appNameLocks.mu.Lock()
	defer appNameLocks.mu.Unlock()
	l := appNameLocks.m[name]
	if l == nil {
		l = &appNameLock{}
		appNameLocks.m[name] = l
	}
	l.refs++
	return l
}

func unrefAppNameLock(name string, l *appNameLock) {
	appNameLocks.mu.Lock()
	defer appNameLocks.mu.Unlock()
	if l.refs--; l.refs == 0 {
		delete(appNameLocks.m, name)
	}
}

// lockAppName blocks until name is free and returns the release func.
func lockAppName(name string) func() {
	l := refAppNameLock(name)
	l.mu.Lock()
	return releaseAppName(name, l)
}

// tryLockAppName is lockAppName for a caller that can come back later.
func tryLockAppName(name string) (release func(), ok bool) {
	l := refAppNameLock(name)
	if !l.mu.TryLock() {
		unrefAppNameLock(name, l)
		return nil, false
	}
	return releaseAppName(name, l), true
}

func releaseAppName(name string, l *appNameLock) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Unlock()
			unrefAppNameLock(name, l)
		})
	}
}

// detachAppForDelete takes the cluster workload and the network opening away under the name lock, once
// an approved replay proved the app is still the one it was filed for. true means the answer was written.
func (rt *Router) detachAppForDelete(w http.ResponseWriter, r *http.Request, name string) bool {
	defer lockAppName(name)()
	if guard := rt.approvedTargetGuard(r.Context()); guard != nil {
		if err := guard(store.DesiredService{Name: name}); err != nil {
			var superseded *deployApprovalDecisionError
			if errors.As(err, &superseded) {
				writeError(w, superseded.status, superseded.reason)
				return true
			}
			rt.internalError(w, "api: delete app: check approved target failed", err, slog.String("name", name))
			return true
		}
	}
	if rt.removeK8sTargetApp(w, r, name) {
		return true
	}
	if err := rt.closeLANOpenForDelete(r.Context(), name); err != nil {
		rt.internalError(w, "api: delete app: close network opening failed", err, slog.String("name", name))
		return true
	}
	return false
}

// deleteApp removes name's desired state, tears its containers down and
// drops its App row if it was the last member. A tombstone is written first
// so a failed teardown (second return) is retried by the reconciler. Callers
// nudge the reconciler afterwards.
func (rt *Router) deleteApp(ctx context.Context, name string) (teardownErr, err error) {
	return rt.deleteAppGuarded(ctx, name, nil)
}

// deleteAppGuarded runs guard on the loaded app under the name lock, so a
// scheduled delete re-checks its preconditions in the same critical section.
func (rt *Router) deleteAppGuarded(ctx context.Context, name string, guard func(store.DesiredService) error) (teardownErr, err error) {
	unlock := lockAppName(name)
	defer unlock()
	existing, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("load app %q: %w", name, err)
	}
	// The single-app delete removes the cluster workload and its target first; no other path may drop such an app.
	if err := rt.clusterDeleteBlock(ctx, name); err != nil {
		return nil, err
	}
	if guard != nil {
		if err := guard(*existing); err != nil {
			return nil, err
		}
	}
	// A released hold is checked before anything that cannot be taken back.
	if err := store.CheckWriteGuard(ctx); err != nil {
		return nil, fmt.Errorf("delete app %q: %w", name, err)
	}
	// Revoked before anything changes: the rows cascade away with the app, so a failed revoke could not be repeated.
	attached, err := rt.attachedModels(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("delete app %q: %w", name, err)
	}
	for _, a := range attached {
		if err := rt.revokeAttachedKey(context.WithoutCancel(ctx), a); err != nil {
			return nil, fmt.Errorf("delete app %q: revoke key of model %q: %w", name, a.ModelName, err)
		}
	}
	// A hard delete clears function data first, so a failure leaves the app in place rather than handing it to the next one.
	soft, _ := ctx.Value(softDeleteKey{}).(func(context.Context) error)
	if soft == nil {
		if err := rt.purgeFunctionData(ctx, name); err != nil {
			return nil, fmt.Errorf("remove function data of %q: %w", name, err)
		}
	}
	// Reserve the name before the row goes: if that fails nothing has changed. A reservation left for an
	// app that stays alive is harmless, the purge skips live names.
	if soft != nil {
		if err := soft(context.WithoutCancel(ctx)); err != nil {
			return nil, fmt.Errorf("reserve %q for undo: %w", name, err)
		}
	}
	finalizer := rt.deleteFinalizer()
	if finalizer != nil {
		if err := finalizer.Begin(ctx, name, existing.NodeID); err != nil {
			return nil, err
		}
	}
	// Copy the secret values aside for undo while the app is still whole, so a failure here changes nothing.
	if soft != nil {
		if err := rt.parkAppSecrets(ctx, name); err != nil {
			return nil, fmt.Errorf("keep secrets of %q for undo: %w", name, err)
		}
	}
	// Read before the row delete: it also drops the app's deploy attempts, and their deploy-url rows with them.
	copies := rt.retainedSiblingRows(ctx, name)
	// Integration rows cascade with the service, so list them first.
	integrationNS := rt.appIntegrationSecretNamespaces(ctx, name)
	// Erase right after the row is gone, under the name lock (held since the
	// load): a same-name create cannot write secrets this cleanup then removes.
	if err := rt.apps.DeleteDesiredService(ctx, name); err != nil {
		if soft != nil {
			_ = rt.dropParkedSecrets(context.WithoutCancel(ctx), name)
		}
		if soft == nil {
			return nil, fmt.Errorf("delete app %q: function data was already removed, repeat the delete to finish: %w", name, err)
		}
		return nil, fmt.Errorf("delete app %q: %w", name, err)
	}
	loadChecks.Drop(name)
	// A second request approved after an undo must not delete the app again.
	rt.closePendingApprovals(ctx, store.DeployApprovalActionDeleteApp, name)
	// Under the name lock, so a same-name create cannot lose its own rules.
	rt.removeAppFirewallRules(context.WithoutCancel(ctx), name, copies)
	rt.removeAppFunctionRoutes(context.WithoutCancel(ctx), name, existing.Domains)
	rt.markBranchDeploysRemoving(ctx, name)
	// Previews are disposable, so a soft delete removes them too and undo does not bring them back.
	previews := rt.markPRPreviewsRemoving(ctx, name)
	for _, a := range attached {
		rt.deleteAttachedSecret(context.WithoutCancel(ctx), a)
	}
	// A deleted app must not keep deploy_failed firing.
	if f, ok := rt.deployNotifier.(interface{ ForgetApp(app string) }); ok {
		f.ForgetApp(name)
	}
	credErr := rt.removeAppCredentials(ctx, name, integrationNS)
	if soft == nil && rt.secrets != nil {
		if err := rt.secrets.DeleteAll(ctx, store.TraceIngestSecretsKey(name)); err != nil {
			rt.logger.Warn("api: delete app: remove trace ingest token failed", slog.String("error", err.Error()), slog.String("name", name))
		}
		if err := rt.secrets.DeleteAll(ctx, store.ErrorIngestSecretsKey(name)); err != nil {
			rt.logger.Warn("api: delete app: remove error ingest key failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	// Cached keys must not authenticate ingest for a later app of this name.
	rt.traceKeys.drop(name)
	rt.errTrack.keys.drop(name)
	if soft == nil {
		// Under the name lock, so the next app of this name starts unmuted. A soft delete keeps them for undo.
		rt.forgetAppMutes(ctx, time.Now(), name)
		rt.forgetDeployChecks(name)
		rt.dropAppSourceMaps(ctx, name)
	}
	if vdb, ok := rt.vitalsDB(); ok {
		if err := rt.vitalsRuntime().dropApp(ctx, vdb, name); err != nil {
			rt.logger.Warn("api: delete app: drop buffered vitals failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	unlock()
	rt.dropMailCertSecret(ctx, *existing)
	if err := rt.removeStaticSite(ctx, name); err != nil {
		rt.logger.Warn("api: delete app: remove static site failed", slog.String("error", err.Error()), slog.String("name", name))
	}
	if ds, ok := rt.ingressSettings.(dnsProviderStore); ok {
		if err := ds.SetAppDNSProvider(ctx, name, store.DNSProviderChoice{}); err != nil {
			rt.logger.Warn("api: delete app: clear dns provider override failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	// Opt-in only: a hard delete releases the names for good, a soft delete keeps records for undo.
	if optIn, _ := ctx.Value(removeDNSKey{}).(bool); optIn && soft == nil {
		results := rt.removeDeletedAppDNS(ctx, name, existing.Domains)
		if report, ok := ctx.Value(dnsReportKey{}).(*[]removalResult); ok {
			*report = append(*report, results...)
		}
	}
	// Nudge before the slow teardown so the ingress route drops right away.
	rt.nudgeReconciler()
	rt.removeRetainedSiblings(ctx, name, copies)
	rt.removeAppCandidate(ctx, name)
	rt.teardownRemovedBranchDeploys(ctx, name)
	rt.teardownRemovedPRPreviews(ctx, previews)
	if finalizer != nil {
		tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rt.deleteTeardownTimeout())
		teardownErr = finalizer.Finalize(tctx, name, existing.NodeID)
		cancel()
		if teardownErr != nil {
			rt.logger.Error("api: delete app: teardown pending", slog.String("error", teardownErr.Error()), slog.String("name", name))
		}
	}
	rt.removeAppArtifactsUnlessReused(ctx, name, existing.NodeID)
	rt.removeAppCacheVolumes(ctx, name)
	// Schedules go with the app; run history and stored objects stay, like volume backup history.
	if cd, ok := rt.composeDBBackups.(interface {
		DeleteComposeServiceBackupsForApp(ctx context.Context, app string) error
	}); ok {
		if err := cd.DeleteComposeServiceBackupsForApp(ctx, name); err != nil {
			rt.logger.Warn("api: delete app: remove compose backup schedules failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	if rt.canaries != nil && !store.IsCanaryService(name) {
		unlock := lockCanary(name)
		rt.abortCanaryBuild(name)
		unlock()
		if _, ok, err := rt.canaries.GetCanaryRelease(ctx, name); err == nil && ok {
			if err := rt.removeCanary(ctx, name); err != nil {
				rt.logger.Warn("api: delete app: remove canary failed", slog.String("error", err.Error()), slog.String("name", name))
			}
		}
	}
	if rt.preview != nil {
		if err := rt.preview.DeleteApp(ctx, name); err != nil {
			rt.logger.Warn("api: delete app: remove previews failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	if rt.supplyChain != nil {
		if err := rt.supplyChain.DeleteApp(ctx, name); err != nil {
			rt.logger.Warn("api: delete app: remove supply chain data failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	if rt.secretScan != nil {
		if err := rt.secretScan.DeleteApp(ctx, name); err != nil {
			rt.logger.Warn("api: delete app: remove secret scan data failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	if rt.ciTrusts != nil {
		if err := rt.ciTrusts.DeleteCIOIDCTrustsForApp(ctx, name); err != nil {
			rt.logger.Warn("api: delete app: remove ci trusts failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	if rt.buildHooks != nil {
		if err := rt.buildHooks.DeleteBuildHooksForService(ctx, name); err != nil {
			rt.logger.Warn("api: delete app: remove build hooks failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	if rt.imageAutoUpdates != nil {
		if err := rt.imageAutoUpdates.DeleteImageAutoUpdatesForApp(ctx, name); err != nil {
			rt.logger.Warn("api: delete app: remove image auto update failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	rt.forgetBaseImages(ctx, name)
	rt.forgetAppImageKeep(ctx, name)
	rt.forgetAppChatGrants(ctx, name)
	rt.forgetAppFollows(ctx, name)
	if existing.AppID != "" {
		// Name lock covers the window where a same-name create has saved its row but not yet linked it.
		unlockSweep := lockAppName(name)
		// The row is already gone: an unreadable group keeps its leftovers.
		groupName, gerr := rt.appGroupName(ctx, existing.AppID)
		if gerr != nil {
			rt.logger.Warn("api: delete app: load app group failed", slog.String("error", gerr.Error()), slog.String("app_id", existing.AppID))
		}
		if groupName == name || isWholeAppDelete(ctx) {
			rt.removeSitesOfEmptyApp(ctx, existing.AppID)
		}
		orphaned := rt.deleteAppIfOrphaned(ctx, existing.AppID)
		// The branch deploys of a multi-service app are kept under the app's name, not a service's.
		groupGone := orphaned && groupName != "" && groupName != name
		var groupPreviews []store.PreviewEnvironment
		if groupGone {
			rt.markBranchDeploysRemoving(ctx, groupName)
			groupPreviews = rt.markPRPreviewsRemoving(ctx, groupName)
		}
		// A static site can keep the group alive, but with no service left its push token must stop working.
		if groupName != "" && groupName != name && (orphaned || rt.appGroupEmpty(ctx, existing.AppID)) {
			rt.removeGroupPushRemote(ctx, existing.AppID)
			rt.removeGroupUploads(ctx, groupName)
		}
		unlockSweep()
		if groupGone {
			rt.teardownRemovedBranchDeploys(ctx, groupName)
			rt.teardownRemovedPRPreviews(ctx, groupPreviews)
		}
		if orphaned {
			// Compose schedules are keyed by app id; a recreated app of the same name must not inherit them.
			rt.deleteComposeBackupsFor(ctx, existing.AppID)
			if err := rt.dropComposeVariables(context.WithoutCancel(ctx), existing.AppID); err != nil {
				credErr = errors.Join(credErr, err)
			}
		}
		if orphaned && finalizer != nil && teardownErr == nil {
			nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rt.deleteTeardownTimeout())
			if err := finalizer.RemoveAppNetwork(nctx, existing.AppID, existing.NodeID); err != nil {
				rt.logger.Warn("api: delete app: remove app network failed, GC will retry", slog.String("error", err.Error()), slog.String("app_id", existing.AppID))
			}
			cancel()
		}
	}
	// A failed secrets erase is reported like a pending teardown; the name is wiped again before reuse.
	if teardownErr == nil && credErr != nil {
		teardownErr = fmt.Errorf("erase stored secrets of %q: %w", name, credErr)
	}
	return teardownErr, nil
}

// removePurgedAppNetwork retries the network removal a delete may have missed. A group that still
// has services, or cannot be read, keeps its network.
func (rt *Router) removePurgedAppNetwork(ctx context.Context, snapshot string) {
	var svc store.DesiredService
	finalizer := rt.deleteFinalizer()
	if finalizer == nil || rt.appGroups == nil || json.Unmarshal([]byte(snapshot), &svc) != nil ||
		svc.AppID == "" || !rt.appGroupEmpty(ctx, svc.AppID) {
		return
	}
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rt.deleteTeardownTimeout())
	defer cancel()
	if err := finalizer.RemoveAppNetwork(nctx, svc.AppID, svc.NodeID); err != nil {
		rt.logger.Warn("api: purge: remove app network failed, GC will retry", slog.String("error", err.Error()), slog.String("app_id", svc.AppID))
	}
}

// removeAppCredentials erases the app's stored secrets, git source with its
// deploy token and webhook secret, and other access grants, so a later app
// of the same name inherits none of them. A failed secrets erase is returned.
// extraNamespaces are secrets namespaces the caller collected earlier.
func (rt *Router) removeAppCredentials(ctx context.Context, name string, extraNamespaces []string) error {
	namespaces := append([]string(nil), extraNamespaces...)
	if g, ok := rt.apps.(interface {
		DeleteAppAccessGrants(ctx context.Context, name string) ([]string, error)
	}); ok {
		ns, err := g.DeleteAppAccessGrants(ctx, name)
		if err != nil {
			rt.logger.Warn("api: delete app: remove access grants failed", slog.String("error", err.Error()), slog.String("name", name))
		}
		namespaces = append(namespaces, ns...)
	}
	if rt.gitSources != nil {
		if err := rt.gitSources.DeleteGitSource(ctx, name); err != nil && !errors.Is(err, store.ErrGitSourceNotFound) {
			rt.logger.Warn("api: delete app: remove git source failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
	if rt.secrets == nil {
		return nil
	}
	namespaces = append(namespaces, name, store.LogDrainSecretService(name))
	var failed error
	for _, ns := range namespaces {
		if err := rt.secrets.DeleteAll(ctx, ns); err != nil {
			rt.logger.Warn("api: delete app: remove secrets failed", slog.String("error", err.Error()), slog.String("name", name))
			failed = errors.Join(failed, err)
		}
	}
	rt.eraseGitSourceSecrets(ctx, name)
	rt.dropRotationPolicies(ctx, name)
	return failed
}

// dropRotationPolicies removes the app's rotation policies, which are keyed by
// name only, so a later app of the same name does not get its secrets rotated.
func (rt *Router) dropRotationPolicies(ctx context.Context, name string) {
	st := rt.rotation.Load()
	if st == nil || st.store == nil {
		return
	}
	policies, err := st.store.ListSecretRotationPolicies(ctx, name)
	if err != nil {
		rt.logger.Warn("api: delete app: list rotation policies failed", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	for _, p := range policies {
		if _, err := st.store.DeleteSecretRotationPolicy(ctx, name, p.EnvKey); err != nil {
			rt.logger.Warn("api: delete app: remove rotation policy failed", slog.String("error", err.Error()), slog.String("name", name))
		}
	}
}

// namespaceCopier is the secrets manager's copy between namespaces.
type namespaceCopier interface {
	CopyNamespace(ctx context.Context, from, to string) error
}

// parkAppSecrets keeps a re-encrypted copy of the app's secret values under its
// deletion namespace. Nothing reads that namespace but the restore and the purge.
func (rt *Router) parkAppSecrets(ctx context.Context, name string) error {
	c, ok := rt.secrets.(namespaceCopier)
	if !ok {
		return nil
	}
	ns := store.DeletedAppSecretsKey(name)
	if err := rt.secrets.DeleteAll(ctx, ns); err != nil {
		return err
	}
	return c.CopyNamespace(ctx, name, ns)
}

// dropParkedSecrets erases the values parked for an undo.
func (rt *Router) dropParkedSecrets(ctx context.Context, name string) error {
	if rt.secrets == nil {
		return nil
	}
	return rt.secrets.DeleteAll(ctx, store.DeletedAppSecretsKey(name))
}

// restoreParkedSecrets puts the parked values back under the app's own namespace; the parked copy stays until the restore completes.
func (rt *Router) restoreParkedSecrets(ctx context.Context, name string) error {
	c, ok := rt.secrets.(namespaceCopier)
	if !ok {
		return nil
	}
	if err := secrets.AppNamespace(name); err != nil {
		return err
	}
	if err := rt.secrets.DeleteAll(ctx, name); err != nil {
		return err
	}
	return c.CopyNamespace(ctx, store.DeletedAppSecretsKey(name), name)
}

// eraseGitSourceSecrets drops a git source's deploy token and webhook
// secret. Failures are logged only.
func (rt *Router) eraseGitSourceSecrets(ctx context.Context, name string) {
	if rt.secrets == nil {
		return
	}
	if err := rt.secrets.DeleteAll(ctx, store.GitSourceSecretsKey(name)); err != nil {
		rt.logger.Warn("api: remove git source secrets failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}

// appIntegrationSecretNamespaces lists the secrets namespaces of name's
// attached integrations, empty when none or on a read failure.
func (rt *Router) appIntegrationSecretNamespaces(ctx context.Context, name string) []string {
	if rt.appIntegrations == nil {
		return nil
	}
	rows, err := rt.appIntegrations.ListAppIntegrationsForService(ctx, name)
	if err != nil {
		rt.logger.Warn("api: delete app: list integrations failed", slog.String("error", err.Error()), slog.String("name", name))
		return nil
	}
	out := make([]string, 0, len(rows))
	for _, ai := range rows {
		out = append(out, store.AppIntegrationSecretsKey(ai.ServiceName, ai.IntegrationKey))
	}
	return out
}

// deleteFinalizer is nil when no runtime resolver or tombstone-capable
// store is configured.
func (rt *Router) deleteFinalizer() *application.DeleteFinalizer {
	if rt.execRuntime == nil {
		return nil
	}
	ts, ok := rt.apps.(application.TeardownStore)
	if !ok {
		return nil
	}
	return application.NewDeleteFinalizer(ts, application.RuntimeResolver(rt.execRuntime), rt.logger, rt.teardownOpts...)
}

func (rt *Router) deleteTeardownTimeout() time.Duration {
	if rt.deleteTimeout > 0 {
		return rt.deleteTimeout
	}
	return defaultDeleteTeardownTimeout
}

// defaultDeleteTeardownTimeout bounds how long DELETE waits for containers to stop.
const defaultDeleteTeardownTimeout = 45 * time.Second

// teardownServiceContainers removes name's containers on nodeID after its
// desired state was deleted or moved off that node. A tombstone makes a failed
// teardown retry on every reconcile pass instead of being lost, and the slow
// stop runs in the background so the caller's response does not wait on it.
func (rt *Router) teardownServiceContainers(name, nodeID string) {
	finalizer := rt.deleteFinalizer()
	if finalizer == nil {
		return
	}
	if err := finalizer.Begin(context.Background(), name, nodeID); err != nil {
		rt.logger.Error("api: teardown containers: record tombstone failed", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	go func() { //nolint:gosec // deliberately outlives the request, same as sendInviteEmail's own background send
		ctx, cancel := context.WithTimeout(context.Background(), rt.deleteTeardownTimeout())
		defer cancel()
		if err := finalizer.Finalize(ctx, name, nodeID); err != nil {
			rt.logger.Error("api: teardown containers pending, will retry", slog.String("error", err.Error()), slog.String("name", name), slog.String("node_id", nodeID))
		}
	}()
}

// removePrunedService stops a dropped compose service, then removes its image holders, rollback pins and images.
// It runs in the background: the caller still holds the name lock and must not wait for a slow stop.
func (rt *Router) removePrunedService(svc store.DesiredService) {
	name, nodeID := svc.Name, svc.NodeID
	rt.removeAppFirewallRules(context.Background(), name, nil)
	rt.removeAppFunctionRoutes(context.Background(), name, svc.Domains)
	finalizer := rt.deleteFinalizer()
	if finalizer != nil {
		if err := finalizer.Begin(context.Background(), name, nodeID); err != nil {
			rt.logger.Error("api: teardown containers: record tombstone failed", slog.String("error", err.Error()), slog.String("name", name))
			return
		}
	}
	go func() { //nolint:gosec // deliberately outlives the request, same as teardownServiceContainers
		if finalizer != nil {
			ctx, cancel := context.WithTimeout(context.Background(), rt.deleteTeardownTimeout())
			err := finalizer.Finalize(ctx, name, nodeID)
			cancel()
			if err != nil {
				rt.logger.Error("api: teardown containers pending, will retry", slog.String("error", err.Error()), slog.String("name", name), slog.String("node_id", nodeID))
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), rt.deleteTeardownTimeout())
		defer cancel()
		rt.removeAppArtifactsUnlessReused(ctx, name, nodeID)
	}()
}

func (rt *Router) deleteComposeBackupsFor(ctx context.Context, app string) {
	cd, ok := rt.composeDBBackups.(interface {
		DeleteComposeServiceBackupsForApp(ctx context.Context, app string) error
	})
	if !ok {
		return
	}
	if err := cd.DeleteComposeServiceBackupsForApp(ctx, app); err != nil {
		rt.logger.Warn("api: delete app: remove compose backup schedules failed", slog.String("error", err.Error()), slog.String("app_id", app))
	}
}

// appGroupName is "" for a group that does not exist; a failed read is an error, never "".
func (rt *Router) appGroupName(ctx context.Context, appID string) (string, error) {
	g, ok := rt.appGroups.(interface {
		GetApp(ctx context.Context, id string) (store.App, error)
	})
	if !ok {
		return "", nil
	}
	app, err := g.GetApp(ctx, appID)
	if errors.Is(err, store.ErrAppNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("load app group %q: %w", appID, err)
	}
	return app.Name, nil
}

// appGroupEmpty reports whether appID has no member services left. An unreadable list counts as not empty.
func (rt *Router) appGroupEmpty(ctx context.Context, appID string) bool {
	members, err := rt.appGroups.ListServicesByApp(ctx, appID)
	if err != nil {
		rt.logger.Warn("api: delete app: list app members failed", slog.String("error", err.Error()), slog.String("app_id", appID))
		return false
	}
	return len(members) == 0
}

// removeGroupPushRemote revokes the push token of a compose app and drops its stored repo, both kept under its app id.
func (rt *Router) removeGroupPushRemote(ctx context.Context, appID string) {
	if rt.gitPushStore != nil {
		if err := rt.gitPushStore.DeleteGitPushRemote(context.WithoutCancel(ctx), appID); err != nil {
			rt.logger.Error("api: delete app: remove git push remote failed", slog.String("error", err.Error()), slog.String("app_id", appID))
		}
	}
	rt.removeAppPushMirror(appID)
}

// removeGroupUploads deletes the folders sent for previews of a multi-service or compose app, which are
// kept under its name. A service of that name owns them instead and removes them with itself.
func (rt *Router) removeGroupUploads(ctx context.Context, name string) {
	st := rt.uploadStore()
	if st == nil {
		return
	}
	if _, err := rt.apps.GetDesiredService(ctx, name); !errors.Is(err, store.ErrServiceNotFound) {
		return
	}
	if err := st.RemoveApp(name); err != nil {
		rt.logger.Warn("api: delete app: remove uploads failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}

// deleteAppIfOrphaned deletes the store.App row identified by appID once
// it has no remaining member services. Best-effort and logged, not
// surfaced as handleDeleteApp's own error: the service delete above
// already succeeded, and a stale App row (or, worst case, a network
// NetworkCleanupController doesn't yet know to remove) is a lesser,
// self-healing problem, not one that should make an otherwise-successful
// delete request fail.
func (rt *Router) deleteAppIfOrphaned(ctx context.Context, appID string) bool {
	deleted, err := rt.appGroups.DeleteAppIfOrphaned(ctx, appID)
	if err != nil {
		rt.logger.Error("api: delete app: delete orphaned app row failed", slog.String("error", err.Error()), slog.String("app_id", appID))
		return false
	}
	return deleted
}

// reservedSecretNamespace reports names the control plane seals its own settings under; an app with
// one would share that secret namespace.
func reservedSecretNamespace(name string) bool {
	return spec.IsReservedName(name)
}

// removeDeletedAppDNS deletes only the tracked records the platform created for
// domains and reports each one; a provider failure never fails the delete.
func (rt *Router) removeDeletedAppDNS(ctx context.Context, name string, domains []string) (out []removalResult) {
	ctx = context.WithoutCancel(ctx)
	for _, d := range domains {
		list, err := rt.removeManagedDNSChecked(ctx, nil, name, d)
		if err != nil {
			rt.logger.Warn("api: delete app: remove dns records failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("domain", d))
		}
		out = append(out, dnsRemovalResults(name, d, list, err)...)
	}
	return out
}

// removeAppCacheVolumes drops the app's pipeline cache volumes; a failure only
// leaves them for the cache cap to evict.
func (rt *Router) removeAppCacheVolumes(ctx context.Context, name string) {
	rm, ok := rt.pipelineCacheVolumes.(interface {
		RemoveAppCacheVolumes(ctx context.Context, app string) (int, error)
	})
	if !ok {
		return
	}
	if _, err := rm.RemoveAppCacheVolumes(context.WithoutCancel(ctx), name); err != nil && !errors.Is(err, pipeline.ErrCacheVolumesUnsupported) {
		rt.logger.Warn("api: delete app: remove pipeline cache volumes failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}
