package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/store"
)

// RestoreHistoryStore is the store.DB surface RestoreRunner needs,
// narrowed the same way Runner's own HistoryStore is: GetBackupHistory to
// resolve the source backup a restore names, GetBackupTarget to resolve
// where that backup's object actually lives, and
// StartRestoreHistory/FinishRestoreHistory to record the restore attempt
// itself. Deliberately not HistoryStore plus new methods bolted on: a
// fake satisfying HistoryStore's forward-backup methods has no reason to
// also implement restore's, and the reverse is equally true, so keeping
// them as two separate narrow interfaces (which happen to overlap on
// GetBackupTarget, satisfied by the same *store.DB either way) matches
// this codebase's own "narrow interface per real dependency, not one
// grab-bag interface per package" convention.
type RestoreHistoryStore interface {
	GetBackupHistory(ctx context.Context, id string) (store.BackupHistory, error)
	GetBackupTarget(ctx context.Context, id string) (store.BackupTarget, error)
	StartRestoreHistory(ctx context.Context, h store.RestoreHistory) error
	FinishRestoreHistory(ctx context.Context, id, status, errMsg, finishedAt string) error
}

// RestoreRunner ties a Downloader and a Restorer to store and
// internal/secrets, the restore counterpart of Runner: the only piece in
// this package that knows how a restore attempt gets recorded and how a
// target's live credentials get resolved. internal/api constructs one
// real RestoreRunner at startup, the same place it constructs Runner, and
// calls RunRestore per triggered restore.
//
// A separate type from Runner rather than a second method on it: Runner
// is already a coherent "dump this, upload it" unit with its own field
// set (Dumper, Uploader); RestoreRunner's fields (Downloader, Restorer)
// point the opposite direction and share nothing with Runner's except
// Store's underlying *store.DB value and Secrets' underlying
// *secrets.Manager value, both already expressed as separate narrow
// interfaces above and in runner.go rather than a shared struct field,
// so there is no real duplication to unify by merging the two types, only
// two independently-testable units that happen to be wired from the same
// concrete dependencies at startup.
type RestoreRunner struct {
	Store      RestoreHistoryStore
	Secrets    SecretsResolver
	Downloader Downloader
	Restorer   Restorer
	// VolumeRestorer backs RunVolumeRestore the same way Restorer backs
	// RunRestore. nil is valid, the same "optional capability" shape
	// Runner.VolumeArchiver's own doc comment establishes.
	VolumeRestorer VolumeRestorer
	// Nodes finds the node holding an app's volume, as Runner.Nodes does.
	Nodes VolumeNodeFunc
	// volumeRestores admits one volume restore per app, so one cannot restart the app under another.
	volumeRestores volumeLockSet
	// reverify admits one on-demand verification per restore.
	reverify reverifyGuard
	// Identities decrypt sealed volume backups; empty is valid for raw ones.
	Identities []age.Identity
	// Prober and ProbeTimeout feed the post-restore verification report; nil Prober skips the row probe.
	Prober       RestoreProber
	ProbeTimeout func(ctx context.Context) time.Duration
	// VolumeMountpoint resolves a local volume to its host directory for the volume restore report; nil skips inspection.
	VolumeMountpoint     func(ctx context.Context, dockerVolumeName string) (string, error)
	VolumeReportMaxFiles func(ctx context.Context) int
	// WorkDir is RunRestore/RunVolumeRestore's disk-space preflight
	// target, matching Runner.WorkDir's own fallback-to-APP_DATA_DIR,
	// skip-if-still-empty behavior.
	WorkDir string
	// Cancels lets a person stop a run; nil means runs cannot be canceled.
	Cancels *RunCancels
	// Now returns the current time, matching Runner.Now's own "field, not
	// time.Now called directly" reasoning for deterministic tests.
	Now func() time.Time
}

func (r *RestoreRunner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// RunRestore downloads the object recorded by backupHistoryID and
// applies it to containerName (running engine) as databaseName's new
// contents, recording the attempt in store.RestoreHistory throughout: a.
func (r *RestoreRunner) RunRestore(ctx context.Context, historyID, databaseName, backupHistoryID, engine, containerName string) error {
	startedAt := r.now()

	runCtx, canceler := r.Cancels.begin(ctx, store.RunKindRestore, historyID)
	defer canceler.end()
	if err := r.Store.StartRestoreHistory(ctx, store.RestoreHistory{
		ID:              historyID,
		DatabaseName:    databaseName,
		BackupHistoryID: backupHistoryID,
		StartedAt:       startedAt.UTC().Format(time.RFC3339),
	}); err != nil {
		return fmt.Errorf("backup: start restore history %q: %w", historyID, err)
	}

	// Locked after the row exists, so a refused run still resolves the id the caller holds.
	locked, release, runErr := LockRestore(runCtx, containerName)
	if runErr == nil {
		runCtx = locked
		defer release()
		runErr = checkDiskSpace(resolveWorkDir(r.WorkDir))
	}
	if runErr == nil {
		runErr = RunPreRestore(runCtx)
	}
	if runErr == nil {
		runErr = r.runDownloadAndRestore(runCtx, databaseName, backupHistoryID, engine, containerName)
	}

	runErr = canceler.settle(ctx, r.Store, r.now(), runErr)
	// The row must finish even if the run's context ended.
	ctx = context.WithoutCancel(runCtx)

	var stepErr *restoreStepError
	if engine == store.EngineDocumentDB && errors.As(runErr, &stepErr) {
		runErr = fmt.Errorf("%w. %s", runErr, r.fallbackBackup(ctx, databaseName, backupHistoryID))
	}

	status := store.BackupStatusSucceeded
	errMsg := ""
	if runErr != nil {
		status = store.BackupStatusFailed
		errMsg = runErr.Error()
	}
	finishedAt := r.now().UTC().Format(time.RFC3339)
	if err := r.finishRestore(ctx, historyID, status, errMsg, finishedAt); err != nil {
		return err
	}
	if !errors.Is(runErr, ErrRunCanceled) {
		r.recordVerification(ctx, historyID, engine, containerName, backupHistoryID, startedAt, runErr)
	}
	return runErr
}

type backupLister interface {
	ListBackupHistory(ctx context.Context, databaseName string, limit int, before *time.Time) ([]store.BackupHistory, error)
}

// fallbackScanLimit bounds the search for another good backup to name in a failure.
const fallbackScanLimit = 50

// fallbackBackup names the way back after a failed restore; this flow takes no backup of its own.
func (r *RestoreRunner) fallbackBackup(ctx context.Context, databaseName, used string) string {
	if lister, ok := r.Store.(backupLister); ok {
		rows, err := lister.ListBackupHistory(context.WithoutCancel(ctx), databaseName, fallbackScanLimit, nil)
		for i := 0; err == nil && i < len(rows); i++ {
			if rows[i].Status == store.BackupStatusSucceeded && rows[i].ID != used {
				return fmt.Sprintf("To recover, retry backup %s or restore backup %s taken at %s", used, rows[i].ID, rows[i].StartedAt)
			}
		}
	}
	return "No other succeeded backup was found, retry backup " + used
}

// runDownloadAndRestore is RunRestore's actual work, split out the same
// way runDumpAndUpload is split out of RunBackup: keeps RunRestore's own
// body a flat "start, run, finish" sequence.
func (r *RestoreRunner) runDownloadAndRestore(ctx context.Context, databaseName, backupHistoryID, engine, containerName string) error {
	return downloadAndRestore(ctx, r.Store, r.Secrets, r.Downloader, r.Restorer, r.Identities, databaseName, backupHistoryID, engine, containerName)
}

// backupResolver is the subset of RestoreHistoryStore downloadAndRestore
// needs to resolve a backup attempt down to a downloadable object:
// narrower than the full interface so CloneRestoreRunner (clone_restore_
// runner.go) can share this function without also implementing the
// restore-history bookkeeping methods it has no use for.
type backupResolver interface {
	GetBackupHistory(ctx context.Context, id string) (store.BackupHistory, error)
	GetBackupTarget(ctx context.Context, id string) (store.BackupTarget, error)
}

// downloadAndRestore resolves backupHistoryID down to a live object via
// resolver and secrets, downloads it, and restores it into containerName,
// the shared work behind both RestoreRunner.runDownloadAndRestore (an
// in-place restore) and CloneRestoreRunner.RunCloneRestore (restore into a
// freshly created database): the download-and-apply mechanics are
// identical either way, only what happens before and after differ.
func downloadAndRestore(ctx context.Context, resolver backupResolver, secrets SecretsResolver, downloader Downloader, restorer Restorer, identities []age.Identity, databaseName, backupHistoryID, engine, containerName string) error {
	bh, err := resolver.GetBackupHistory(ctx, backupHistoryID)
	if err != nil {
		return fmt.Errorf("get backup history %q: %w", backupHistoryID, err)
	}
	if bh.Status != store.BackupStatusSucceeded {
		return fmt.Errorf("backup %q has status %q, not %q: refusing to restore from an attempt that did not succeed", backupHistoryID, bh.Status, store.BackupStatusSucceeded)
	}

	dest, err := resolveCopyDestination(ctx, resolver, secrets, bh.TargetID)
	if err != nil {
		return err
	}

	if err := verifyObjectBeforeRestore(ctx, downloader, dest, bh); err != nil {
		return err
	}

	dump, err := downloader.Download(ctx, dest, bh.ObjectKey)
	if err != nil {
		return fmt.Errorf("download backup %q object %q: %w", backupHistoryID, bh.ObjectKey, err)
	}
	defer func() {
		_ = dump.Close()
	}()

	var plain io.Reader = dump
	if bh.Codec != "" {
		sealed, err := OpenSealed(dump, bh.Codec, identities)
		if err != nil {
			return fmt.Errorf("open backup %q: %w", backupHistoryID, err)
		}
		defer func() { _ = sealed.Close() }()
		plain = sealed
	}

	if err := startSwap(ctx); err != nil {
		return err
	}
	if err := restorer.Restore(withRestoreSource(ctx, bh.DatabaseName), engine, containerName, plain); err != nil {
		return &restoreStepError{fmt.Errorf("restore database %q from backup %q: %w", databaseName, backupHistoryID, err)}
	}
	return nil
}

// restoreStepError marks a failure of the engine-side restore itself, as
// opposed to resolving or downloading the backup, so a caller can retry
// only the case where the engine may simply not be accepting work yet.
type restoreStepError struct{ err error }

func (e *restoreStepError) Error() string { return e.err.Error() }
func (e *restoreStepError) Unwrap() error { return e.err }

// RunVolumeRestore downloads the object recorded by backupHistoryID and
// applies it to dockerVolumeName (serviceName's Docker volume backing
// its volumeName-named app.yaml volume) as its new, complete contents,
// recording the attempt in store.RestoreHistory exactly the way
// RunRestore does for a database. See RunRestore's own doc comment for
// the full reasoning this mirrors, including the identical refusal to
// proceed against a backup whose Status isn't store.BackupStatusSucceeded.
func (r *RestoreRunner) RunVolumeRestore(ctx context.Context, historyID, serviceName, volumeName, dockerVolumeName, backupHistoryID string) error {
	startedAt := r.now()
	touch := volumeTouch{done: true}
	proof := ""
	if m, ok := r.Store.(changingMarker); ok {
		touch = volumeTouch{mark: func(ctx context.Context) error { return m.MarkVolumeRestoreChanging(ctx, historyID) }}
		proof = store.VolumeRestoreDownloadingMessage
	}

	runCtx, canceler := r.Cancels.begin(ctx, store.RunKindRestore, historyID)
	defer canceler.end()
	if err := r.Store.StartRestoreHistory(ctx, store.RestoreHistory{
		ID:              historyID,
		Error:           proof,
		ResourceKind:    store.BackupResourceKindVolume,
		ServiceName:     serviceName,
		VolumeName:      volumeName,
		BackupHistoryID: backupHistoryID,
		StartedAt:       startedAt.UTC().Format(time.RFC3339),
	}); err != nil {
		return fmt.Errorf("backup: start restore history %q: %w", historyID, err)
	}

	runErr := r.restoreStoppedVolume(context.WithValue(withRestoreRun(runCtx, historyID), volumeTouchKey{}, &touch), serviceName, volumeName, dockerVolumeName, backupHistoryID)
	runErr = canceler.settle(ctx, r.Store, r.now(), runErr)

	// The row must finish even if the run's context ended.
	ctx = context.WithoutCancel(ctx)
	status := store.BackupStatusSucceeded
	errMsg := ""
	if runErr != nil {
		status = store.BackupStatusFailed
		errMsg = runErr.Error()
		if !touch.done && !strings.Contains(errMsg, NothingChanged) {
			errMsg += " (" + NothingChanged + ")"
		}
	}
	finishedAt := r.now().UTC().Format(time.RFC3339)
	if err := r.finishRestore(ctx, historyID, status, errMsg, finishedAt); err != nil {
		return err
	}
	if !errors.Is(runErr, ErrRunCanceled) {
		r.recordVolumeVerification(ctx, historyID, serviceName, dockerVolumeName, startedAt, runErr)
	}
	return runErr
}

// finishRestore ends the row of a restore. A row left running holds its app until the next boot.
func (r *RestoreRunner) finishRestore(ctx context.Context, historyID, status, errMsg, finishedAt string) error {
	if err := FinishWithRetry(ctx, func() error {
		return r.Store.FinishRestoreHistory(ctx, historyID, status, errMsg, finishedAt)
	}); err != nil {
		return fmt.Errorf("backup: finish restore history %q: %w", historyID, err)
	}
	return nil
}

// Parts of the error of a failed volume restore that prove its volume holds the files from before.
const (
	NothingChanged    = "nothing was changed"
	previousFilesBack = "previous files were put back"
	canceledUntouched = "before any data was changed"
)

// LeftVolumeAsBefore reports whether the recorded error of a failed volume restore proves that it did no harm.
func LeftVolumeAsBefore(errMsg string) bool {
	return strings.Contains(errMsg, NothingChanged) || strings.Contains(errMsg, previousFilesBack) || strings.Contains(errMsg, canceledUntouched)
}

type changingMarker interface {
	MarkVolumeRestoreChanging(ctx context.Context, id string) error
}

type volumeTouchKey struct{}

// volumeTouch records the moment from which a restore may change its volume.
type volumeTouch struct {
	mark func(ctx context.Context) error
	done bool
}

func beforeVolumeChange(ctx context.Context) error {
	t, ok := ctx.Value(volumeTouchKey{}).(*volumeTouch)
	if !ok || t.done {
		return nil
	}
	if err := t.mark(ctx); err != nil {
		return fmt.Errorf("record the start of the restore: %w", err)
	}
	t.done = true
	return nil
}

// AppStopper stops an app and returns the call that brings it back to how it was.
type AppStopper func(ctx context.Context, serviceName string) (resume func(context.Context) error, err error)

type appStopperKey struct{}

// WithAppStopper makes volume restores under ctx stop the app around the file swap.
func WithAppStopper(ctx context.Context, stop AppStopper) context.Context {
	return context.WithValue(ctx, appStopperKey{}, stop)
}

func (r *RestoreRunner) restoreStoppedVolume(ctx context.Context, serviceName, volumeName, dockerVolumeName, backupHistoryID string) (runErr error) {
	release, ok := r.volumeRestores.tryLock(serviceName, "")
	if !ok {
		return ErrRestoreInProgress
	}
	defer release()
	// After the row exists: an import marks itself first and then looks for the row, so one of the two always sees the other.
	if err := CheckNoImport(serviceName); err != nil {
		return err
	}
	if err := checkDiskSpace(resolveWorkDir(r.WorkDir)); err != nil {
		return err
	}
	// Before the app stops. A lookup failure is reported by the restore itself.
	if bh, err := r.Store.GetBackupHistory(ctx, backupHistoryID); err == nil {
		if err := RefuseEmptyBackup(bh); err != nil {
			return err
		}
	}
	if stop, ok := ctx.Value(appStopperKey{}).(AppStopper); ok {
		// Not cancelable: a stop cut short could leave the app down with nothing to start it again.
		resume, err := stop(context.WithoutCancel(ctx), serviceName)
		if err != nil {
			return &recoveryError{fmt.Errorf("stop app %q before restoring: %w", serviceName, err)}
		}
		defer func() {
			if err := resume(context.WithoutCancel(ctx)); err != nil {
				runErr = errors.Join(runErr, &recoveryError{fmt.Errorf("start app %q again: %w", serviceName, err)})
			}
		}()
	}
	if err := r.runDownloadAndRestoreVolume(ctx, serviceName, dockerVolumeName, backupHistoryID); err != nil {
		return err
	}
	if err := r.oweRestoredPostHook(context.WithoutCancel(ctx), serviceName, volumeName, backupHistoryID); err != nil {
		return &recoveryError{fmt.Errorf("the files are restored, but the post-backup hook cannot run: %w", err)}
	}
	return nil
}

// restoredPostHookStore is what a restore needs to run the post-hook its backup was taken with.
type restoredPostHookStore interface {
	VolumePolicyLookup
	GetBackupPostHook(ctx context.Context, id string) (hook string, known bool, err error)
	OwePostHook(ctx context.Context, h store.OwedPostHook) error
}

// oweRestoredPostHook leaves the backup's post-hook to RunOwedPostHooks, which runs it once the
// app is up: the restored files are from after the pre-hook, so they can hold its frozen state.
func (r *RestoreRunner) oweRestoredPostHook(ctx context.Context, serviceName, volumeName, backupHistoryID string) error {
	hooks, ok := r.Store.(restoredPostHookStore)
	if !ok {
		return nil
	}
	hook, known, err := hooks.GetBackupPostHook(ctx, backupHistoryID)
	if err != nil {
		return err
	}
	if !known {
		// An older backup did not keep its hook, so the volume's saved policy is the best answer.
		p, err := hooks.GetVolumeBackupPolicy(ctx, serviceName, volumeName)
		if err != nil && !errors.Is(err, store.ErrVolumeBackupPolicyNotFound) {
			return err
		}
		hook = p.PostHook
	}
	if hook == "" {
		return nil
	}
	return hooks.OwePostHook(ctx, store.OwedPostHook{ServiceName: serviceName, VolumeName: volumeName, PostHook: hook})
}

// runDownloadAndRestoreVolume is RunVolumeRestore's actual work, the
// volume counterpart of runDownloadAndRestore.
func (r *RestoreRunner) runDownloadAndRestoreVolume(ctx context.Context, serviceName, dockerVolumeName, backupHistoryID string) error {
	restorer := r.VolumeRestorer
	rt, err := r.Nodes.runtime(ctx, serviceName)
	if err != nil {
		return err
	}
	if rt != nil {
		restorer = &ContainerVolumeRestorer{Runtime: rt}
	}
	return downloadAndRestoreVolume(ctx, r.Store, r.Secrets, r.Downloader, restorer, r.Identities, dockerVolumeName, backupHistoryID)
}

// downloadAndRestoreVolume resolves backupHistoryID down to a live object
// via resolver and secrets, downloads it, and restores it into
// dockerVolumeName, the volume counterpart of downloadAndRestore: shared
// between RestoreRunner.runDownloadAndRestoreVolume (an in-place restore)
// and VolumeCloneRestoreRunner.RunVolumeCloneRestore (restore into a
// freshly created volume), the same "identical download-and-apply
// mechanics, only what happens before and after differs" reasoning
// downloadAndRestore's own doc comment gives.
func downloadAndRestoreVolume(ctx context.Context, resolver backupResolver, secrets SecretsResolver, downloader Downloader, restorer VolumeRestorer, identities []age.Identity, dockerVolumeName, backupHistoryID string) error {
	bh, err := resolver.GetBackupHistory(ctx, backupHistoryID)
	if err != nil {
		return fmt.Errorf("get backup history %q: %w", backupHistoryID, err)
	}
	if bh.Status != store.BackupStatusSucceeded {
		return fmt.Errorf("backup %q has status %q, not %q: refusing to restore from an attempt that did not succeed", backupHistoryID, bh.Status, store.BackupStatusSucceeded)
	}

	if err := RefuseEmptyBackup(bh); err != nil {
		return err
	}

	dest, err := resolveCopyDestination(ctx, resolver, secrets, bh.TargetID)
	if err != nil {
		return err
	}

	restore := func(in io.Reader) error { return restorer.Restore(ctx, dockerVolumeName, in) }
	if isSQLiteObject(bh) {
		files, relPath, err := sqliteTarget(ctx, resolver, restorer, bh)
		if err != nil {
			return err
		}
		restore = func(in io.Reader) error {
			if err := startSwap(ctx); err != nil {
				return err
			}
			return files.RestoreSQLite(ctx, dockerVolumeName, relPath, in)
		}
	}

	if err := verifyObjectBeforeRestore(ctx, downloader, dest, bh); err != nil {
		return err
	}

	raw, err := downloader.Download(ctx, dest, bh.ObjectKey)
	if err != nil {
		return fmt.Errorf("download backup %q object %q: %w", backupHistoryID, bh.ObjectKey, err)
	}
	defer func() {
		_ = raw.Close()
	}()

	archive, err := OpenSealed(raw, bh.Codec, identities)
	if err != nil {
		return fmt.Errorf("open backup %q: %w", backupHistoryID, err)
	}
	defer func() {
		_ = archive.Close()
	}()

	if err := beforeVolumeChange(ctx); err != nil {
		return err
	}
	if err := restore(archive); err != nil {
		return fmt.Errorf("restore volume %q from backup %q: %w", dockerVolumeName, backupHistoryID, err)
	}
	return nil
}

// verifyObjectBeforeRestore hashes the stored object in a first pass and
// compares it with the checksum recorded at backup time, so a corrupted
// object is refused before any data is touched. The restore itself streams,
// so it cannot check afterwards without having already applied the damage.
// Rows from before checksums were recorded have nothing to compare.
func verifyObjectBeforeRestore(ctx context.Context, downloader Downloader, dest Destination, bh store.BackupHistory) error {
	if bh.ChecksumSHA256 == "" {
		return nil
	}
	stream, err := downloader.Download(ctx, dest, bh.ObjectKey)
	if err != nil {
		return fmt.Errorf("download backup %q object %q for verification: %w", bh.ID, bh.ObjectKey, err)
	}
	defer func() { _ = stream.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, stream)
	if err != nil {
		return fmt.Errorf("read backup %q object %q for verification: %w", bh.ID, bh.ObjectKey, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != bh.ChecksumSHA256 || (bh.SizeBytes != 0 && n != bh.SizeBytes) {
		return &checksumMismatchError{msg: fmt.Sprintf("backup %q object is corrupted: checksum does not match the one recorded at backup time, refusing to restore", bh.ID)}
	}
	return nil
}
