package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// envSecretOverlap returns the sorted keys present both as plain env and as a declared secret.
func envSecretOverlap(env map[string]string, secretNames []string) []string {
	var out []string
	for _, k := range secretNames {
		if _, ok := env[k]; ok && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// newEnvSecretOverlap lists overlaps a write would add. Overlaps the app
// already had are left alone so an old dual copy never blocks an unrelated save.
func newEnvSecretOverlap(env map[string]string, secretNames []string, oldEnv map[string]string, oldSecretNames []string) []string {
	had := envSecretOverlap(oldEnv, oldSecretNames)
	var out []string
	for _, k := range envSecretOverlap(env, secretNames) {
		if !slices.Contains(had, k) {
			out = append(out, k)
		}
	}
	return out
}

func dualCopyMessage(keys []string) string {
	return strings.Join(keys, ", ") + " would exist as both a plain variable and a secret; keep one: use apps secrets set to replace the plain copy, or apps secrets delete first"
}

// doctorCheckEnvDualCopy counts keys held in both plain env and secrets. It names no app, since any reader sees it.
func (rt *Router) doctorCheckEnvDualCopy(ctx context.Context) doctorCheckResource {
	const code, name = "env_dual_copy", "Plain and secret variables"
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: fmt.Sprintf("could not list apps: %s", err)}
	}
	count := 0
	for _, s := range svcs {
		count += len(envSecretOverlap(s.Env, store.SecretEnvNames(s.SecretEnv)))
	}
	if count == 0 {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "no key is stored as both a plain variable and a secret"}
	}
	msg := fmt.Sprintf("%d variable(s) are stored as both plain and secret: run levelrail-cli fixes preview %s to see the ones you can read", count, fixit.DualCopyFixID)
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn, Message: msg, DocsPath: "/environment-and-secrets"}
}

// dualCopyBlocked says why the plain copy of key must stay, or "" when the secret can stand alone.
func (rt *Router) dualCopyBlocked(ctx context.Context, app, key string) (string, error) {
	p, err := rt.appLock(ctx, app)
	if err != nil {
		return "", fmt.Errorf("check app protection %q: %w", app, err)
	}
	if p != nil {
		return "the app is protected", nil
	}
	if rt.secrets == nil {
		return "secrets are not configured on this control plane", nil
	}
	if err := secrets.AppNamespace(app); err != nil {
		return "", fmt.Errorf("list secret keys: %w", err)
	}
	stored, err := rt.secrets.ListKeys(ctx, app)
	if err != nil {
		return "", fmt.Errorf("list secret keys %q: %w", app, err)
	}
	if !slices.ContainsFunc(stored, func(k store.SecretKeyInfo) bool { return k.Key == key }) {
		return "the secret has no stored value, so the plain copy is the only one", nil
	}
	return "", nil
}

func (rt *Router) listDualCopies(ctx context.Context) ([]fixit.DualCopy, error) {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var out []fixit.DualCopy
	for _, s := range svcs {
		for _, k := range envSecretOverlap(s.Env, store.SecretEnvNames(s.SecretEnv)) {
			blocked, err := rt.dualCopyBlocked(ctx, s.Name, k)
			if err != nil {
				return nil, err
			}
			out = append(out, fixit.DualCopy{App: s.Name, Key: k, Blocked: blocked})
		}
	}
	return out, nil
}

// removeDualCopyLogged keeps the detail in the server log, since the fix result names no app.
func (rt *Router) removeDualCopyLogged(ctx context.Context, c fixit.DualCopy, actor string) error {
	err := rt.removeDualCopy(ctx, c, actor)
	if err != nil {
		rt.logger.Warn("api: dual copy fix: remove failed", slog.String("name", c.App), slog.String("key", c.Key), slog.String("error", err.Error()))
	}
	return err
}

// removeDualCopy rechecks under the app lock, then drops only the plain copy.
func (rt *Router) removeDualCopy(ctx context.Context, c fixit.DualCopy, actor string) error {
	remover, ok := rt.apps.(plainEnvKeyRemover)
	if !ok {
		return fixit.ErrCannotFixHere
	}
	defer lockAppName(c.App)()
	svc, err := rt.apps.GetDesiredService(ctx, c.App)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	if !slices.Contains(envSecretOverlap(svc.Env, store.SecretEnvNames(svc.SecretEnv)), c.Key) {
		return nil
	}
	blocked, err := rt.dualCopyBlocked(ctx, c.App, c.Key)
	if err != nil {
		return err
	}
	if blocked != "" {
		return fmt.Errorf("plain copy kept, %s: %w", blocked, fixit.ErrCannotFixHere)
	}
	if err := rt.forgetComposeVariables(ctx, *svc, c.Key); err != nil {
		return fmt.Errorf("clear saved compose values: %w", err)
	}
	removed, err := remover.RemoveServicePlainEnvKey(ctx, c.App, c.Key)
	if err != nil {
		return fmt.Errorf("remove plain copy: %w", err)
	}
	if !removed {
		return nil
	}
	if events := rt.appEvents(); events != nil {
		e := store.AppEvent{AppName: c.App, Kind: store.AppEventSecretChange, Keys: []string{c.Key}, Title: "Plain variable removed, secret kept: " + c.Key, Actor: actor}
		if err := events.AddAppEvent(ctx, e); err != nil {
			rt.logger.Error("api: record app event failed", slog.String("error", err.Error()), slog.String("name", c.App))
		}
	}
	rt.nudgeReconciler()
	rt.changes.Publish(changeApps, c.App)
	return nil
}

type dualCopyViewerKey struct{}

// withDualCopyViewer lets the fix name only apps this caller may read; on error it names nothing.
func (rt *Router) withDualCopyViewer(ctx context.Context, r *http.Request) context.Context {
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: dual copy fix: app visibility failed", slog.String("error", err.Error()))
		return ctx
	}
	return context.WithValue(ctx, dualCopyViewerKey{}, canSee)
}

func (rt *Router) dualCopyFix() fixit.Fix {
	return fixit.DualCopyFix(fixit.DualCopyDeps{
		List: rt.listDualCopies,
		Visible: func(ctx context.Context) func(string) bool {
			see, _ := ctx.Value(dualCopyViewerKey{}).(func(string) bool)
			return see
		},
		Remove: rt.removeDualCopyLogged,
	})
}
