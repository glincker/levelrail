package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// defaultRestoreProbeTimeout applies when no runtime setting source is wired.
const defaultRestoreProbeTimeout = 30 * time.Second

// defaultVolumeReportMaxFiles applies when no runtime setting source is wired; the setting default matches.
const defaultVolumeReportMaxFiles = 200000

// errChecksumMismatch marks a backup object that failed its recorded checksum.
var errChecksumMismatch = errors.New("backup checksum mismatch")

// checksumMismatchError keeps the user facing message while staying matchable.
type checksumMismatchError struct{ msg string }

func (e *checksumMismatchError) Error() string        { return e.msg }
func (e *checksumMismatchError) Is(target error) bool { return target == errChecksumMismatch }

// ErrReverifyBusy means a verification of this restore is already running.
var ErrReverifyBusy = errors.New("backup: a verification of this restore is already running")

// reverifyGuard admits one on-demand verification per restore at a time.
type reverifyGuard struct {
	mu      sync.Mutex
	running map[string]struct{}
}

func (g *reverifyGuard) tryAcquire(id string) (release func(), ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, busy := g.running[id]; busy {
		return nil, false
	}
	if g.running == nil {
		g.running = map[string]struct{}{}
	}
	g.running[id] = struct{}{}
	return func() {
		g.mu.Lock()
		delete(g.running, id)
		g.mu.Unlock()
	}, true
}

// StartReverify re-runs the probe for a finished database restore in the background.
// It returns ErrReverifyBusy at once when one is already running for historyID.
func (r *RestoreRunner) StartReverify(ctx context.Context, historyID, engine, containerName, backupID string) error {
	release, ok := r.reverify.tryAcquire(historyID)
	if !ok {
		return ErrReverifyBusy
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		defer release()
		r.recordVerification(ctx, historyID, engine, containerName, backupID, r.now(), nil)
	}()
	return nil
}

// ProbeResult is what a restored database reports about itself.
type ProbeResult struct {
	TableCount  int64
	RowEstimate int64
}

// RestoreProber counts user tables and estimated rows in a restored database.
// Engines without a probe return ErrProbeUnsupported.
type RestoreProber interface {
	Probe(ctx context.Context, engine, containerName string) (ProbeResult, error)
}

// ErrProbeUnsupported means the engine has no cheap table count.
var ErrProbeUnsupported = errors.New("backup: no restore probe for this engine")

// restoreVerdictInput is everything the verdict needs, so it stays testable without Docker.
type restoreVerdictInput struct {
	ChecksumRecorded bool
	ChecksumMismatch bool
	BackupSizeBytes  int64
	Probe            *ProbeResult
	ProbeErr         error
}

// judgeRestore turns the facts into pass or fail with a reason an operator can act on.
func judgeRestore(in restoreVerdictInput) (verdict, reason string) {
	// ref: 2af9b24b6c63
	switch {
	case in.ChecksumMismatch:
		return store.RestoreVerdictFail, "backup object checksum does not match the manifest"
	case in.ProbeErr != nil:
		return store.RestoreVerdictFail, "row probe failed: " + in.ProbeErr.Error()
	case in.Probe != nil && in.Probe.TableCount == 0 && in.BackupSizeBytes > 0:
		return store.RestoreVerdictFail, "restored database has no user tables but the backup is not empty"
	case in.Probe == nil && !in.ChecksumRecorded:
		return store.RestoreVerdictPass, "restore completed; no checksum was recorded and the engine has no row probe"
	case in.Probe == nil:
		return store.RestoreVerdictPass, "checksum matched; the engine has no row probe"
	case !in.ChecksumRecorded:
		return store.RestoreVerdictPass, "tables found; no checksum was recorded for this backup"
	}
	return store.RestoreVerdictPass, "checksum matched and tables found"
}

type restoreVerificationSaver interface {
	SaveRestoreVerification(ctx context.Context, v store.RestoreVerification) error
}

// recordVerification builds and saves the report for one finished database restore.
// Saving is best effort: a failed report never changes the restore outcome.
func (r *RestoreRunner) recordVerification(ctx context.Context, historyID, engine, containerName, backupID string, started time.Time, runErr error) {
	saver, ok := r.Store.(restoreVerificationSaver)
	if !ok {
		return
	}
	ctx = context.WithoutCancel(ctx)
	in := restoreVerdictInput{ChecksumMismatch: errors.Is(runErr, errChecksumMismatch)}
	if bh, err := r.Store.GetBackupHistory(ctx, backupID); err == nil {
		in.ChecksumRecorded = bh.ChecksumSHA256 != ""
		in.BackupSizeBytes = bh.SizeBytes
	}
	v := store.RestoreVerification{RestoreHistoryID: historyID, ChecksumState: store.RestoreChecksumUnchecked, TableCount: -1, RowEstimate: -1}
	switch {
	case in.ChecksumMismatch:
		v.ChecksumState = store.RestoreChecksumMismatch
	case in.ChecksumRecorded && runErr == nil:
		v.ChecksumState = store.RestoreChecksumMatched
	}
	switch {
	case runErr != nil && !in.ChecksumMismatch:
		v.Verdict, v.Reason = store.RestoreVerdictFail, "restore failed: "+runErr.Error()
	case runErr == nil && r.Prober != nil:
		pctx, cancel := context.WithTimeout(ctx, r.probeTimeout(ctx))
		res, err := r.Prober.Probe(pctx, engine, containerName)
		cancel()
		switch {
		case err == nil:
			in.Probe = &res
			v.TableCount, v.RowEstimate = res.TableCount, res.RowEstimate
		case !errors.Is(err, ErrProbeUnsupported):
			in.ProbeErr = err
		}
		v.Verdict, v.Reason = judgeRestore(in)
	default:
		v.Verdict, v.Reason = judgeRestore(in)
	}
	v.DurationMS = r.now().Sub(started).Milliseconds()
	v.CreatedAt = r.now().UTC().Format(time.RFC3339)
	_ = saver.SaveRestoreVerification(ctx, v)
}

func (r *RestoreRunner) probeTimeout(ctx context.Context) time.Duration {
	if r.ProbeTimeout != nil {
		if d := r.ProbeTimeout(ctx); d > 0 {
			return d
		}
	}
	return defaultRestoreProbeTimeout
}

// ContainerProber is the real RestoreProber, running the engine's own client in the container.
type ContainerProber struct {
	Runtime docker.Runtime
}

const postgresProbeSQL = `SELECT count(*), COALESCE(sum(n_live_tup), 0)::bigint FROM pg_stat_user_tables`

const mysqlProbeSQL = "SELECT COUNT(*), COALESCE(SUM(table_rows), 0) FROM information_schema.tables WHERE table_type = 'BASE TABLE' AND table_schema = DATABASE()"

var probeCmds = map[string][]string{
	store.EnginePostgres: {"sh", "-c", `exec psql --no-password -At -F ',' -U "$POSTGRES_USER" "$POSTGRES_USER" -c "` + postgresProbeSQL + `"`},
	store.EngineMySQL:    {"sh", "-c", `export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"; exec mysql -uroot -N -B "$MYSQL_DATABASE" -e "` + mysqlProbeSQL + `"`},
	store.EngineMariaDB:  {"sh", "-c", `export MYSQL_PWD="$MARIADB_ROOT_PASSWORD"; exec mariadb -uroot -N -B "$MARIADB_DATABASE" -e "` + mysqlProbeSQL + `"`},
}

// Probe implements RestoreProber.
func (p *ContainerProber) Probe(ctx context.Context, engine, containerName string) (ProbeResult, error) {
	cmd, ok := probeCmds[engine]
	if !ok {
		return ProbeResult{}, ErrProbeUnsupported
	}
	rc, err := p.Runtime.Exec(ctx, containerName, cmd)
	if err != nil {
		return ProbeResult{}, fmt.Errorf("probe %s in %q: %w", engine, containerName, err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(io.LimitReader(rc, 4096))
	if err != nil {
		return ProbeResult{}, fmt.Errorf("probe %s in %q: %w", engine, containerName, err)
	}
	return parseProbeOutput(string(out))
}

// parseProbeOutput reads "tables<sep>rows" where sep is a comma or a tab.
func parseProbeOutput(out string) (ProbeResult, error) {
	fields := strings.FieldsFunc(strings.TrimSpace(out), func(r rune) bool { return r == ',' || r == '\t' || r == '|' })
	if len(fields) != 2 {
		return ProbeResult{}, fmt.Errorf("unexpected probe output")
	}
	tables, err1 := strconv.ParseInt(strings.TrimSpace(fields[0]), 10, 64)
	rows, err2 := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64)
	if err1 != nil || err2 != nil {
		return ProbeResult{}, fmt.Errorf("unexpected probe output")
	}
	return ProbeResult{TableCount: tables, RowEstimate: rows}, nil
}
