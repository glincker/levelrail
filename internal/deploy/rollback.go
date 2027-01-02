package deploy

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploytrace"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// ImageDeployStore is the narrow store surface an image deploy trigger
// needs. *store.DB satisfies this structurally.
type ImageDeployStore interface {
	SaveDesiredService(ctx context.Context, svc store.DesiredService) error
	SaveDeployAttempt(ctx context.Context, a store.DeployAttempt) error
	FinishDeployAttempt(ctx context.Context, id, status string, finishedAt time.Time, errMsg string) error
}

// Sequencer hands out per-service trigger order.
type Sequencer interface {
	NextDeploySequence(ctx context.Context, serviceName string) (int64, error)
}

// ReconcileNudger wakes the reconcile loop after a desired-state write.
type ReconcileNudger interface {
	Nudge()
}

// ImageTrigger points a service at an image with no build step: manual
// redeploys and rollbacks, pipeline deploy steps and crashloop rollback.
// Every optional field degrades to the pre-digest behavior when nil.
type ImageTrigger struct {
	Store    ImageDeployStore
	Nudger   ReconcileNudger
	Resolver docker.ImageResolver
	// Ordered and Sequencer together enable the stale-deploy guard.
	Ordered   OrderedStore
	Sequencer Sequencer
	Logger    *slog.Logger
	Source    string
	// RequireFresh fails instead of deploying a cached image (deploy --pull).
	RequireFresh bool
	// Automatic subjects the deploy to the stale guard; manual ones are exempt.
	Automatic bool
	// Auth is a fixed registry login, only for a caller that already knows it fits the image.
	Auth *docker.RegistryAuth
	// AuthSource and CredentialID resolve the login for each image resolved, and win over Auth.
	AuthSource   RegistryAuthSource
	CredentialID string
	// Reason is recorded on the attempt, e.g. a freeze override.
	Reason string
	// RerunOf links the recorded attempt to the one it retries.
	RerunOf string
	// Signature overrides the process default gate that checks the resolved image before it is saved.
	Signature ImageSignatureHook
	// Policy overrides the process default gate that judges the resolved content.
	Policy ResolvedPolicyHook
	// Locks, when set, holds the deploy instead of making it live while the
	// app's publish lock is on. Set it on automatic triggers only.
	Locks PublishLocks
	// Snapshot overrides the process default hook that backs up the app's data first.
	Snapshot SnapshotHook
	// Rollback skips the snapshot: restoring a known release is never blocked by a backup.
	Rollback bool
	// KnownGood reports whether the resolved content already ran for this app. It exempts a rollback
	// that a caller only claims; content nobody has seen before still needs its snapshot.
	KnownGood func(ctx context.Context, digest string) bool
	// BeforeSave runs after the snapshot, right before the release is saved. An error stops the deploy.
	BeforeSave func(ctx context.Context) error
}

// AuthFor returns the registry login for resolving image, nil for an anonymous lookup.
// The login is built per image, so it never follows a caller's image to another registry.
func (t ImageTrigger) AuthFor(ctx context.Context, image string) *docker.RegistryAuth {
	if t.AuthSource == nil || t.CredentialID == "" {
		return t.Auth
	}
	auth, err := t.AuthSource.RegistryAuth(ctx, t.CredentialID, image)
	if err != nil {
		logger := t.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("deploy: resolve registry auth for digest lookup failed", slog.String("error", err.Error()), slog.String("image", image))
		return nil
	}
	return auth
}

// Deploy resolves image, writes it as existing's desired image, records a
// deploy attempt carrying the digest, and nudges the reconciler.
func (t ImageTrigger) Deploy(ctx context.Context, existing store.DesiredService, image string) (store.DesiredService, error) {
	logger := t.Logger
	if logger == nil {
		logger = slog.Default()
	}
	// Last line of defense: every image deploy path goes through here.
	if existing.BuildOnly() {
		return store.DesiredService{}, fmt.Errorf("deploy: trigger image deploy for %q: %w", existing.Name, store.ErrBuildOnly)
	}
	existing, err := stopPreviewWorkers(ctx, t.Store, existing)
	if err != nil {
		return store.DesiredService{}, fmt.Errorf("deploy: trigger image deploy for %q: %w", existing.Name, err)
	}
	tr := deploytrace.NewBuffered()
	auth := t.AuthFor(ctx, image)
	resolution, err := ResolveImageTraced(ctx, tr, t.Resolver, image, auth, t.RequireFresh, existing.Image)
	if err != nil {
		return store.DesiredService{}, fmt.Errorf("deploy: trigger image deploy for %q: %w", existing.Name, err)
	}

	if hook := t.signatureHook(); hook != nil {
		if err := checkResolvedImage(ctx, hook, existing.Name, "", resolution, auth, t.Source == store.DeployAttemptSourceAutoRollback); err != nil {
			if t.Automatic || t.Source == store.DeployAttemptSourceAutoRollback {
				refused := existing
				resolution.apply(&refused)
				t.recordRefused(ctx, refused, resolution, 0, err, logger)
			}
			return store.DesiredService{}, err
		}
	}

	// Only image fields and the env latch are ours; every other column comes from the row as stored.
	build := func(base store.DesiredService) store.DesiredService {
		next := base
		resolution.apply(&next)
		// A rollback's processes land in the same save as its image.
		next.ProcessUpdate, next.SkipRelease = existing.ProcessUpdate, existing.SkipRelease
		next.EnvDirty = store.EnvChangedSince(existing, base)
		// Template grants belong to the template's own image; another image must not inherit them.
		if !docker.ImageIdentityMatches(existing.Image, image) {
			next.GrantedCaps = nil
		}
		return next
	}
	updated := build(existing)

	// Content that already ran is a way back, so it is exempt like it is from the snapshot.
	if hook := t.policyHook(); hook != nil && t.needsSnapshot(ctx, resolution.Digest) {
		if err := hook.AdmitResolvedImage(ctx, updated); err != nil {
			if t.Automatic {
				t.recordRefused(ctx, updated, resolution, 0, err, logger)
			}
			return store.DesiredService{}, fmt.Errorf("deploy: trigger image deploy for %q: %w", existing.Name, err)
		}
	}

	heldID, err := t.holdIfLocked(ctx, updated)
	if err != nil {
		return store.DesiredService{}, fmt.Errorf("deploy: trigger image deploy for %q: %w", existing.Name, err)
	}

	var seq int64
	if t.Sequencer != nil && t.Ordered != nil {
		if seq, err = t.Sequencer.NextDeploySequence(ctx, existing.Name); err != nil {
			return store.DesiredService{}, fmt.Errorf("deploy: trigger image deploy for %q: %w", existing.Name, err)
		}
	}
	finish := func(context.Context, string) {}
	reload := t.reload
	if heldID == "" && t.needsSnapshot(ctx, resolution.Digest) {
		if finish, err = beforeRelease(ctx, t.Snapshot, existing.Name, ""); err != nil {
			t.recordRefused(ctx, updated, resolution, seq, err, logger)
			return store.DesiredService{}, fmt.Errorf("deploy: trigger image deploy for %q: %w", existing.Name, err)
		}
		// The revision check calls reload when the row moved, so an older request cannot undo a newer
		// deploy. Ordered automatic deploys already compare sequences, and theirs may be the newer one.
		if !t.Automatic || t.Ordered == nil || t.Sequencer == nil {
			reload = func(ctx context.Context, name string) (*store.DesiredService, error) {
				fresh, err := t.reload(ctx, name)
				if err == nil && fresh.Image != existing.Image {
					return nil, ErrNewerRelease
				}
				return fresh, err
			}
		}
		// A backup takes minutes, so a lock set meanwhile still holds this deploy.
		if heldID, err = t.holdIfLocked(ctx, updated); err != nil {
			finish(ctx, "")
			return store.DesiredService{}, fmt.Errorf("deploy: trigger image deploy for %q: %w", existing.Name, err)
		}
	}
	if heldID == "" && t.BeforeSave != nil {
		if err := t.BeforeSave(ctx); err != nil {
			finish(ctx, "")
			return store.DesiredService{}, fmt.Errorf("deploy: trigger image deploy for %q: %w", existing.Name, err)
		}
	}
	if heldID == "" {
		save := t.Store.SaveDesiredService
		if t.Sequencer != nil && t.Ordered != nil {
			save = func(ctx context.Context, svc store.DesiredService) error {
				return t.Ordered.SaveDesiredServiceOrdered(ctx, svc, store.DeployOrder{Sequence: seq, Automatic: t.Automatic}, CheckOrder)
			}
		}
		updated, err = store.SaveRebased(ctx, updated, reload, save, build)
	}
	if err != nil {
		finish(ctx, "")
		return store.DesiredService{}, fmt.Errorf("deploy: trigger image deploy for %q: %w", existing.Name, err)
	}

	source := t.Source
	if source == "" {
		source = store.DeployAttemptSourceImage
	}
	deploytrace.ConfigStep(ctx, tr, updated)
	reason := t.reasonWithNote(ctx, existing, logger)
	id := recordImageDeployAttempt(ctx, t.Store, updated, resolution, seq, source, reason, heldID, t.RerunOf, logger)
	finish(ctx, id)
	if id != "" {
		if sink, ok := t.Store.(deploytrace.Sink); ok {
			tr.Flush(ctx, sink, id, existing.Name)
		}
	}

	if t.Nudger != nil && heldID == "" {
		t.Nudger.Nudge()
	}
	return updated, nil
}

func (t ImageTrigger) needsSnapshot(ctx context.Context, digest string) bool {
	if t.Rollback || t.Source == store.DeployAttemptSourceAutoRollback {
		return false
	}
	return t.KnownGood == nil || digest == "" || !t.KnownGood(ctx, digest)
}

// SucceededDigest reports whether digest is the content of a succeeded attempt.
func SucceededDigest(attempts []store.DeployAttempt, digest string) bool {
	for _, a := range attempts {
		if digest != "" && a.Status == store.DeployAttemptStatusSucceeded &&
			(a.ImageDigest == digest || docker.ImageDigestOf(a.Image) == digest) {
			return true
		}
	}
	return false
}

// recordRefused leaves a failed attempt behind, so a deploy no person was watching still shows why it stopped.
func (t ImageTrigger) recordRefused(ctx context.Context, svc store.DesiredService, res ImageResolution, seq int64, cause error, logger *slog.Logger) {
	if t.Store == nil {
		logger.Warn("deploy: refused deploy not recorded, no store", slog.String("name", svc.Name))
		return
	}
	source := t.Source
	if source == "" {
		source = store.DeployAttemptSourceImage
	}
	id, err := store.NewDeployAttemptID()
	if err == nil {
		ctx = context.WithoutCancel(ctx)
		err = t.Store.SaveDeployAttempt(ctx, store.DeployAttempt{
			ID: id, ServiceName: svc.Name, Image: svc.Image, Source: source,
			Status: store.DeployAttemptStatusRunning, StartedAt: time.Now(),
			Snapshot:    store.NewDeployAttemptSnapshot(svc),
			ImageDigest: res.Digest, DigestReason: res.Reason, Sequence: seq, Reason: t.Reason, RerunOf: t.RerunOf,
		})
	}
	if err == nil {
		err = t.Store.FinishDeployAttempt(ctx, id, store.DeployAttemptStatusFailed, time.Now(), cause.Error())
	}
	if err != nil {
		logger.Error("deploy: record refused deploy failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
	}
}

// reasonWithNote adds a rollback's caveat to the attempt reason when the app
// has processes it applies to. Auto rollback reasons are codes and stay as is.
func (t ImageTrigger) reasonWithNote(ctx context.Context, svc store.DesiredService, logger *slog.Logger) string {
	r, ok := t.Store.(processReader)
	if svc.RollbackNote == "" || !ok {
		return t.Reason
	}
	procs, err := r.GetServiceProcesses(ctx, svc.Name)
	if err != nil || len(procs) == 0 {
		return t.Reason
	}
	logger.Warn("deploy: rollback kept the current processes", slog.String("name", svc.Name), slog.String("detail", svc.RollbackNote))
	if t.Source == store.DeployAttemptSourceAutoRollback {
		return t.Reason
	}
	return strings.TrimSpace(t.Reason + " (" + svc.RollbackNote + ")")
}

// reload re-reads a service for a stale-save retry; stores without a reader never produce a stale error.
func (t ImageTrigger) reload(ctx context.Context, name string) (*store.DesiredService, error) {
	r, ok := t.Store.(interface {
		GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	})
	if !ok {
		return nil, fmt.Errorf("store cannot re-read %q", name)
	}
	return r.GetDesiredService(ctx, name)
}

// TriggerImageDeploy is ImageTrigger without digest resolution or ordering,
// for callers deploying an image already taken from deploy history.
func TriggerImageDeploy(ctx context.Context, st ImageDeployStore, nudger ReconcileNudger, existing store.DesiredService, image, source string, logger *slog.Logger) (store.DesiredService, error) {
	return ImageTrigger{Store: st, Nudger: nudger, Logger: logger, Source: source}.Deploy(ctx, existing, image)
}

// recordImageDeployAttempt saves and immediately finishes an attempt for a
// trigger with no build. Failures are logged: desired state already landed.
func recordImageDeployAttempt(ctx context.Context, st ImageDeployStore, svc store.DesiredService, res ImageResolution, seq int64, source, reason, id, rerunOf string, logger *slog.Logger) string {
	if id == "" {
		var err error
		if id, err = store.NewDeployAttemptID(); err != nil {
			logger.Error("deploy: record deploy attempt: mint id failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
			return ""
		}
	}
	ctx = context.WithoutCancel(ctx)
	now := time.Now()
	if err := st.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: id, ServiceName: svc.Name, Image: svc.Image,
		Source: source,
		Status: store.DeployAttemptStatusRunning, StartedAt: now,
		Snapshot:    store.NewDeployAttemptSnapshot(svc),
		ImageDigest: res.Digest, DigestReason: res.Reason, Sequence: seq, Reason: reason, RerunOf: rerunOf,
	}); err != nil {
		logger.Error("deploy: record deploy attempt: save failed", slog.String("error", err.Error()), slog.String("attempt_id", id))
		return ""
	}
	if res.Note != "" {
		logger.Warn("deploy: image resolved without the registry", slog.String("attempt_id", id), slog.String("reason", res.Reason), slog.String("registry_error", res.Note))
	}
	if err := st.FinishDeployAttempt(ctx, id, store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
		logger.Error("deploy: record deploy attempt: finish failed", slog.String("error", err.Error()), slog.String("attempt_id", id))
	}
	return id
}

// PreviousKnownGoodImage returns the newest succeeded attempt's image that
// differs from currentImage, scanning attempts newest first. ok is false
// when there is nothing to roll back to.
func PreviousKnownGoodImage(attempts []store.DeployAttempt, currentImage string) (image string, ok bool) {
	for _, a := range attempts {
		if a.Status != store.DeployAttemptStatusSucceeded {
			continue
		}
		if a.Image == "" || a.Image == currentImage {
			continue
		}
		return a.Image, true
	}
	return "", false
}

// holdIfLocked saves updated as a held build and returns its id when the
// app is locked. A lock lookup failure fails closed.
func (t ImageTrigger) holdIfLocked(ctx context.Context, updated store.DesiredService) (string, error) {
	if t.Locks == nil {
		return "", nil
	}
	lock, err := t.Locks.GetPublishLock(ctx, updated.Name)
	if err != nil {
		return "", fmt.Errorf("check publish lock: %w", err)
	}
	if lock == nil {
		return "", nil
	}
	id, err := store.NewDeployAttemptID()
	if err != nil {
		return "", fmt.Errorf("mint held build id: %w", err)
	}
	if err := t.Locks.SaveHeldBuild(ctx, id, updated, time.Now()); err != nil {
		return "", fmt.Errorf("save held build: %w", err)
	}
	// A store that cannot re-read records no base.
	if s, ok := t.Locks.(heldBaseStore); ok {
		if base, err := t.reload(ctx, updated.Name); err == nil {
			if err := s.SetHeldBuildBase(ctx, id, *base); err != nil {
				return "", fmt.Errorf("save held build base: %w", err)
			}
		}
	}
	return id, nil
}
