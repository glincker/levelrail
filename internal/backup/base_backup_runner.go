package backup

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// BaseBackupHistoryStore is the store surface BaseBackupRunner needs,
// narrowed the same way HistoryStore is for the logical-dump direction
// (runner.go).
type BaseBackupHistoryStore interface {
	TargetGetter
	StartBaseBackupHistory(ctx context.Context, h store.BaseBackupHistory) error
	FinishBaseBackupHistory(ctx context.Context, id, status string, sizeBytes int64, lsn, errMsg, finishedAt string) error
}

// BaseBackupRunner ties a BaseBackuper and an Uploader to store and
// internal/secrets, the physical-backup counterpart of Runner
// (runner.go): the only piece in this package that knows how a base
// backup attempt gets recorded and how a target's live credentials get
// resolved.
type BaseBackupRunner struct {
	Store        BaseBackupHistoryStore
	Secrets      SecretsResolver
	BaseBackuper BaseBackuper
	Uploader     Uploader
	// Runtime, if set, backs StartLSN's best-effort diagnostic lookup
	// (base_backup.go). nil is valid: RunBaseBackup simply records an
	// empty LSN, the same "optional capability" shape this package
	// already uses for Runner.VolumeArchiver.
	Runtime Runtime
	// Maintainer, if set, prunes old base backups and archived WAL after each
	// successful base backup. Failures are logged, never returned: the new
	// backup already succeeded.
	Maintainer BaseBackupMaintainer
	// WAL, when set, ships the local WAL archive to the target right after a
	// successful base backup, so the bucket holds what a restore replays.
	WAL WALShipping
	// ByEngine and EngineOf route MySQL and MariaDB databases to their own
	// base backuper and binlog shipper; a nil EngineOf means every database is Postgres.
	ByEngine  map[string]BaseBackuper
	BinlogWAL WALShipping
	EngineOf  func(ctx context.Context, databaseName string) (string, error)
	// WorkDir/Now match Runner's own identically-named fields exactly
	// (runner.go's own doc comments for each apply here unchanged).
	WorkDir string
	Now     func() time.Time
}

func (r *BaseBackupRunner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// RunBaseBackup takes a physical base backup of databaseName (running in
// containerName) and uploads it to targetID, recording the attempt in
// store.BaseBackupHistory throughout: the same running-then-succeeded-
// or-failed lifecycle RunBackup (runner.go) already establishes for a
// logical dump, applied to a physical one. historyID is minted by the
// caller, the same "generate the ID before the first write" convention
// RunBackup's own doc comment describes; expected to run in a goroutine
// the caller has already detached.
func (r *BaseBackupRunner) RunBaseBackup(ctx context.Context, historyID, databaseName, containerName, targetID string) error {
	defer claimBackup(databaseName)()
	if err := checkDiskSpace(resolveWorkDir(r.WorkDir)); err != nil {
		return err
	}

	startedAt := r.now()
	objectKey := fmt.Sprintf("%s/base-%s.tar", databaseName, startedAt.UTC().Format("20060102T150405Z"))

	if err := r.Store.StartBaseBackupHistory(ctx, store.BaseBackupHistory{
		ID:           historyID,
		DatabaseName: databaseName,
		TargetID:     targetID,
		ObjectKey:    objectKey,
		StartedAt:    startedAt.UTC().Format(time.RFC3339),
	}); err != nil {
		return fmt.Errorf("backup: start base backup history %q: %w", historyID, err)
	}

	engine := r.engine(ctx, databaseName)
	mysqlFamily := engine == store.EngineMySQL || engine == store.EngineMariaDB
	lsn := ""
	if r.Runtime != nil && !mysqlFamily {
		lsn = StartLSN(ctx, r.Runtime, containerName)
	}

	size, position, runErr := r.runBaseBackupAndUpload(ctx, engine, containerName, targetID, objectKey)
	if mysqlFamily {
		lsn = position
		if runErr == nil && lsn == "" {
			runErr = fmt.Errorf("mysql base backup for %q recorded no binlog position: is point-in-time restore enabled and the binlog on?", databaseName)
		}
	}

	status := store.BackupStatusSucceeded
	errMsg := ""
	if runErr != nil {
		status = store.BackupStatusFailed
		errMsg = runErr.Error()
	}
	finishedAt := r.now().UTC().Format(time.RFC3339)
	if err := r.Store.FinishBaseBackupHistory(ctx, historyID, status, size, lsn, errMsg, finishedAt); err != nil {
		return fmt.Errorf("backup: finish base backup history %q: %w", historyID, err)
	}
	if runErr == nil && r.shipperFor(engine) != nil && r.Runtime != nil {
		if err := r.shipWAL(ctx, engine, databaseName, containerName, targetID); err != nil {
			slog.Warn("backup: wal shipping after base backup failed", slog.String("database", databaseName), slog.String("error", err.Error()))
		}
	}
	if runErr == nil && r.Maintainer != nil {
		if err := r.Maintainer.Prune(ctx, databaseName, containerName); err != nil {
			slog.Warn("backup: base backup maintenance failed", slog.String("database", databaseName), slog.String("error", err.Error()))
		}
	}
	return runErr
}

// BaseBackupMaintainer is the retention hook PITRMaintainer implements.
type BaseBackupMaintainer interface {
	Prune(ctx context.Context, databaseName, containerName string) error
}

func (r *BaseBackupRunner) engine(ctx context.Context, databaseName string) string {
	if r.EngineOf == nil {
		return store.EnginePostgres
	}
	engine, err := r.EngineOf(ctx, databaseName)
	if err != nil {
		return store.EnginePostgres
	}
	return engine
}

func (r *BaseBackupRunner) shipperFor(engine string) WALShipping {
	if engine == store.EngineMySQL || engine == store.EngineMariaDB {
		return r.BinlogWAL
	}
	return r.WAL
}

func (r *BaseBackupRunner) runBaseBackupAndUpload(ctx context.Context, engine, containerName, targetID, objectKey string) (size int64, position string, err error) {
	dest, err := resolveTargetDestination(ctx, r.Store, r.Secrets, targetID)
	if err != nil {
		return 0, "", err
	}

	backuper := r.BaseBackuper
	if b, ok := r.ByEngine[engine]; ok {
		backuper = b
	}
	tar, err := backuper.BaseBackup(ctx, containerName)
	if err != nil {
		return 0, "", fmt.Errorf("base backup container %q: %w", containerName, err)
	}
	defer func() {
		_ = tar.Close()
	}()

	counted := &countingReader{r: tar, hash: sha256.New()}
	if err := r.Uploader.Upload(ctx, dest, objectKey, counted, -1); err != nil {
		return counted.n, "", fmt.Errorf("upload base backup for container %q to target %q: %w", containerName, targetID, err)
	}
	if p, ok := tar.(interface{ Position() string }); ok {
		position = p.Position()
	}
	return counted.n, position, nil
}

// WALShipping is the WALShipper surface BaseBackupRunner and the ship
// scheduler need.
type WALShipping interface {
	Ship(ctx context.Context, dest Destination, databaseName, containerName string) (int, error)
}

// shipWAL forces the current segment into the archive first: the base backup
// is only restorable once the WAL written during it is archived too.
func (r *BaseBackupRunner) shipWAL(ctx context.Context, engine, databaseName, containerName, targetID string) error {
	// BinlogShipper rotates the binlog itself, so only Postgres needs the explicit switch.
	if engine != store.EngineMySQL && engine != store.EngineMariaDB {
		if _, err := RecoverableWindowEnd(ctx, r.Runtime, containerName); err != nil {
			return err
		}
	}
	dest, err := resolveTargetDestination(ctx, r.Store, r.Secrets, targetID)
	if err != nil {
		return err
	}
	root, err := walRoot(ctx, r.Store, databaseName)
	if err != nil {
		return err
	}
	_, err = r.shipperFor(engine).Ship(ctx, dest, root, containerName)
	return err
}
