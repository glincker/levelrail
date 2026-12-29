package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// SecretsResolver is the one internal/secrets.Manager method Runner
// needs, narrowed to keep this package's tests from needing a real
// Manager (Manager itself has no interface today; a struct-shaped fake
// satisfying this one-method interface is enough).
type SecretsResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// HistoryStore is the store.DB surface Runner needs, narrowed the same
// way SecretsResolver is: a fake satisfying six methods is a lot less
// to stub than the full *store.DB.
type HistoryStore interface {
	GetBackupTarget(ctx context.Context, id string) (store.BackupTarget, error)
	StartBackupHistory(ctx context.Context, h store.BackupHistory) error
	FinishBackupHistory(ctx context.Context, id, status string, sizeBytes int64, checksum, errMsg, finishedAt string) error
}

// Runner ties a Dumper and an Uploader to store and internal/secrets:
// the only piece in this package that knows how a backup attempt gets
// recorded and how a target's live credentials get resolved. internal/api
// constructs one real Runner at startup (the same "wire concrete
// implementations once, in cmd/levelrail or internal/api's own
// constructor" pattern every other cross-package dependency in this
// codebase already follows) and calls RunBackup per triggered backup.
type Runner struct {
	// Restic, when set, takes volume backups for targets with incremental backups on.
	Restic *Restic
	// nodeRuntime is the app node of this copy, nil for this server.
	nodeRuntime docker.Runtime

	// volumeLocks keeps two backups of one volume from overlapping.
	volumeLocks *volumeLockSet

	Store    HistoryStore
	Secrets  SecretsResolver
	Dumper   Dumper
	Uploader Uploader
	// VolumeArchiver backs RunVolumeBackup the same way Dumper backs
	// RunBackup. nil is valid: a control plane with no volume-backup
	// callers configured (today, none do this by default) simply never
	// calls RunVolumeBackup, the same "optional capability" shape this
	// codebase already uses for Scheduler.Deleter/Verifier.
	VolumeArchiver VolumeArchiver
	// ArchiveExcludes names tar patterns a volume backup must leave out, such
	// as a managed private key; nil excludes nothing.
	ArchiveExcludes func(ctx context.Context, serviceName, volumeName string) ([]string, error)
	// SqliteSnapshotter backs RunVolumeBackup when a volume's sqlite_path
	// is set; nil is valid the same way VolumeArchiver's nil is.
	SqliteSnapshotter SqliteSnapshotter
	// WorkDir is the directory RunBackup/RunVolumeBackup's disk-space
	// preflight checks (checkDiskSpace) before starting. Empty falls back
	// to APP_DATA_DIR (resolveWorkDir), and empty even then skips the
	// check entirely: see checkDiskSpace's own doc comment for why a
	// backup, which streams straight from its source to its destination
	// bucket, still has a real local directory worth guarding.
	WorkDir string
	// Nodes finds the node holding an app's volume; nil means every volume is local.
	Nodes VolumeNodeFunc
	// Volume holds the optional sealed-backup behavior: compression,
	// encryption, hooks, budgets. nil keeps the raw legacy encoding.
	Volume *VolumeBackupOptions
	// Cancels lets a person stop a run; nil means runs cannot be canceled.
	Cancels *RunCancels
	// Now returns the current time. A field, not time.Now called
	// directly, so tests get deterministic timestamps without a real
	// clock dependency; production code leaves it nil and RunBackup
	// falls back to time.Now.
	Now func() time.Time
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// RunBackup dumps databaseName (running in containerName under engine)
func (r *Runner) RunBackup(ctx context.Context, historyID, databaseName, engine, containerName, targetID string) error {
	defer claimBackup(databaseName)()
	startedAt := r.now()
	sealer, sealErr := r.dumpSealer(ctx, targetID)
	objectKey := ""
	if sealErr == nil {
		objectKey = fmt.Sprintf("%s/%s-%s-%s.dump%s", databaseName, databaseName, startedAt.UTC().Format("20060102T150405Z"), historyID, CodecSuffix(sealer.Codec()))
	}

	runCtx, canceler := r.Cancels.begin(ctx, store.RunKindBackup, historyID)
	defer canceler.end()
	if err := r.Store.StartBackupHistory(ctx, store.BackupHistory{
		ID:           historyID,
		DatabaseName: databaseName,
		TargetID:     targetID,
		ObjectKey:    objectKey,
		StartedAt:    startedAt.UTC().Format(time.RFC3339),
	}); err != nil {
		return fmt.Errorf("backup: start history %q: %w", historyID, err)
	}

	var size int64
	var checksum, summary string
	var contents []store.BackupDatabaseContent
	// The row exists first, so a refusal shows as a failed backup rather than one that never appears.
	runErr := sealErr
	if runErr == nil {
		runErr = checkDiskSpace(resolveWorkDir(r.WorkDir))
	}
	if runErr == nil {
		size, checksum, summary, contents, runErr = r.runDumpAndUpload(runCtx, databaseName, engine, containerName, targetID, objectKey, sealer)
	}
	if runErr == nil && sealer != nil {
		if err := r.recordSeal(ctx, historyID, sealedResult{codec: sealer.Codec()}); err != nil {
			runErr = err
		}
	}
	runErr = canceler.settle(ctx, r.Store, r.now(), runErr)

	status := store.BackupStatusSucceeded
	errMsg := ""
	if runErr != nil {
		status = store.BackupStatusFailed
		errMsg = runErr.Error()
	}
	finishedAt := r.now().UTC().Format(time.RFC3339)
	if err := FinishWithRetry(ctx, func() error {
		return r.Store.FinishBackupHistory(ctx, historyID, status, size, checksum, errMsg, finishedAt)
	}); err != nil {
		return fmt.Errorf("backup: finish history %q: %w", historyID, err)
	}
	if setter, ok := r.Store.(contentSummaryStore); ok && runErr == nil && summary != "" {
		if err := setter.SetBackupContentSummary(ctx, historyID, summary); err != nil {
			slog.Warn("backup: content summary not saved, drill comparison unavailable", slog.String("history_id", historyID), slog.String("error", err.Error()))
		}
	}
	if setter, ok := r.Store.(contentsStore); ok && runErr == nil && len(contents) > 0 {
		if err := setter.SetBackupContents(ctx, historyID, contents); err != nil {
			slog.Warn("backup: contents not saved, the backup reads as main database only", slog.String("history_id", historyID), slog.String("error", err.Error()))
		}
	}
	return runErr
}

// contentsStore records which databases a backup holds.
type contentsStore interface {
	SetBackupContents(ctx context.Context, backupHistoryID string, contents []store.BackupDatabaseContent) error
}

// contentsReporter is a dump stream that knows which databases it held.
type contentsReporter interface {
	Contents() []store.BackupDatabaseContent
}

// contentSummaryStore records a backup's stable object counts.
type contentSummaryStore interface {
	SetBackupContentSummary(ctx context.Context, backupHistoryID, summary string) error
}

// contentSummarizer is a dump stream that knows its source's object counts.
type contentSummarizer interface {
	ContentSummary() string
}

// runDumpAndUpload is RunBackup's actual work, split out so RunBackup's
// own body stays a flat "start, run, finish" sequence instead of nesting
// three levels of error handling around the history bookkeeping above
// and below it. The returned checksum is the dump's SHA-256, hex-encoded,
// computed while it streams through to the uploader rather than in a
// second pass over the object: countingReader already sits between the
// dump and the uploader to track size, so hashing there too costs nothing
// extra in I/O, only a running hash.Hash.
func (r *Runner) runDumpAndUpload(ctx context.Context, databaseName, engine, containerName, targetID, objectKey string, sealer *Sealer) (size int64, checksum, summary string, contents []store.BackupDatabaseContent, err error) {
	dest, err := r.ResolveDestination(ctx, targetID)
	if err != nil {
		return 0, "", "", nil, err
	}

	dump, err := r.Dumper.Dump(ctx, engine, containerName)
	if err != nil {
		return 0, "", "", nil, fmt.Errorf("dump database %q: %w", databaseName, err)
	}
	defer func() {
		_ = dump.Close()
	}()

	var in io.Reader = &cancelReader{ctx: ctx, r: dump}
	if sealer != nil {
		sealed := sealer.Seal(in)
		defer func() { _ = sealed.Close() }()
		in = sealed
	}
	counted := &countingReader{r: in, hash: sha256.New()}
	if err := r.Uploader.Upload(ctx, dest, objectKey, counted, -1); err != nil {
		return counted.n, "", "", nil, fmt.Errorf("upload backup for %q to target %q: %w", databaseName, targetID, err)
	}
	if cs, ok := dump.(contentSummarizer); ok {
		summary = cs.ContentSummary()
	}
	if cr, ok := dump.(contentsReporter); ok {
		contents = cr.Contents()
	}
	return counted.n, hex.EncodeToString(counted.hash.Sum(nil)), summary, contents, nil
}

// RunVolumeBackup archives dockerVolumeName (serviceName's Docker volume
// backing its volumeName-named app.yaml volume) and uploads the result
// to targetID, recording the attempt in store.BackupHistory exactly the
// way RunBackup does for a database: the same running-then-succeeded-or-
// failed row, the same historyID-minted-by-the-caller contract, the same
// expectation of running in a goroutine the caller has already detached.
// See RunBackup's own doc comment for the reasoning this mirrors in
// full; this only differs in what it dumps (VolumeArchiver.Archive
// instead of Dumper.Dump) and what identifies the row
// (ServiceName/VolumeName/ResourceKind instead of DatabaseName).
func (r *Runner) RunVolumeBackup(ctx context.Context, historyID, serviceName, volumeName, dockerVolumeName, targetID, sqlitePath string) error {
	release, ok := r.locks().lock(ctx, serviceName, volumeName)
	if !ok {
		return r.recordVolumeBusy(ctx, historyID, serviceName, volumeName, targetID)
	}
	defer release()

	restores, _ := r.Store.(UnfinishedRestoreLister)
	if err := CheckVolumeSettled(ctx, restores, serviceName, volumeName); err != nil {
		// The caller already holds historyID, so the refusal gets a row.
		return errors.Join(err, r.RecordVolumeNotRun(ctx, historyID, serviceName, volumeName, targetID, err.Error()))
	}

	startedAt := r.now()
	ext := "tar"
	if sqlitePath != "" {
		ext = "db"
	}
	codec := ""
	if r.Volume != nil && r.Volume.Sealer != nil {
		codec = r.Volume.Sealer.Codec()
	}
	objectKey := volumeObjectKey(serviceName, volumeName, startedAt, historyID, ext, codec)

	runCtx, canceler := r.Cancels.begin(ctx, store.RunKindBackup, historyID)
	defer canceler.end()
	if err := r.Store.StartBackupHistory(ctx, store.BackupHistory{
		ID:           historyID,
		ResourceKind: store.BackupResourceKindVolume,
		ServiceName:  serviceName,
		VolumeName:   volumeName,
		TargetID:     targetID,
		ObjectKey:    objectKey,
		StartedAt:    startedAt.UTC().Format(time.RFC3339),
	}); err != nil {
		return fmt.Errorf("backup: start history %q: %w", historyID, err)
	}

	var size int64
	var checksum string
	var sealed sealedResult
	run := r
	runErr := checkDiskSpace(resolveWorkDir(r.WorkDir))
	if runErr == nil {
		run, runErr = r.onAppNode(runCtx, serviceName, dockerVolumeName)
	}
	// A node volume was already checked by onAppNode.
	if runErr == nil && run.nodeRuntime == nil {
		runErr = r.requireVolume(runCtx, dockerVolumeName)
	}
	var excludes []string
	if runErr == nil && sqlitePath == "" {
		excludes, runErr = r.userExcludes(runCtx, historyID, serviceName, volumeName)
	}
	if runErr == nil {
		runErr = r.recordPostHook(runCtx, historyID, serviceName, volumeName)
	}
	incremental := false
	if runErr == nil {
		incremental, runErr = run.incrementalTarget(runCtx, targetID, sqlitePath)
	}
	switch {
	case runErr != nil:
	case incremental:
		size, sealed.warning, sealed.empty, runErr = run.runResticVolume(runCtx, historyID, serviceName, volumeName, dockerVolumeName, targetID, excludes)
	case r.Volume != nil && r.Volume.Sealer != nil:
		size, checksum, sealed, runErr = run.runSealedVolume(runCtx, serviceName, volumeName, dockerVolumeName, sqlitePath, targetID, objectKey, excludes)
	case sqlitePath != "":
		size, checksum, runErr = run.runSqliteSnapshotAndUpload(runCtx, dockerVolumeName, sqlitePath, targetID, objectKey)
		sealed.empty = runErr == nil && size == 0
	default:
		size, checksum, sealed.empty, runErr = run.runArchiveAndUpload(runCtx, serviceName, volumeName, dockerVolumeName, targetID, objectKey, excludes)
	}

	if sealed.codec != "" && runErr == nil {
		if err := r.recordSeal(ctx, historyID, sealed); err != nil {
			runErr = err
		}
	}
	// Marked before the row reads as succeeded, so it is never seen as holding data.
	if marker, ok := r.Store.(emptyBackupMarker); ok && runErr == nil && sealed.empty {
		runErr = marker.SetBackupEmpty(ctx, historyID)
	}
	runErr = canceler.settle(ctx, r.Store, r.now(), runErr)

	status := store.BackupStatusSucceeded
	errMsg := ""
	if runErr != nil {
		status = store.BackupStatusFailed
		errMsg = runErr.Error()
	} else if sealed.warning != "" {
		// A succeeded row with a message is the "inconsistent" warning.
		errMsg = sealed.warning
	}
	finishedAt := r.now().UTC().Format(time.RFC3339)
	if err := r.Store.FinishBackupHistory(ctx, historyID, status, size, checksum, errMsg, finishedAt); err != nil {
		return fmt.Errorf("backup: finish history %q: %w", historyID, err)
	}
	r.saveHookOutput(ctx, historyID, runErr)
	return runErr
}

// runArchiveAndUpload is RunVolumeBackup's actual work, the volume
// counterpart of runDumpAndUpload: identical shape, VolumeArchiver.
// Archive standing in for Dumper.Dump.
func (r *Runner) runArchiveAndUpload(ctx context.Context, serviceName, volumeName, dockerVolumeName, targetID, objectKey string, excludes []string) (size int64, checksum string, empty bool, err error) {
	dest, err := r.ResolveDestination(ctx, targetID)
	if err != nil {
		return 0, "", false, err
	}

	archive, err := r.archiveVolume(ctx, serviceName, volumeName, dockerVolumeName, excludes)
	if err != nil {
		return 0, "", false, fmt.Errorf("archive volume %q: %w", dockerVolumeName, err)
	}
	defer func() {
		_ = archive.Close()
	}()

	in, wait := manifestTee(&cancelReader{ctx: ctx, r: archive})
	counted := &countingReader{r: in, hash: sha256.New()}
	upErr := r.Uploader.Upload(ctx, dest, objectKey, counted, -1)
	man, manErr := wait()
	if upErr != nil {
		return counted.n, "", false, fmt.Errorf("upload volume backup for %q to target %q: %w", dockerVolumeName, targetID, upErr)
	}
	// An unreadable stream is never called empty.
	return counted.n, hex.EncodeToString(counted.hash.Sum(nil)), manErr == nil && man.Files == 0, nil
}

// runSqliteSnapshotAndUpload is RunVolumeBackup's sqlite_path branch:
// same shape as runArchiveAndUpload, SqliteSnapshotter.Snapshot standing
// in for VolumeArchiver.Archive.
func (r *Runner) runSqliteSnapshotAndUpload(ctx context.Context, dockerVolumeName, sqlitePath, targetID, objectKey string) (size int64, checksum string, err error) {
	dest, err := r.ResolveDestination(ctx, targetID)
	if err != nil {
		return 0, "", err
	}

	snapshot, err := r.SqliteSnapshotter.Snapshot(ctx, dockerVolumeName, sqlitePath)
	if err != nil {
		return 0, "", fmt.Errorf("snapshot sqlite volume %q: %w", dockerVolumeName, err)
	}
	defer func() {
		_ = snapshot.Close()
	}()

	counted := &countingReader{r: &cancelReader{ctx: ctx, r: snapshot}, hash: sha256.New()}
	if err := r.Uploader.Upload(ctx, dest, objectKey, counted, -1); err != nil {
		return counted.n, "", fmt.Errorf("upload sqlite backup for %q to target %q: %w", dockerVolumeName, targetID, err)
	}
	return counted.n, hex.EncodeToString(counted.hash.Sum(nil)), nil
}

// ResolveDestination resolves targetID's stored config and live secrets
// into a Destination, the same lookup runDumpAndUpload does before every
// Upload call. Exported so Scheduler can resolve the identical
// Destination for a Deleter when pruning old backups for the same
// target.
func (r *Runner) ResolveDestination(ctx context.Context, targetID string) (Destination, error) {
	target, err := r.Store.GetBackupTarget(ctx, targetID)
	if err != nil {
		return Destination{}, fmt.Errorf("get backup target %q: %w", targetID, err)
	}

	if keyless(target.Endpoint) {
		return Destination{TargetID: targetID, Provider: target.Provider, Endpoint: target.Endpoint, Bucket: target.Bucket}, nil
	}

	secretsKey := store.BackupTargetSecretsKey(targetID)
	accessKeyID, err := r.Secrets.Resolve(ctx, secretsKey, "access_key_id")
	if err != nil {
		return Destination{}, fmt.Errorf("resolve access key id for target %q: %w", targetID, err)
	}
	secretAccessKey, err := r.Secrets.Resolve(ctx, secretsKey, "secret_access_key")
	if err != nil {
		return Destination{}, fmt.Errorf("resolve secret access key for target %q: %w", targetID, err)
	}

	return withWebDAVExtras(ctx, r.Secrets, secretsKey, Destination{
		TargetID:        targetID,
		Provider:        target.Provider,
		Endpoint:        target.Endpoint,
		Region:          target.Region,
		Bucket:          target.Bucket,
		AccessKeyID:     accessKeyID,
		SecretAccessKey: secretAccessKey,
		Peer:            target.Peer,
	}), nil
}

// countingReader wraps a Dumper's stream so RunBackup can report
// SizeBytes on both success and a mid-upload failure (the size that
// actually left the dump, not a size the Uploader happens to report,
// which not every S3-compatible implementation reliably surfaces on
// error) without the Dumper or Uploader needing to know about
// store.BackupHistory at all. hash accumulates the same bytes, giving
// RunBackup a checksum alongside the size for free once the Uploader has
// read the stream to completion.
type countingReader struct {
	r    io.Reader
	hash hash.Hash
	n    int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.n += int64(n)
		c.hash.Write(p[:n]) //nolint:errcheck // hash.Hash.Write never returns an error, per its own documented contract
	}
	return n, err
}

var finishRetryDelays = []time.Duration{200 * time.Millisecond, time.Second, 3 * time.Second}

// FinishWithRetry repeats a write that ends a run, so a transient store error does not leave its row "running".
func FinishWithRetry(ctx context.Context, finish func() error) error {
	err := finish()
	for _, d := range finishRetryDelays {
		if err == nil {
			return nil
		}
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return err
		}
		err = finish()
	}
	return err
}

// dumpSealer returns the sealer for a target's database dumps, or nil when the
// target keeps raw dumps. It fails closed: a target that asks for encryption
// never silently gets a plaintext dump.
func (r *Runner) dumpSealer(ctx context.Context, targetID string) (*Sealer, error) {
	target, err := r.Store.GetBackupTarget(ctx, targetID)
	if err != nil {
		return nil, fmt.Errorf("read backup target %q to decide on encryption: %w", targetID, err)
	}
	if !target.EncryptDumps {
		return nil, nil
	}
	if r.Volume == nil || r.Volume.Sealer == nil || len(r.Volume.Sealer.Recipients) == 0 {
		return nil, ErrDumpEncryptionUnavailable
	}
	return r.Volume.Sealer, nil
}
