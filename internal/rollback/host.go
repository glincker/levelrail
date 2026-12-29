package rollback

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/store"
)

const maxBackupOptions = 10

// backupSchemas remembers each backup's schema version by path, checksum, size
// and modification time, so a rollback plan reads an unchanged backup only once.
var backupSchemas sync.Map

type backupKey struct {
	path, sum string
	size      int64
	modTime   int64
}

// ListBackups returns the newest local control plane backups with their schema
// versions (-1 when a file cannot be read or failed its last verification). It
// does not check integrity: that happens before a backup is restored.
func ListBackups(ctx context.Context, dataDir string) ([]BackupOption, error) {
	infos, err := cpbackup.NewManager(nil, dataDir).List()
	if err != nil {
		return nil, fmt.Errorf("list control plane backups: %w", err)
	}
	if len(infos) > maxBackupOptions {
		infos = infos[:maxBackupOptions]
	}
	out := make([]BackupOption, 0, len(infos))
	for _, in := range infos {
		v := -1
		if in.VerifiedOK == nil || *in.VerifiedOK {
			v = cachedSchemaVersion(ctx, filepath.Join(dataDir, cpbackup.DirName, in.Name), in.SHA256)
		}
		out = append(out, BackupOption{Name: in.Name, CreatedAt: in.CreatedAt, SchemaVersion: v})
	}
	return out, nil
}

func cachedSchemaVersion(ctx context.Context, path, sum string) int {
	fi, err := os.Stat(path)
	if err != nil {
		return -1
	}
	key := backupKey{path: path, sum: sum, size: fi.Size(), modTime: fi.ModTime().UnixNano()}
	if v, ok := backupSchemas.Load(key); ok {
		if n, ok := v.(int); ok {
			return n
		}
	}
	n, err := readSchemaVersion(ctx, path)
	if err != nil {
		return -1
	}
	backupSchemas.Store(key, n)
	return n
}

func readSchemaVersion(ctx context.Context, path string) (int, error) {
	sdb, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = sdb.Close() }()
	var v int
	if err := sdb.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v); err != nil {
		return 0, fmt.Errorf("read schema version of %s: %w", path, err)
	}
	return v, nil
}

func checkIntegrity(ctx context.Context, path string) error {
	sdb, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = sdb.Close() }()
	var result string
	if err := sdb.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("integrity check %s: %w", path, err)
	}
	if result != "ok" {
		return fmt.Errorf("integrity check %s failed: %s", path, result)
	}
	return nil
}

// DBSchemaVersion reads the schema version of the database file read-only.
// It never migrates, so it is safe against a database newer or older than
// the running binary.
func DBSchemaVersion(ctx context.Context, dbPath string) (int, error) {
	v, err := store.InspectSnapshot(ctx, dbPath)
	if err != nil {
		return -1, fmt.Errorf("read database schema version: %w", err)
	}
	return v, nil
}

var dbSideFiles = []string{"-wal", "-shm"}

// ErrPrepareBackup means the copy of a backup could not be made ready. The live database was not touched.
var ErrPrepareBackup = errors.New("prepare backup")

// SwapInBackup checks the integrity of backupPath, prepares a copy of it, moves the live database (and its
// WAL files) aside under a timestamped name and renames the copy into place.
// It returns the aside path for UndoSwap.
func SwapInBackup(dbPath, backupPath string, now time.Time) (string, error) {
	return swapIn(dbPath, now, func(staged string) error {
		// The plan skips this check, so it must run before a backup replaces the database.
		if err := checkIntegrity(context.Background(), backupPath); err != nil {
			return err
		}
		return store.StageRestored(context.Background(), backupPath, staged, now)
	})
}

// SwapInBackupAsIs is SwapInBackup with a plain copy, for when the backup is sound but the edits a
// restore makes to its copy fail. The caller must hold the after restore marker.
func SwapInBackupAsIs(dbPath, backupPath string, now time.Time) (string, error) {
	return swapIn(dbPath, now, func(staged string) error { return store.StageCopy(backupPath, staged) })
}

func swapIn(dbPath string, now time.Time, stage func(staged string) error) (string, error) {
	staged := dbPath + ".restoring"
	if err := stage(staged); err != nil {
		return "", fmt.Errorf("%w: %w", ErrPrepareBackup, err)
	}
	defer func() { _ = os.Remove(staged) }()
	aside := dbPath + ".before-rollback-" + now.UTC().Format("20060102T150405Z")
	if err := os.Rename(dbPath, aside); err != nil {
		return "", fmt.Errorf("move current database aside: %w", err)
	}
	for _, s := range dbSideFiles {
		if err := os.Rename(dbPath+s, aside+s); err != nil && !os.IsNotExist(err) {
			return "", errors.Join(fmt.Errorf("move %s aside: %w", s, err), UndoSwap(dbPath, aside))
		}
	}
	if err := os.Rename(staged, dbPath); err != nil {
		return "", errors.Join(fmt.Errorf("put backup in place: %w", err), UndoSwap(dbPath, aside))
	}
	return aside, nil
}

// UndoSwap puts the database kept by SwapInBackup back in place.
func UndoSwap(dbPath, aside string) error {
	// Without a database in place, a side file there still belongs to the one kept aside.
	if _, err := os.Lstat(dbPath); !os.IsNotExist(err) {
		_ = os.Remove(dbPath)
		for _, s := range dbSideFiles {
			_ = os.Remove(dbPath + s)
		}
	}
	if err := os.Rename(aside, dbPath); err != nil {
		return fmt.Errorf("put previous database back: %w", err)
	}
	for _, s := range dbSideFiles {
		if err := os.Rename(aside+s, dbPath+s); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("put %s back: %w", s, err)
		}
	}
	return nil
}

// WaitHealthy polls base+"/healthz" and base+"/readyz" until both return 2xx
// or timeout passes.
func WaitHealthy(ctx context.Context, base string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last error
	for {
		last = probe(ctx, base+"/healthz")
		if last == nil {
			last = probe(ctx, base+"/readyz")
		}
		if last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("not healthy within %s: %w", timeout, last)
		case <-time.After(time.Second):
		}
	}
}

func probe(ctx context.Context, url string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s returned %d", url, resp.StatusCode)
	}
	return nil
}

// WriteAudit inserts one audit_log row straight into the database file,
// without running migrations: the host process may be newer than the schema
// it just rolled back to, and opening the store would migrate it forward.
func WriteAudit(ctx context.Context, dbPath, actor, path string, now time.Time) error {
	id, err := store.NewAuditEntryID()
	if err != nil {
		return err
	}
	sdb, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return fmt.Errorf("open database for audit: %w", err)
	}
	defer func() { _ = sdb.Close() }()
	_, err = sdb.ExecContext(ctx, `
		INSERT INTO audit_log (id, actor_type, actor_id, actor_name, ability, method, path, status_code, remote_addr, created_at, client_kind)
		VALUES (?, 'system', 'host-cli', ?, 'root', 'HOST', ?, 200, 'local', ?, 'system')`,
		id, actor, path, store.FormatAuditTime(now))
	if err != nil {
		return fmt.Errorf("write audit entry: %w", err)
	}
	return nil
}
