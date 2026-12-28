package backup

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/extdb"
	"github.com/glincker/levelrail/internal/mysqlssl"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

const (
	envExternalDumpTimeout     = "APP_EXTERNAL_DB_BACKUP_TIMEOUT"
	defaultExternalDumpTimeout = 2 * time.Hour
	externalScratchPrefix      = "extcheck-"
	externalScratchDB          = "extcheck"
	externalFailedRunsKept     = 10
)

// Restore test outcomes of an external database backup.
const (
	ExternalTestRunning = "running"
	ExternalTestPassed  = "passed"
	ExternalTestFailed  = "failed"
)

// ErrExternalBackupBusy means a run or restore test of this database is already going.
var ErrExternalBackupBusy = errors.New("backup: a backup or restore test of this database is already running")

// ExternalDBStore is the persistence external database backups need.
type ExternalDBStore interface {
	GetExternalDatabase(ctx context.Context, name string) (*store.ExternalDatabase, error)
	ListExternalDatabaseBackups(ctx context.Context) ([]store.ExternalDatabaseBackup, error)
	StartExternalDatabaseBackupRun(ctx context.Context, r store.ExternalDatabaseBackupRun) error
	FinishExternalDatabaseBackupRun(ctx context.Context, r store.ExternalDatabaseBackupRun) error
	SetExternalDatabaseBackupTest(ctx context.Context, id, status, detail, testedAt string) error
	ListExternalDatabaseBackupRuns(ctx context.Context, name string, limit int) ([]store.ExternalDatabaseBackupRun, error)
	DeleteExternalDatabaseBackupRun(ctx context.Context, id string) error
}

// ExternalDBRunner dumps registered databases from a helper container and proves
// dumps restore into a throwaway server. It never writes to the source.
type ExternalDBRunner struct {
	Runner     *Runner
	Store      ExternalDBStore
	Passwords  extdb.PasswordSource
	Runtimes   func(nodeID string) (docker.Runtime, error)
	Deleter    Deleter
	Downloader Downloader
	Identities []age.Identity
	// Scratch and ScratchRestorer serve restore tests on this server.
	Scratch         docker.Runtime
	ScratchRestorer Restorer
	Logger          *slog.Logger
	Now             func() time.Time

	mu   sync.Mutex
	busy map[string]bool
	next map[string]externalArm
}

type externalArm struct {
	expr string
	at   time.Time
}

func (e *ExternalDBRunner) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *ExternalDBRunner) log() *slog.Logger {
	if e.Logger != nil {
		return e.Logger
	}
	return slog.Default()
}

func (e *ExternalDBRunner) acquire(name string) (func(), error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.busy == nil {
		e.busy = map[string]bool{}
	}
	if e.busy[name] {
		return nil, ErrExternalBackupBusy
	}
	e.busy[name] = true
	return func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		delete(e.busy, name)
	}, nil
}

func externalDumpTimeout() time.Duration {
	if d, err := time.ParseDuration(os.Getenv(envExternalDumpTimeout)); err == nil && d > 0 {
		return d
	}
	return defaultExternalDumpTimeout
}

// NewExternalRunID returns a new external backup run id.
func NewExternalRunID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("backup: generate external run id: %w", err)
	}
	return "xbr_" + hex.EncodeToString(buf), nil
}

// ExternalDumpScript is the client command that writes a dump of an external database to stdout.
// Connection details and the password come from the helper environment.
func ExternalDumpScript(engine string) (string, error) {
	switch engine {
	case store.EnginePostgres:
		return `exec pg_dump --no-password --no-owner --no-privileges`, nil
	case store.EngineMySQL, store.EngineMariaDB:
		bin, extra := `$(command -v mysqldump || command -v mariadb-dump)`, `--set-gtid-purged=OFF`
		if engine == store.EngineMariaDB {
			bin, extra = `$(command -v mariadb-dump || command -v mysqldump)`, ``
		}
		return mysqlssl.Case(engine == store.EngineMariaDB) + "\nexec \"" + bin + `" --protocol=tcp -h"$EXT_HOST" -P"$EXT_PORT" -u"$EXT_USER" $SSL --single-transaction --routines --events --no-tablespaces ` + extra + ` "$EXT_DB"`, nil
	case store.EngineMongoDB:
		// The password goes through a private file: arguments are readable by every process of the host.
		return `f=$(mktemp) || exit 1; trap 'rm -f "$f"' EXIT
printf "password: '%s'\n" "$(printf %s "$EXT_PASSWORD" | sed "s/'/''/g")" > "$f" || exit 1
if [ "$EXT_SRV" = 1 ]; then set -- --uri "mongodb+srv://$EXT_HOST/"; else set -- --host "$EXT_HOST" --port "$EXT_PORT"; fi
if [ -n "$EXT_USER" ]; then set -- "$@" --username "$EXT_USER" --config "$f" --authenticationDatabase "${EXT_AUTHDB:-admin}"; fi
case "$EXT_TLS" in require) set -- "$@" --ssl --sslAllowInvalidCertificates;; verify-ca) set -- "$@" --ssl --sslAllowInvalidHostnames;; verify-full) set -- "$@" --ssl;; esac
if [ -n "$EXT_DB" ]; then set -- "$@" --db "$EXT_DB"; fi
mongodump "$@" --archive`, nil
	case store.EngineRedis:
		return `set -- -h "$EXT_HOST" -p "$EXT_PORT"
if [ -n "$EXT_USER" ]; then set -- "$@" --user "$EXT_USER"; fi
case "$EXT_TLS" in require) set -- "$@" --tls --insecure;; verify-ca|verify-full) set -- "$@" --tls --cacertdir /etc/ssl/certs;; esac
f=$(mktemp) || exit 1; trap 'rm -f "$f"' EXIT
redis-cli "$@" --rdb "$f" >&2 && cat "$f"`, nil
	}
	return "", fmt.Errorf("backup: %s external databases cannot be backed up", engine)
}

var serverVersionRe = map[string]*regexp.Regexp{
	store.EnginePostgres: regexp.MustCompile(`PostgreSQL (\d+)`),
	store.EngineMariaDB:  regexp.MustCompile(`^(\d+\.\d+)\.\d+-MariaDB`),
}

// serverVersion picks a client image tag matching the server, empty for the default.
func serverVersion(engine, probed string) string {
	re := serverVersionRe[engine]
	if re == nil {
		return ""
	}
	if m := re.FindStringSubmatch(probed); m != nil {
		return m[1]
	}
	return ""
}

// Run dumps name to targetID and records the attempt under runID, then applies retention.
func (e *ExternalDBRunner) Run(ctx context.Context, runID, name, targetID string) error {
	release, err := e.acquire(name)
	if err != nil {
		return err
	}
	defer release()
	rec, err := e.Store.GetExternalDatabase(ctx, name)
	if err != nil {
		return fmt.Errorf("backup: external database %q: %w", name, err)
	}
	ctx, cancel := context.WithTimeout(ctx, externalDumpTimeout())
	defer cancel()

	started := e.now().UTC()
	run := store.ExternalDatabaseBackupRun{ID: runID, Name: name, TargetID: targetID, StartedAt: started.Format(time.RFC3339)}
	sealer, runErr := e.Runner.dumpSealer(ctx, targetID)
	if runErr == nil {
		run.Codec = sealer.Codec()
		run.ObjectKey = fmt.Sprintf("external/%s/%s-%s-%s.dump%s", name, name, started.Format("20060102T150405Z"), runID, CodecSuffix(run.Codec))
	}
	if err := e.Store.StartExternalDatabaseBackupRun(ctx, run); err != nil {
		return fmt.Errorf("backup: start external run %q: %w", runID, err)
	}
	if runErr == nil {
		runErr = checkDiskSpace(resolveWorkDir(e.Runner.WorkDir))
	}
	if runErr == nil {
		runErr = e.dump(ctx, rec, &run, sealer)
	}
	run.Status = store.BackupStatusSucceeded
	if runErr != nil {
		run.Status, run.Error = store.BackupStatusFailed, runErr.Error()
	}
	run.FinishedAt = e.now().UTC().Format(time.RFC3339)
	if err := FinishWithRetry(ctx, func() error {
		return e.Store.FinishExternalDatabaseBackupRun(context.WithoutCancel(ctx), run)
	}); err != nil {
		return fmt.Errorf("backup: finish external run %q: %w", runID, err)
	}
	if runErr == nil {
		e.prune(context.WithoutCancel(ctx), name)
	}
	return runErr
}

func (e *ExternalDBRunner) dump(ctx context.Context, rec *store.ExternalDatabase, run *store.ExternalDatabaseBackupRun, sealer *Sealer) error {
	conn, err := extdb.ConnFromRecord(ctx, *rec, e.Passwords)
	if err != nil {
		return err
	}
	if err := conn.CheckResolved(ctx, extdb.PolicyFromEnv(), nil); err != nil {
		return fmt.Errorf("backup: %s", conn.Scrub(err.Error()))
	}
	script, err := ExternalDumpScript(conn.Engine)
	if err != nil {
		return err
	}
	if (conn.Engine == store.EngineMySQL || conn.Engine == store.EngineMariaDB) && conn.Database == "" {
		return errors.New("backup: set a database name on the connection before backing it up")
	}
	runtime, err := e.Runtimes(rec.NodeID)
	if err != nil {
		return fmt.Errorf("backup: runtime for node %q: %w", rec.NodeID, err)
	}
	probe := (&extdb.Prober{Runtime: runtime, Logger: e.Logger}).Probe(ctx, rec.Name, conn)
	run.EngineVersion = serverVersion(conn.Engine, probe.Version)

	helper := &extdb.Helper{Runtime: runtime, Logger: e.Logger, TTL: externalDumpTimeout()}
	if run.EngineVersion != "" {
		helper.Image = database.ImageRef(conn.Engine, run.EngineVersion)
	}
	id, remove, err := helper.Start(ctx, rec.Name+"-backup", conn)
	if err != nil {
		return err
	}
	defer remove()
	dest, err := e.Runner.ResolveDestination(ctx, run.TargetID)
	if err != nil {
		return err
	}
	out, err := runtime.Exec(ctx, id, []string{"sh", "-c", script})
	if err != nil {
		return fmt.Errorf("backup: dump: %s", conn.Scrub(err.Error()))
	}
	defer func() { _ = out.Close() }()

	var in io.Reader = &cancelReader{ctx: ctx, r: out}
	if sealer != nil {
		sealed := sealer.Seal(in)
		defer func() { _ = sealed.Close() }()
		in = sealed
	}
	counted := &countingReader{r: in, hash: sha256.New()}
	if err := e.Runner.Uploader.Upload(ctx, dest, run.ObjectKey, counted, -1); err != nil {
		run.SizeBytes = counted.n
		return fmt.Errorf("backup: upload: %s", conn.Scrub(err.Error()))
	}
	run.SizeBytes, run.Checksum = counted.n, hex.EncodeToString(counted.hash.Sum(nil))
	return nil
}

// prune applies the schedule's count and age rules. The newest good backup always stays.
func (e *ExternalDBRunner) prune(ctx context.Context, name string) {
	schedules, err := e.Store.ListExternalDatabaseBackups(ctx)
	if err != nil {
		e.log().Warn("backup: external retention skipped", slog.String("database", name), slog.String("error", err.Error()))
		return
	}
	var rule store.ExternalDatabaseBackup
	for _, s := range schedules {
		if s.Name == name {
			rule = s
		}
	}
	runs, err := e.Store.ListExternalDatabaseBackupRuns(ctx, name, 0)
	if err != nil {
		e.log().Warn("backup: external retention skipped", slog.String("database", name), slog.String("error", err.Error()))
		return
	}
	good, failed := 0, 0
	for _, r := range runs {
		drop := false
		switch r.Status {
		case store.BackupStatusSucceeded:
			good++
			old := false
			if at, perr := time.Parse(time.RFC3339, r.StartedAt); perr == nil && rule.RetainDays > 0 {
				old = e.now().Sub(at) > time.Duration(rule.RetainDays)*24*time.Hour
			}
			drop = good > 1 && ((rule.Retain > 0 && good > rule.Retain) || old)
		case store.BackupStatusFailed:
			failed++
			drop = failed > externalFailedRunsKept
		}
		if drop {
			e.drop(ctx, r)
		}
	}
}

func (e *ExternalDBRunner) drop(ctx context.Context, r store.ExternalDatabaseBackupRun) {
	if r.Status == store.BackupStatusSucceeded && r.ObjectKey != "" {
		if e.Deleter == nil {
			return
		}
		dest, err := e.Runner.ResolveDestination(ctx, r.TargetID)
		if err == nil {
			err = e.Deleter.Delete(ctx, dest, r.ObjectKey)
		}
		if err != nil {
			// The row stays so the object is still accounted for and retried next time.
			e.log().Warn("backup: external retention delete failed", slog.String("database", r.Name), slog.String("error", err.Error()))
			return
		}
	}
	if err := e.Store.DeleteExternalDatabaseBackupRun(ctx, r.ID); err != nil {
		e.log().Warn("backup: external retention row delete failed", slog.String("database", r.Name), slog.String("error", err.Error()))
	}
}

// RestoreTest restores one stored dump into a throwaway server and counts what arrived.
func (e *ExternalDBRunner) RestoreTest(ctx context.Context, run store.ExternalDatabaseBackupRun) error {
	release, err := e.acquire(run.Name)
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, externalDumpTimeout())
	defer cancel()
	record := func(status, detail string) {
		at := e.now().UTC().Format(time.RFC3339)
		if serr := e.Store.SetExternalDatabaseBackupTest(context.WithoutCancel(ctx), run.ID, status, detail, at); serr != nil {
			e.log().Warn("backup: external restore test not recorded", slog.String("id", run.ID), slog.String("error", serr.Error()))
		}
	}
	record(ExternalTestRunning, "")
	detail, err := e.restoreTest(ctx, run)
	if err != nil {
		record(ExternalTestFailed, lastLine(strings.TrimSpace(err.Error())))
		return err
	}
	record(ExternalTestPassed, detail)
	return nil
}

func (e *ExternalDBRunner) restoreTest(ctx context.Context, run store.ExternalDatabaseBackupRun) (detail string, err error) {
	if e.Scratch == nil || e.ScratchRestorer == nil || e.Downloader == nil {
		return "", errors.New("restore tests are not configured on this server")
	}
	rec, err := e.Store.GetExternalDatabase(ctx, run.Name)
	if err != nil {
		return "", fmt.Errorf("look up database: %w", err)
	}
	dest, err := e.Runner.ResolveDestination(ctx, run.TargetID)
	if err != nil {
		return "", err
	}
	body, err := e.Downloader.Download(ctx, dest, run.ObjectKey)
	if err != nil {
		return "", fmt.Errorf("download backup: %w", err)
	}
	defer func() { _ = body.Close() }()
	hashed := &countingReader{r: body, hash: sha256.New()}
	var src io.Reader = hashed
	if run.Codec != "" {
		plain, perr := OpenSealed(hashed, run.Codec, e.Identities)
		if perr != nil {
			return "", perr
		}
		defer func() { _ = plain.Close() }()
		src = plain
	}

	drill := &DrillRunner{Runtime: e.Scratch, ImageFor: database.ImageRef}
	name := externalScratchPrefix + strings.TrimPrefix(run.ID, "xbr_")
	spec := drill.scratchSpec(name, rec.Engine, run.EngineVersion, externalScratchDB)
	drill.hardenScratch(&spec)
	id, err := e.Scratch.Create(ctx, spec)
	if err != nil {
		return "", fmt.Errorf("create throwaway %s server: %w", rec.Engine, err)
	}
	defer func() {
		if rerr := removeScratch(context.WithoutCancel(ctx), e.Scratch, id); rerr != nil && err == nil {
			err = fmt.Errorf("restored, but the throwaway container %q could not be removed: %w", name, rerr)
		}
	}()
	if err := e.Scratch.Start(ctx, id); err != nil {
		return "", fmt.Errorf("start throwaway %s server: %w", rec.Engine, err)
	}
	if err := drill.waitScratchReady(ctx, rec.Engine, name); err != nil {
		return "", fmt.Errorf("throwaway server not ready: %w", err)
	}
	if err := e.ScratchRestorer.Restore(ctx, rec.Engine, name, src); err != nil {
		return "", fmt.Errorf("restore into throwaway server: %w", err)
	}
	if _, err := io.Copy(io.Discard, hashed); err != nil {
		return "", fmt.Errorf("read rest of stored object: %w", err)
	}
	if got := hex.EncodeToString(hashed.hash.Sum(nil)); run.Checksum != "" && got != run.Checksum {
		return "", errors.New("the stored object does not match its checksum")
	}
	count, err := drill.countContent(ctx, name, rec.Engine)
	if err != nil {
		return "", fmt.Errorf("query restored database: %w", err)
	}
	return fmt.Sprintf("restored, %d objects found", count), nil
}

// Tick starts every due schedule. The first sight of a schedule only arms it.
func (e *ExternalDBRunner) Tick(ctx context.Context) error {
	schedules, err := e.Store.ListExternalDatabaseBackups(ctx)
	if err != nil {
		return fmt.Errorf("backup: list external schedules: %w", err)
	}
	if e.next == nil {
		e.next = map[string]externalArm{}
	}
	var errs []error
	for _, s := range schedules {
		if s.Paused {
			delete(e.next, s.Name)
			continue
		}
		sched, perr := cronexpr.Parse(s.Schedule)
		loc, zerr := cronexpr.LoadZone(s.Timezone)
		if perr != nil || zerr != nil {
			e.log().Warn("backup: invalid external backup schedule, skipping", slog.String("database", s.Name))
			continue
		}
		now := e.now()
		expr := zonedExpr(s.Schedule, s.Timezone)
		armed, known := e.next[s.Name]
		due := known && armed.expr == expr && !armed.at.IsZero() && cronexpr.Due(armed.at, now)
		if !known || armed.expr != expr || due {
			e.next[s.Name] = externalArm{expr: expr, at: cronexpr.NextIn(sched, now, loc)}
		}
		if !due {
			continue
		}
		id, err := NewExternalRunID()
		if err == nil {
			err = e.Run(ctx, id, s.Name, s.TargetID)
		}
		if err != nil && !errors.Is(err, ErrExternalBackupBusy) {
			errs = append(errs, fmt.Errorf("external database %q: %w", s.Name, err))
		}
	}
	return errors.Join(errs...)
}

// SweepScratch removes throwaway containers a crashed restore test left behind.
func (e *ExternalDBRunner) SweepScratch(ctx context.Context) {
	if e.Scratch == nil {
		return
	}
	list, err := e.Scratch.ListByPrefix(ctx, externalScratchPrefix)
	if err != nil {
		e.log().Warn("backup: list external restore test containers failed", slog.String("error", err.Error()))
		return
	}
	for _, c := range list {
		if isDrillScratch(c) {
			_ = removeScratch(ctx, e.Scratch, c.ID)
		}
	}
}
