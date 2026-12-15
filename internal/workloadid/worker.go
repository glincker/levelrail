package workloadid

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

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
	i := l.p.Load()
	if i == nil {
		return "", errors.New("no OIDC issuer is configured on this install")
	}
	return (*i).IssueToken(ctx, req)
}

type issued struct {
	at  time.Time
	ttl time.Duration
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

// Run refreshes tokens until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	for {
		w.Sync(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(w.Settings.Duration(ctx, runtimesettings.KeyIdentityRefreshInterval)):
		}
	}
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
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("workload identity: create dir: %w", err)
	}
	ttl := w.ttl(ctx, wi)
	for _, aud := range wi.Audiences {
		path := filepath.Join(dir, FileName(aud))
		key := wi.App + "\x00" + aud
		if !w.due(key, path, ttl) {
			continue
		}
		tok, err := w.Issuer.IssueToken(ctx, oidc.TokenRequest{
			Audience: aud, Subject: Subject(project, wi.App), App: wi.App,
			Project: project, Environment: env, Node: svc.NodeID, TTL: ttl,
		})
		if err != nil {
			return fmt.Errorf("workload identity: mint for %q: %w", wi.App, err)
		}
		if err := writeAtomic(path, tok); err != nil {
			return err
		}
		w.mu.Lock()
		w.issued[key] = issued{at: w.now(), ttl: ttl}
		w.mu.Unlock()
	}
	return nil
}

func (w *Worker) due(key, path string, ttl time.Duration) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.issued == nil {
		w.issued = map[string]issued{}
	}
	got, ok := w.issued[key]
	if !ok || got.ttl != ttl {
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

// writeAtomic replaces path with 0600 content in one rename so a reader never sees half a token.
func writeAtomic(path, content string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tok-*")
	if err != nil {
		return fmt.Errorf("workload identity: write token: %w", err)
	}
	name := tmp.Name()
	err = tmp.Chmod(0o600)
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
		return fmt.Errorf("workload identity: write token: %w", err)
	}
	return nil
}
