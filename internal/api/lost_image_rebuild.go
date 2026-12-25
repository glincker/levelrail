package api

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const lostImageRedeploy = "Redeploy the app to build it again"

// rebuildableSources replay through deployFromGitSource with the stored git
// source, so a rebuild checks out exactly the commit the attempt built.
var rebuildableSources = map[string]bool{
	store.DeployAttemptSourceWebhook:  true,
	store.DeployAttemptSourcePoll:     true,
	store.DeployAttemptSourceSchedule: true,
}

// pendingDeployStatuses are attempts that will still change the app, so a rebuild would race them.
var pendingDeployStatuses = map[string]bool{
	store.DeployAttemptStatusQueued:           true,
	store.DeployAttemptStatusRunning:          true,
	store.DeployAttemptStatusHeld:             true,
	store.DeployAttemptStatusAwaitingApproval: true,
	store.DeployAttemptStatusPending:          true,
}

// BuiltImageLost implements application.LostImageHandler. "Built here" is
// proven only by a stored attempt whose build produced exactly this ref and
// local image ID; at most one automatic rebuild is ever queued per ref.
func (rt *Router) BuiltImageLost(ctx context.Context, desired store.DesiredService) application.LostImageVerdict {
	// ref: 31f74e9a918b
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, desired.Name)
	if err != nil {
		rt.logger.Warn("api: lost image: list deploy attempts failed", slog.String("name", desired.Name), slog.String("error", err.Error()))
		return application.LostImageVerdict{}
	}
	built, ok := builtAttemptFor(attempts, desired)
	if !ok {
		return application.LostImageVerdict{}
	}
	return application.LostImageVerdict{BuiltHere: true, Next: rt.rebuildLostImage(ctx, desired, built, attempts)}
}

// builtAttemptFor finds the newest build that produced desired's exact ref and
// local image ID. A registry build has no local ID, so it never matches.
func builtAttemptFor(attempts []store.DeployAttempt, desired store.DesiredService) (store.DeployAttempt, bool) {
	var out store.DeployAttempt
	found := false
	for _, a := range attempts {
		if a.Image != desired.Image || a.DigestReason != store.DigestReasonLocalBuild || a.ImageDigest == "" || a.ImageDigest != desired.ImageID {
			continue
		}
		if !found || a.StartedAt.After(out.StartedAt) {
			out, found = a, true
		}
	}
	return out, found
}

// rebuildLostImage queues the one rebuild when it is safe and returns the sentence the condition shows.
// gitEnqueueMu orders it with webhook and poller enqueues, as in enqueuePolledHead.
func (rt *Router) rebuildLostImage(ctx context.Context, desired store.DesiredService, built store.DeployAttempt, attempts []store.DeployAttempt) string {
	rt.gitEnqueueMu.Lock()
	defer rt.gitEnqueueMu.Unlock()
	events := rt.appEvents()
	if events == nil {
		return lostImageRedeploy
	}
	claimed, err := rebuildClaimed(ctx, events, desired.Name, desired.Image)
	if err != nil {
		rt.logger.Warn("api: lost image: list app events failed", slog.String("name", desired.Name), slog.String("error", err.Error()))
		return lostImageRedeploy
	}
	if claimed {
		return claimedNote(attempts, built.ID)
	}
	why, cursor := rt.rebuildRefusal(ctx, desired, built, attempts)
	if why != "" {
		rt.noteLostImage(ctx, desired, why)
		return why
	}
	short := webhookShortSHA(built.CommitSHA)
	// An unreadable freeze must not burn the one-time claim, so the rebuild is retried later.
	if rt.emergencyLockedNow(ctx) {
		return "Deploys are locked by an emergency lock, the rebuild is retried after it is lifted"
	}
	if _, _, err := rt.freezeCheck(ctx, desired.Name); err != nil {
		rt.logger.Warn("api: lost image: freeze check failed", slog.String("name", desired.Name), slog.String("error", err.Error()))
		return "The freeze could not be checked, the rebuild is retried later"
	}
	if why := rt.claimLostImageRebuild(ctx, events, desired, built, short); why != "" {
		rt.noteLostImage(ctx, desired, why)
		return why
	}
	return rt.enqueueLostImageRebuild(ctx, desired, built, cursor, short)
}

// claimedNote words a stored claim from the attempts, since a crash can leave a claim with no rebuild row.
func claimedNote(attempts []store.DeployAttempt, builtID string) string {
	if a, ok := pendingAttempt(attempts); ok {
		return "A rebuild or newer deploy is in progress (deploy " + a.ID + ")"
	}
	for _, a := range attempts {
		if a.RerunOf == builtID {
			return "It was already rebuilt once automatically (deploy " + a.ID + "). " + lostImageRedeploy
		}
	}
	return "An automatic rebuild was started but never queued. " + lostImageRedeploy
}

func rebuildClaimed(ctx context.Context, events appEventStore, name, image string) (bool, error) {
	list, err := events.ListAppEvents(ctx, name, nil, time.Time{}, []string{store.AppEventImageRebuild}, 0)
	if err != nil {
		return false, err
	}
	// Newest first, so a release marker newer than the claim frees it.
	for _, e := range list {
		if slices.Contains(e.Keys, image) {
			return !slices.Contains(e.Keys, lostImageReleasedKey), nil
		}
	}
	return false, nil
}

// lostImageReleasedKey marks an event that frees a claim; events have no delete, so a newer one supersedes it.
const lostImageReleasedKey = "claim-released"

func (rt *Router) releaseLostImageClaim(ctx context.Context, name, image, why string) {
	events := rt.appEvents()
	if events == nil {
		return
	}
	if err := events.AddAppEvent(ctx, store.AppEvent{
		AppName: name, Kind: store.AppEventImageRebuild, Actor: appEventActorSystem, Keys: []string{image, lostImageReleasedKey},
		Title: "Rebuild claim released, " + why,
	}); err != nil {
		rt.logger.Warn("api: lost image: release rebuild claim failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

func pendingAttempt(attempts []store.DeployAttempt) (store.DeployAttempt, bool) {
	for _, a := range attempts {
		if pendingDeployStatuses[a.Status] {
			return a, true
		}
	}
	return store.DeployAttempt{}, false
}

// rebuildRefusal says why no automatic rebuild runs, or "" plus the deploy cursor when one may.
func (rt *Router) rebuildRefusal(ctx context.Context, desired store.DesiredService, built store.DeployAttempt, attempts []store.DeployAttempt) (string, store.DeployCursor) {
	none := store.DeployCursor{}
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyDeploysRebuildLostImages) {
		return "Automatic rebuild is off (setting " + runtimesettings.KeyDeploysRebuildLostImages + "). " + lostImageRedeploy, none
	}
	if rt.emergencyLockedNow(ctx) {
		return "Deploys are locked by an emergency lock. " + lostImageRedeploy + " after it is lifted", none
	}
	if built.Source == store.DeployAttemptSourceUpload {
		return "It was built from an uploaded directory, which cannot be rebuilt automatically. " + lostImageRedeploy, none
	}
	if !rebuildableSources[built.Source] {
		return "It came from a " + built.Source + " deploy, which is not rebuilt automatically. " + lostImageRedeploy, none
	}
	if built.CommitSHA == "" || !strings.HasSuffix(built.Image, ":"+built.CommitSHA) {
		return "The commit it was built from is not recorded. " + lostImageRedeploy, none
	}
	if a, ok := pendingAttempt(attempts); ok {
		return "A newer deploy is pending (deploy " + a.ID + ") and replaces this image", none
	}
	if rt.builder == nil || rt.deploySafety == nil || rt.gitSources == nil {
		return "Builds are not configured on this control plane. " + lostImageRedeploy, none
	}
	gs, err := rt.gitSources.GetGitSource(ctx, desired.Name)
	if err != nil || gs == nil || gs.ComposePath != "" || len(gs.Services) > 0 {
		return "The app has no single git source to rebuild from. " + lostImageRedeploy, none
	}
	if effectiveGitSourceTriggerMode(gs.TriggerMode) == spec.TriggerModeManual {
		return "Automatic deploys are off for this app's git source. " + lostImageRedeploy, none
	}
	cur, ok := rt.deploySafety.(interface {
		GetDeployCursor(ctx context.Context, serviceName string) (store.DeployCursor, error)
	})
	if !ok {
		return "The app's deploy order cannot be read. " + lostImageRedeploy, none
	}
	cursor, err := cur.GetDeployCursor(ctx, desired.Name)
	if err != nil {
		rt.logger.Warn("api: lost image: read deploy cursor failed", slog.String("name", desired.Name), slog.String("error", err.Error()))
		return "The app's deploy order cannot be read. " + lostImageRedeploy, none
	}
	// A rollback or manual deploy moved the app off the commit the git history last applied.
	if cursor.CommitSHA != "" && cursor.CommitSHA != built.CommitSHA {
		return "The app was last deployed from another commit than this image, so it is not rebuilt automatically. " + lostImageRedeploy, none
	}
	return "", cursor
}

// newerDeployStarting rechecks under buildStartMu, which also covers a push still fetching with no attempt row yet.
func (rt *Router) newerDeployStarting(ctx context.Context, name string) bool {
	return rt.deployStartingWith(ctx, name, func(status string) bool { return pendingDeployStatuses[status] })
}

// deployUnderWay skips held and unapproved deploys, which may never start. Caller holds buildStartMu.
func (rt *Router) deployUnderWay(ctx context.Context, name string) bool {
	return rt.deployStartingWith(ctx, name, func(status string) bool {
		return pendingDeployStatuses[status] && status != store.DeployAttemptStatusHeld && status != store.DeployAttemptStatusAwaitingApproval
	})
}

func (rt *Router) deployStartingWith(ctx context.Context, name string, counts func(status string) bool) bool {
	if rt.startingDeploys[name] > 0 {
		return true
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil {
		return true
	}
	return slices.ContainsFunc(attempts, func(a store.DeployAttempt) bool { return counts(a.Status) })
}

// claimLostImageRebuild stores the claim before anything is queued, so a failure or restart never yields a second rebuild.
func (rt *Router) claimLostImageRebuild(ctx context.Context, events appEventStore, desired store.DesiredService, built store.DeployAttempt, short string) string {
	rt.buildStartMu.Lock()
	defer rt.buildStartMu.Unlock()
	if rt.newerDeployStarting(ctx, desired.Name) {
		return "A newer deploy is starting and replaces this image"
	}
	if err := events.AddAppEvent(ctx, store.AppEvent{
		AppName: desired.Name, Kind: store.AppEventImageRebuild, Actor: appEventActorSystem, Keys: []string{desired.Image},
		Title:  "Built image removed from the server, rebuilding commit " + short,
		Detail: "The image " + desired.Image + " from deploy " + built.ID + " was no longer on the server before its container started, so the same commit is rebuilt once through the deploy queue.",
	}); err != nil {
		rt.logger.Warn("api: lost image: record rebuild claim failed", slog.String("name", desired.Name), slog.String("error", err.Error()))
		return "The rebuild could not be recorded. " + lostImageRedeploy
	}
	return ""
}

// enqueueLostImageRebuild takes the poller's path: freeze and approval holds
// first, then the deploy queue, whose replay applies the env contract,
// publish locks and ordering. It never supersedes another queued deploy.
func (rt *Router) enqueueLostImageRebuild(ctx context.Context, desired store.DesiredService, built store.DeployAttempt, cursor store.DeployCursor, short string) string {
	ctx = withRerunOf(context.WithoutCancel(ctx), built.ID)
	hr := deploy.HeldRequest{
		Kind: deploy.HeldKindGit, CheckoutRef: built.CommitSHA, CommitLabel: built.CommitSHA, CommitSHA: built.CommitSHA,
		Branch: built.Branch, Before: cursor.Before, CommitAt: cursor.CommitAt, LostImage: true,
	}
	if held, msg := rt.holdIfFrozen(ctx, desired.Name, hr, built.Image, lostImageRebuildOrigin(built.Source)); held {
		// An unreadable freeze must not burn the claim, so a later pass retries.
		if holdCheckFailed(msg) {
			rt.releaseLostImageClaim(ctx, desired.Name, desired.Image, "the deploy freeze could not be checked")
		}
		return "A rebuild of commit " + short + " is " + strings.TrimSpace(msg)
	}
	if handled, _, msg := rt.holdIfProtected(ctx, desired.Name, hr, built.Image, built.Source, SystemApprovalActor); handled {
		return "A rebuild of commit " + short + " is " + strings.TrimSpace(msg)
	}
	rt.buildStartMu.Lock()
	if rt.newerDeployStarting(ctx, desired.Name) {
		rt.buildStartMu.Unlock()
		return "A newer deploy started first and replaces this image"
	}
	id, err := rt.saveQueuedDeploy(ctx, desired, built.Source, built.Image, hr)
	rt.buildStartMu.Unlock()
	if err != nil {
		rt.logger.Warn("api: lost image: queue rebuild failed", slog.String("name", desired.Name), slog.String("error", err.Error()))
		return "The rebuild could not be queued. " + lostImageRedeploy
	}
	rt.logger.Info("api: lost image: rebuild queued", slog.String("name", desired.Name), slog.String("image", built.Image), slog.String("attempt_id", id))
	rt.kickDeployQueue(ctx)
	return "A rebuild of commit " + short + " was queued as deploy " + id
}

// noteLostImage records one timeline event per image and process, since the reconciler asks every pass.
func (rt *Router) noteLostImage(ctx context.Context, desired store.DesiredService, why string) {
	if _, seen := rt.lostImageNoted.LoadOrStore(desired.Name+"\x00"+desired.Image, true); seen {
		return
	}
	events := rt.appEvents()
	if events == nil {
		return
	}
	if err := events.AddAppEvent(ctx, store.AppEvent{
		AppName: desired.Name, Kind: store.AppEventImageLost, Actor: appEventActorSystem,
		Title:  "Built image removed from the server, not rebuilt",
		Detail: "The image " + desired.Image + " was no longer on the server before its container started. " + why + ".",
	}); err != nil {
		rt.logger.Warn("api: lost image: record event failed", slog.String("name", desired.Name), slog.String("error", err.Error()))
	}
}

// lostImageRebuildOrigin is the system origin of a rebuild, so a person's original deploy does not make it look person-started.
func lostImageRebuildOrigin(source string) string {
	if isSystemDeployOrigin(source) {
		return source
	}
	return store.DeployAttemptSourcePoll
}

// lostImageRebuildKey marks the replay of a lost image rebuild.
type lostImageRebuildKey struct{}

// releaseRefusedRebuild frees the one-time claim of a rebuild a protected sibling stopped, so it can run later.
func (rt *Router) releaseRefusedRebuild(ctx context.Context, name string) {
	if marked, _ := ctx.Value(lostImageRebuildKey{}).(bool); !marked {
		return
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		rt.logger.Warn("api: lost image: release rebuild claim failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	rt.releaseLostImageClaim(ctx, name, svc.Image, "a service deployed with this app is protected")
}
