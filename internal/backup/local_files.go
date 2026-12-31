package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/glincker/levelrail/internal/store"
)

// EnvLocalRoot names the one directory local backup targets may live under.
const EnvLocalRoot = "APP_BACKUP_LOCAL_ROOT"

// envDataDir is the control plane data directory; backups/ under it is the default local root.
const envDataDir = "APP_DATA_DIR"

// localDirMode keeps backup directories private to the control plane user.
const localDirMode = 0o700

// LocalEndpointScheme marks a destination that is a directory on the control plane host.
const LocalEndpointScheme = store.LocalEndpointScheme

// ErrLocalRootUnset means a local target was used but no confinement root is configured.
var ErrLocalRootUnset = errors.New("backup: local targets need " + EnvLocalRoot + " or " + envDataDir + " set to an absolute directory")

// ErrLocalPathEscapes means a local target path resolves outside the configured root.
var ErrLocalPathEscapes = errors.New("backup: local path leaves " + EnvLocalRoot)

// LocalRootFromEnv returns the confinement root: APP_BACKUP_LOCAL_ROOT when set,
// else backups/ under APP_DATA_DIR, else "" (also "" when the value is not absolute).
func LocalRootFromEnv(lookup func(string) (string, bool)) string {
	v, ok := lookup(EnvLocalRoot)
	v = strings.TrimSpace(v)
	if !ok || v == "" {
		d, dok := lookup(envDataDir)
		d = strings.TrimSpace(d)
		if !dok || !filepath.IsAbs(d) {
			return ""
		}
		return filepath.Join(filepath.Clean(d), "backups")
	}
	if !filepath.IsAbs(v) {
		return ""
	}
	return filepath.Clean(v)
}

var localRootSource atomic.Pointer[func() string]

// SetLocalRootSource makes the stored runtime setting the live root; the env path stays the fallback.
func SetLocalRootSource(f func() string) { localRootSource.Store(&f) }

// ResolvedLocalRoot returns the current confinement root, read per operation so a saved change applies without a restart.
func ResolvedLocalRoot() string {
	if f := localRootSource.Load(); f != nil {
		v := strings.TrimSpace((*f)())
		if filepath.IsAbs(v) {
			return filepath.Clean(v)
		}
		if v == "" {
			return LocalRootFromEnv(func(k string) (string, bool) {
				if k == EnvLocalRoot {
					return "", false
				}
				return os.LookupEnv(k)
			})
		}
		return ""
	}
	return LocalRootFromEnv(os.LookupEnv)
}

// root prefers the per-operation resolver over the fixed value.
func (r Routed) root() string {
	if r.LocalRootFn != nil {
		return r.LocalRootFn()
	}
	return r.LocalRoot
}

// IsLocal reports whether d is a host directory destination.
func (d Destination) IsLocal() bool { return strings.HasPrefix(d.Endpoint, LocalEndpointScheme) }

// CleanLocalPath validates a user supplied sub path: relative, no traversal.
func CleanLocalPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	c := filepath.Clean(p)
	if p == "" || c == "." || filepath.IsAbs(c) || c == ".." || strings.HasPrefix(c, ".."+string(filepath.Separator)) {
		return "", errors.New("local path must be a relative directory inside the backup root")
	}
	return c, nil
}

// localPath joins root, the target directory and key, refusing anything that
// leaves root, including through symlinks already on disk.
func (r Routed) localPath(d Destination, key string) (string, error) {
	root := r.root()
	if root == "" {
		return "", ErrLocalRootUnset
	}
	sub, err := CleanLocalPath(d.Bucket)
	if err != nil {
		return "", err
	}
	full := filepath.Join(root, sub, filepath.FromSlash(key))
	if !within(root, full) {
		return "", ErrLocalPathEscapes
	}
	// The default root is not created at install time, so make it before resolving it.
	if err := os.MkdirAll(root, localDirMode); err != nil {
		return "", fmt.Errorf("backup: local root %s cannot be created: %w", root, err)
	}
	root, eerr := filepath.EvalSymlinks(root)
	if eerr != nil {
		return "", fmt.Errorf("backup: local root %s cannot be resolved: %w", root, eerr)
	}
	if resolved, rerr := filepath.EvalSymlinks(deepestExisting(full)); rerr == nil && !within(root, resolved) {
		rel, relErr := filepath.Rel(root, deepestExisting(full))
		if relErr != nil {
			rel = sub
		}
		return "", fmt.Errorf("%w %s: %s resolves outside it", ErrLocalPathEscapes, root, rel)
	}
	return full, nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func deepestExisting(p string) string {
	for {
		if _, err := os.Lstat(p); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

func (r Routed) localUpload(dest Destination, key string, rd io.Reader) error {
	p, err := r.localPath(dest, key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), localDirMode); err != nil {
		return fmt.Errorf("backup: local upload: %w", err)
	}
	// Same floor as other backup writes, so a full disk fails fast instead of mid-stream.
	if err := guardLocalSpace(filepath.Dir(p)); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".upload-*")
	if err != nil {
		return fmt.Errorf("backup: local upload: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := io.Copy(tmp, rd); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("backup: local upload: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("backup: local upload: %w", err)
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return fmt.Errorf("backup: local upload: %w", err)
	}
	return nil
}

func (r Routed) localDownload(dest Destination, key string) (io.ReadCloser, error) {
	p, err := r.localPath(dest, key)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p) //nolint:gosec // p is confined to the local root by localPath
	if err != nil {
		return nil, fmt.Errorf("backup: local download: %w", err)
	}
	return f, nil
}

func (r Routed) localDelete(dest Destination, key string) error {
	p, err := r.localPath(dest, key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("backup: local delete: %w", err)
	}
	return nil
}

func (r Routed) localList(dest Destination, prefix string) ([]RemoteObject, error) {
	base, err := r.localPath(dest, "")
	if err != nil {
		return nil, err
	}
	var out []RemoteObject
	werr := filepath.WalkDir(base, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if e.IsDir() || strings.HasPrefix(e.Name(), ".upload-") {
			return nil
		}
		rel, rerr := filepath.Rel(base, p)
		if rerr != nil {
			return rerr
		}
		key := filepath.ToSlash(rel)
		if !strings.HasPrefix(key, prefix) {
			return nil
		}
		info, ierr := e.Info()
		if ierr != nil {
			return ierr
		}
		out = append(out, RemoteObject{Key: key, Size: info.Size()})
		return nil
	})
	if werr != nil {
		return nil, fmt.Errorf("backup: local list: %w", werr)
	}
	return out, nil
}

// localTest writes, reads back and removes a probe file, waiting no longer than ctx allows.
func (r Routed) localTest(ctx context.Context, dest Destination) error {
	return boundedLocal(ctx, "test:"+r.root()+"|"+dest.Bucket, func() error { return r.localRoundTrip(ctx, dest) })
}

// localCheck only reads the target folder; a folder not created yet is fine.
func (r Routed) localCheck(ctx context.Context, dest Destination) error {
	return boundedLocal(ctx, "check:"+r.root()+"|"+dest.Bucket, func() error {
		dir, err := r.localPath(dest, "")
		if err != nil {
			return err
		}
		f, err := os.Open(dir) //nolint:gosec // confined by localPath
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("backup: check local path: %w", err)
		}
		defer func() { _ = f.Close() }()
		if _, err := f.Readdirnames(1); err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("backup: check local path: %w", err)
		}
		return nil
	})
}

type localCall struct {
	done chan struct{}
	err  error
}

var localCalls = struct {
	sync.Mutex
	running map[string]*localCall
}{running: map[string]*localCall{}}

// boundedLocal stops waiting when ctx ends, since a dead mount ignores it. A key has at most one call
// outstanding, later callers wait on that one.
func boundedLocal(ctx context.Context, key string, fn func() error) error {
	localCalls.Lock()
	c := localCalls.running[key]
	if c == nil {
		c = &localCall{done: make(chan struct{})}
		localCalls.running[key] = c
		go func() {
			c.err = fn()
			localCalls.Lock()
			delete(localCalls.running, key)
			localCalls.Unlock()
			close(c.done)
		}()
	}
	localCalls.Unlock()
	select {
	case <-c.done:
		return c.err
	case <-ctx.Done():
		return fmt.Errorf("backup: local path did not answer: %w", ctx.Err())
	}
}

func (r Routed) localRoundTrip(ctx context.Context, dest Destination) error {
	suffix, err := randomSuffix()
	if err != nil {
		return err
	}
	probe := ".probe-local-" + suffix
	remove, cleanup := probeRemover(ctx, func(context.Context) error { return r.localDelete(dest, probe) })
	defer cleanup()
	if err := r.localUpload(dest, probe, strings.NewReader("ok")); err != nil {
		return err
	}
	rc, err := r.localDownload(dest, probe)
	if err != nil {
		return err
	}
	b, rerr := io.ReadAll(rc)
	_ = rc.Close()
	if rerr != nil || string(b) != "ok" {
		return errors.New("backup: test local path: object read back did not match what was written")
	}
	if err := remove(); err != nil {
		return err
	}
	if dir, derr := r.localPath(dest, probe); derr == nil {
		if free, ok := freeBytes(filepath.Dir(dir)); ok {
			slog.Info("backup: local target test passed", slog.String("path", dest.Bucket), slog.Uint64("free_bytes", free))
		}
	}
	return nil
}
