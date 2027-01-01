package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

var (
	// ErrSqliteTooLarge means the database plus its WAL exceeds the caller's cap.
	ErrSqliteTooLarge = errors.New("backup: sqlite database exceeds the size cap")
	// ErrSqliteChanged means an unlocked read raced a writer, so the output must be discarded.
	ErrSqliteChanged = errors.New("backup: sqlite database changed during an unlocked copy")
)

// SqliteCopyLimits are required per copy; both must be positive.
type SqliteCopyLimits struct {
	MaxBytes int64
	Timeout  time.Duration
}

// SqliteCopyResult reports one tick. Skipped means nothing changed and nothing was written.
type SqliteCopyResult struct {
	Skipped bool
	Bytes   int64
}

// SqliteContinuousCopier keeps one read-only helper per volume on this node
// and copies a SQLite database only when it or its WAL changed.
type SqliteContinuousCopier struct {
	Runtime docker.Runtime
	// Node names the daemon behind Runtime; a change replaces the helper.
	Node string

	mu      sync.Mutex
	volumes map[string]*sqliteVolume
}

type sqliteVolume struct {
	mu     sync.Mutex
	helper string
	// rt and node are where helper runs, which is where it must be removed.
	rt   docker.Runtime
	node string
	seen map[string]string
}

const (
	// No service name may hold an underscore, so the prefix is never a user app.
	sqliteCopyPrefix = "sqlitecopy_helper"
	sqliteCopyLabel  = "backup.sqlite-copy-helper"

	sqliteInstallScript = "apk add --no-cache sqlite >/dev/null"

	// Byte 18 of the header is 2 for a WAL database.
	sqliteStatScript = `stat -c 'db %s %i %y' "$1" || exit 1
if [ -e "$1-wal" ]; then stat -c 'wal %s %i %y' "$1-wal"; fi
echo "mode $(od -An -tu1 -j18 -N1 "$1" | tr -d ' ')"`

	// A cleanly closed WAL database has no -shm to create on a read-only
	// mount, so only that case is reopened as immutable.
	sqliteCopyScript = `out=/tmp/c.db
rm -f "$out"
trap 'rm -f "$out"' EXIT
if ! sqlite3 -cmd '.timeout 5000' "$1" "VACUUM INTO '$out'"; then
  [ ! -e "$1-wal" ] && [ "$(od -An -tu1 -j18 -N1 "$1" | tr -d ' ')" = 2 ] || exit 1
  rm -f "$out"
  sqlite3 "$2" "VACUUM INTO '$out'" || exit 1
fi
cat "$out"`
)

// Copy writes a consistent copy of volumeName/relPath to dst when it changed
// since the last successful copy. On error the caller discards what dst got.
func (c *SqliteContinuousCopier) Copy(ctx context.Context, volumeName, relPath string, limits SqliteCopyLimits, dst io.Writer) (SqliteCopyResult, error) {
	// ref: 3ec455173e3a
	var res SqliteCopyResult
	if err := ValidateSqlitePath(relPath); err != nil {
		return res, err
	}
	if limits.MaxBytes <= 0 || limits.Timeout <= 0 {
		return res, fmt.Errorf("backup: sqlite copy limits must be positive")
	}
	v := c.volume(volumeName)
	v.mu.Lock()
	defer v.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, limits.Timeout)
	defer cancel()

	res, err := c.copyLocked(ctx, v, volumeName, path.Clean(relPath), limits.MaxBytes, dst)
	if err != nil {
		// A failed command leaves the helper usable; anything else may not.
		var exit *docker.ExecExitError
		if ctx.Err() != nil || (!errors.As(err, &exit) && !errors.Is(err, ErrSqliteTooLarge) && !errors.Is(err, ErrSqliteChanged)) {
			c.drop(v)
		}
		return res, fmt.Errorf("backup: copy sqlite %q in volume %q: %w", relPath, volumeName, err)
	}
	return res, nil
}

func (c *SqliteContinuousCopier) copyLocked(ctx context.Context, v *sqliteVolume, volumeName, relPath string, maxBytes int64, dst io.Writer) (SqliteCopyResult, error) {
	var res SqliteCopyResult
	if err := c.ensureHelper(ctx, v, volumeName); err != nil {
		return res, err
	}
	src := path.Join(volumeMountPath, relPath)

	before, err := c.stat(ctx, v.helper, src)
	if err != nil {
		return res, err
	}
	if v.seen[relPath] == before {
		res.Skipped = true
		return res, nil
	}
	size, hasWAL, walMode := parseSqliteStat(before)
	if size > maxBytes {
		return res, fmt.Errorf("%w: %d bytes over %d", ErrSqliteTooLarge, size, maxBytes)
	}

	immutable := (&url.URL{Scheme: "file", Path: src, RawQuery: "immutable=1"}).String()
	res.Bytes, err = c.exec(ctx, v.helper, []string{"sh", "-c", sqliteCopyScript, "sh", src, immutable}, dst)
	if err != nil {
		return res, err
	}
	if walMode && !hasWAL {
		after, err := c.stat(ctx, v.helper, src)
		if err != nil {
			return res, err
		}
		if after != before {
			return res, ErrSqliteChanged
		}
	}
	v.seen[relPath] = before
	return res, nil
}

// Forget makes the next Copy write the database again, for a copy the caller could not store.
func (c *SqliteContinuousCopier) Forget(volumeName, relPath string) {
	v := c.volume(volumeName)
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.seen, path.Clean(relPath))
}

// Close removes every helper this copier started.
func (c *SqliteContinuousCopier) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, v := range c.volumes {
		v.mu.Lock()
		c.drop(v)
		v.mu.Unlock()
	}
}

// helperIDs lists the helpers this copier holds.
func (c *SqliteContinuousCopier) helperIDs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, v := range c.volumes {
		v.mu.Lock()
		out = append(out, v.helper)
		v.mu.Unlock()
	}
	return out
}

func (c *SqliteContinuousCopier) volume(name string) *sqliteVolume {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.volumes == nil {
		c.volumes = map[string]*sqliteVolume{}
	}
	if c.volumes[name] == nil {
		c.volumes[name] = &sqliteVolume{seen: map[string]string{}}
	}
	return c.volumes[name]
}

func (c *SqliteContinuousCopier) ensureHelper(ctx context.Context, v *sqliteVolume, volumeName string) error {
	if v.helper != "" {
		if v.node == c.Node {
			return nil
		}
		c.drop(v)
		clear(v.seen)
	}
	// The network stays on because sqlite is installed after start.
	ctx = withHelperHardening(ctx, func(s *docker.ContainerSpec) {
		s.Labels = map[string]string{sqliteCopyLabel: "true"}
		// Only caps inside the guard profile: apk needs them, DAC_OVERRIDE reads any owner's file.
		s.CapDrop = []string{"ALL"}
		s.CapAdd = []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "SETGID", "SETUID"}
		s.PidsLimit = transferHelperPids
		s.Resources = &docker.Resources{MemoryBytes: transferHelperMemory, SwapMemoryBytes: transferHelperMemory}
	})
	id, err := createVolumeHelper(ctx, c.Runtime, volumeName, sqliteCopyPrefix, true)
	if err != nil {
		return err
	}
	v.helper, v.rt, v.node = id, c.Runtime, c.Node
	if _, err := c.exec(ctx, id, []string{"sh", "-c", sqliteInstallScript}, io.Discard); err != nil {
		c.drop(v)
		return fmt.Errorf("install sqlite: %w", err)
	}
	return nil
}

func (c *SqliteContinuousCopier) drop(v *sqliteVolume) {
	if v.helper == "" {
		return
	}
	// The caller's context may be the one that just expired.
	_ = docker.RemoveDetached(context.Background(), v.rt, v.helper)
	v.helper = ""
}

func (c *SqliteContinuousCopier) stat(ctx context.Context, id, src string) (string, error) {
	var out strings.Builder
	if _, err := c.exec(ctx, id, []string{"sh", "-c", sqliteStatScript, "sh", src}, &out); err != nil {
		return "", err
	}
	return out.String(), nil
}

func (c *SqliteContinuousCopier) exec(ctx context.Context, id string, cmd []string, dst io.Writer) (int64, error) {
	rc, err := c.Runtime.Exec(ctx, id, cmd)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rc.Close() }()
	// A hung exec stream ignores ctx, so closing is what unblocks the read.
	stop := context.AfterFunc(ctx, func() { _ = rc.Close() })
	defer stop()
	n, err := io.Copy(dst, rc)
	if ctx.Err() != nil {
		return n, ctx.Err()
	}
	return n, err
}

func parseSqliteStat(out string) (size int64, hasWAL, walMode bool) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "db", "wal":
			n, _ := strconv.ParseInt(f[1], 10, 64)
			size += n
			hasWAL = hasWAL || f[0] == "wal"
		case "mode":
			walMode = f[1] == "2"
		}
	}
	return size, hasWAL, walMode
}
