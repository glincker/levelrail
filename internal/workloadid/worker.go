package workloadid

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/oidc"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// refreshFraction is how much of a token's lifetime passes before it is replaced.
const refreshFraction = 0.8

// Issuer mints a token; *oidc.Manager satisfies it.
type Issuer interface {
	IssueToken(ctx context.Context, req oidc.TokenRequest) (string, error)
}

// Source reads what the worker needs to build claims.
type Source interface {
	ListEnabledWorkloadIdentities(ctx context.Context) ([]store.AppWorkloadIdentity, error)
	GetAppWorkloadIdentity(ctx context.Context, app string) (store.AppWorkloadIdentity, error)
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	GetProject(ctx context.Context, id string) (store.Project, error)
	GetEnvironment(ctx context.Context, id string) (store.Environment, error)
}

// Settings is the runtime settings view the worker reads.
type Settings interface {
	Duration(ctx context.Context, key string) time.Duration
	String(ctx context.Context, key string) string
}

// LateIssuer lets the worker start before the OIDC manager exists; tokens fail clearly until Set.
type LateIssuer struct{ p atomic.Pointer[Issuer] }

// Set installs the real issuer.
func (l *LateIssuer) Set(i Issuer) { l.p.Store(&i) }

// IssueToken delegates to the installed issuer.
func (l *LateIssuer) IssueToken(ctx context.Context, req oidc.TokenRequest) (string, error) {
	// ref: 0e91db940d96
	i := l.p.Load()
	if i == nil {
		return "", errors.New("no OIDC issuer is configured on this install")
	}
	return (*i).IssueToken(ctx, req)
}

type issued struct {
	at  time.Time
	ttl time.Duration
	gid int
}

// containerGID returns the numeric group of a "uid:gid" container user, or 0 when the
// user is a name, has no group or runs as root; those keep owner-only token files.
func containerGID(user string) int {
	uid, gid, ok := strings.Cut(strings.TrimSpace(user), ":")
	if !ok {
		return 0
	}
	if _, err := strconv.ParseUint(uid, 10, 32); err != nil {
		return 0
	}
	g, err := strconv.ParseUint(gid, 10, 32)
	if err != nil || g == 0 {
		return 0
	}
	return int(g)
}

// Worker keeps each enabled app's token files fresh under Root.
type Worker struct {
	Root     string
	Issuer   Issuer
	Source   Source
	Settings Settings
	Logger   *slog.Logger
	Now      func() time.Time

	mu     sync.Mutex
	issued map[string]issued
}

// Dir is the host directory holding app's token files.
func (w *Worker) Dir(app string) string { return filepath.Join(w.Root, filepath.Base(app)) }

// ContainerPath is where the directory appears inside the container.
func (w *Worker) ContainerPath(ctx context.Context) string {
	return w.Settings.String(ctx, runtimesettings.KeyIdentityMountPath)
}

// Mount makes sure app has fresh token files and returns the bind mount, ok false when identity is off for it.
func (w *Worker) Mount(ctx context.Context, app string) (hostDir, containerDir string, ok bool, err error) {
	wi, err := w.Source.GetAppWorkloadIdentity(ctx, app)
	if err != nil || !wi.Enabled || len(wi.Audiences) == 0 {
		return "", "", false, err
	}
	if err := w.syncApp(ctx, wi); err != nil {
		return "", "", false, err
	}
	return w.Dir(app), w.ContainerPath(ctx), true, nil
}

// Run refreshes tokens until ctx ends. It schedules ticks on a timer and returns at once.
func (w *Worker) Run(ctx context.Context) {
	footprint.AfterVar(ctx, 0, func(ctx context.Context) time.Duration {
		return w.Settings.Duration(ctx, runtimesettings.KeyIdentityRefreshInterval)
	}, w.Sync)
}

// Sync refreshes every enabled app and removes files of apps that turned identity off.
func (w *Worker) Sync(ctx context.Context) {
	list, err := w.Source.ListEnabledWorkloadIdentities(ctx)
	if err != nil {
		w.Logger.Warn("workload identity: list failed", slog.String("error", err.Error()))
		return
	}
	keep := map[string]bool{}
	for _, wi := range list {
		keep[wi.App] = true
		if err := w.syncApp(ctx, wi); err != nil {
			w.Logger.Warn("workload identity: refresh failed", slog.String("app", wi.App), slog.String("error", err.Error()))
		}
	}
	w.prune(keep)
}

func (w *Worker) ttl(ctx context.Context, wi store.AppWorkloadIdentity) time.Duration {
	if wi.TTLSeconds > 0 {
		return time.Duration(wi.TTLSeconds) * time.Second
	}
	return w.Settings.Duration(ctx, runtimesettings.KeyIdentityTokenTTL)
}

func (w *Worker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Worker) syncApp(ctx context.Context, wi store.AppWorkloadIdentity) error {
	if len(wi.Audiences) == 0 {
		return nil
	}
	svc, err := w.Source.GetDesiredService(ctx, wi.App)
	if err != nil {
		return err
	}
	project, env := w.names(ctx, svc)
	dir := w.Dir(wi.App)
	gid := containerGID(svc.User)
	if err := w.prepareDir(dir, gid); err != nil {
		return err
	}
	ttl := w.ttl(ctx, wi)
	for _, aud := range wi.Audiences {
		path := filepath.Join(dir, FileName(aud))
		key := wi.App + "\x00" + aud
		if !w.due(key, path, ttl, gid) {
			continue
		}
		tok, err := w.Issuer.IssueToken(ctx, oidc.TokenRequest{
			Audience: aud, Subject: Subject(project, wi.App), App: wi.App,
			Project: project, Environment: env, Node: svc.NodeID, TTL: ttl,
		})
		if err != nil {
			return fmt.Errorf("workload identity: mint for %q: %w", wi.App, err)
		}
		grouped, err := writeAtomic(path, tok, gid)
		if err != nil {
			return err
		}
		if gid > 0 && !grouped {
			w.Logger.Warn("workload identity: could not share token with container group", slog.String("app", wi.App))
		}
		w.mu.Lock()
		w.issued[key] = issued{at: w.now(), ttl: ttl, gid: gid}
		w.mu.Unlock()
	}
	return nil
}

// prepareDir makes the app's token directory 0750 with the container group, or 0700 without one.
func (w *Worker) prepareDir(dir string, gid int) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("workload identity: create dir: %w", err)
	}
	mode := os.FileMode(0o700)
	if gid > 0 && os.Chown(dir, -1, gid) == nil {
		mode = 0o750
	}
	if err := os.Chmod(dir, mode); err != nil {
		return fmt.Errorf("workload identity: secure dir: %w", err)
	}
	return nil
}

func (w *Worker) due(key, path string, ttl time.Duration, gid int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.issued == nil {
		w.issued = map[string]issued{}
	}
	got, ok := w.issued[key]
	if !ok || got.ttl != ttl || got.gid != gid {
		return true
	}
	if _, err := os.Stat(path); err != nil {
		return true
	}
	return !w.now().Before(got.at.Add(time.Duration(float64(ttl) * refreshFraction)))
}

func (w *Worker) names(ctx context.Context, svc *store.DesiredService) (project, env string) {
	if svc.ProjectID != "" {
		if p, err := w.Source.GetProject(ctx, svc.ProjectID); err == nil {
			project = p.Name
		}
	}
	if svc.EnvironmentID != "" {
		if e, err := w.Source.GetEnvironment(ctx, svc.EnvironmentID); err == nil {
			env = e.Name
		}
	}
	return project, env
}

func (w *Worker) prune(keep map[string]bool) {
	entries, err := os.ReadDir(w.Root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && !keep[e.Name()] {
			_ = os.RemoveAll(filepath.Join(w.Root, e.Name()))
		}
	}
}

// writeAtomic replaces path in one rename so a reader never sees half a token. The file is 0640
// with group gid when that group could be set, otherwise 0600; never world readable.
func writeAtomic(path, content string, gid int) (grouped bool, err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tok-*")
	if err != nil {
		return false, fmt.Errorf("workload identity: write token: %w", err)
	}
	name := tmp.Name()
	mode := os.FileMode(0o600)
	if gid > 0 && tmp.Chown(-1, gid) == nil {
		mode, grouped = 0o640, true
	}
	err = tmp.Chmod(mode)
	if err == nil {
		_, err = tmp.WriteString(content)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		_ = os.Remove(name)
		return false, fmt.Errorf("workload identity: write token: %w", err)
	}
	return grouped, nil
}
