package main

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// newBaseBackupRunner builds the physical base backup runner shared by the
// manual trigger and the scheduler, with retention so a PITR-enabled
// database's WAL archive and base backups stay bounded.
func newBaseBackupRunner(db *store.DB, secretsManager *secrets.Manager, client *docker.Client, runner *backup.Runner, logger *slog.Logger) *backup.BaseBackupRunner {
	return &backup.BaseBackupRunner{
		Store:        db,
		Secrets:      secretsManager,
		BaseBackuper: &backup.ContainerBaseBackuper{Runtime: client},
		ByEngine: map[string]backup.BaseBackuper{
			store.EngineMySQL:   &backup.MySQLBaseBackuper{Runtime: client},
			store.EngineMariaDB: &backup.MySQLBaseBackuper{Runtime: client},
		},
		EngineOf:  databaseEngineOf(db),
		BinlogWAL: &backup.BinlogShipper{Runtime: client, Uploader: backup.S3Uploader{}, Lister: backup.S3Lister{}, Logger: logger},
		Uploader:  backup.S3Uploader{},
		Runtime:   client,
		WAL:       &backup.WALShipper{Runtime: client, Uploader: backup.S3Uploader{}, Lister: backup.S3Lister{}, Logger: logger},
		Maintainer: &backup.PITRMaintainer{
			Store:   db,
			Resolve: runner.ResolveDestination,
			Deleter: backup.S3Deleter{},
			Lister:  backup.S3Lister{},
			Runtime: client,
			Logger:  logger,
		},
	}
}

// databaseWALArchiveVolume mirrors internal/reconcile/database's volume name.
func databaseWALArchiveVolume(databaseName string) string {
	return "db-" + databaseName + "-wal-archive"
}

// newWALShipScheduler builds the periodic WAL shipper for local PITR-enabled
// Postgres databases.
func newWALShipScheduler(db *store.DB, client *docker.Client, runner *backup.Runner, isLocal func(nodeID string) bool, logger *slog.Logger) *backup.WALShipScheduler {
	return &backup.WALShipScheduler{
		Store:         db,
		Shipper:       &backup.WALShipper{Runtime: client, Uploader: backup.S3Uploader{}, Lister: backup.S3Lister{}, Logger: logger},
		BinlogShipper: &backup.BinlogShipper{Runtime: client, Uploader: backup.S3Uploader{}, Lister: backup.S3Lister{}, Logger: logger},
		OplogShipper: &backup.OplogShipper{Runtime: client, Uploader: backup.S3Uploader{}, Lister: backup.S3Lister{}, Deleter: backup.S3Deleter{},
			ChunkEntries: oplogChunkEntries(logger), ChunkTimeout: durationFromEnv("APP_PITR_OPLOG_CHUNK_TIMEOUT", 5*time.Minute, logger),
		},
		Resolve:       runner.ResolveDestination,
		ContainerName: func(name string) string { return "db-" + name },
		IsLocal:       isLocal,
		Logger:        logger,
	}
}

// defaultWALShipInterval bounds how much WAL is lost if the database host's
// disk dies: roughly one interval of writes.
const defaultWALShipInterval = time.Minute

// walShipInterval reads APP_PITR_WAL_SHIP_INTERVAL; 0 disables periodic shipping.
func walShipInterval(logger *slog.Logger) time.Duration {
	raw := os.Getenv("APP_PITR_WAL_SHIP_INTERVAL")
	if raw == "" {
		return defaultWALShipInterval
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		logger.Warn("invalid APP_PITR_WAL_SHIP_INTERVAL, using the default", slog.String("value", raw))
		return defaultWALShipInterval
	}
	return d
}

// newMajorUpgradeRunner builds the guarded Postgres major upgrade runner and
// settles any upgrade a previous run of the control plane left half done.
func newMajorUpgradeRunner(db *store.DB, client *docker.Client, nudge func(), logger *slog.Logger) *backup.MajorUpgradeRunner {
	r := &backup.MajorUpgradeRunner{
		Store:    db,
		Runtime:  client,
		Dumper:   &backup.ContainerDumper{Runtime: client},
		Restorer: &backup.ContainerRestorer{Runtime: client, Fences: db},
		Nudge:    nudge,
		Logger:   logger,
		Wait:     durationFromEnv("APP_MAJOR_UPGRADE_WAIT", 0, logger),
	}
	time.AfterFunc(15*time.Second, func() { r.RecoverInterrupted(context.Background()) })
	return r
}

// oplogChunkEntries reads the per chunk entry bound, zero meaning the built in default.
func oplogChunkEntries(logger *slog.Logger) int {
	raw := os.Getenv("APP_PITR_OPLOG_CHUNK_ENTRIES")
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		logger.Warn("invalid APP_PITR_OPLOG_CHUNK_ENTRIES, using the default", slog.String("value", raw))
		return 0
	}
	return n
}

// durationFromEnv parses a Go duration from env key, returning def when it is
// unset or invalid.
func durationFromEnv(key string, def time.Duration, logger *slog.Logger) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return def
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		logger.Warn("invalid duration in environment, using the default", slog.String("key", key), slog.String("value", raw))
		return def
	}
	return d
}

func databaseEngineOf(db *store.DB) func(ctx context.Context, name string) (string, error) {
	return func(ctx context.Context, name string) (string, error) {
		d, err := db.GetDesiredDatabase(ctx, name)
		if err != nil {
			return "", err
		}
		return d.Engine, nil
	}
}

// newMySQLPITRRunner builds the binlog replay restore for MySQL and MariaDB.
func newMySQLPITRRunner(db *store.DB, secretsManager *secrets.Manager, client *docker.Client, downloader backup.Downloader, logger *slog.Logger) *backup.MySQLPITRRunner {
	return &backup.MySQLPITRRunner{
		Store:      db,
		Secrets:    secretsManager,
		Downloader: downloader,
		Lister:     backup.S3Lister{},
		Restorer:   &backup.ContainerRestorer{Runtime: client, Fences: db},
		Shipper:    &backup.BinlogShipper{Runtime: client, Uploader: backup.S3Uploader{}, Lister: backup.S3Lister{}, Logger: logger},
		Runtime:    client,
	}
}
