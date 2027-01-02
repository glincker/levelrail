package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/appwizard"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// nextActionsKeyEnv is the variable Next.js reads for the Server Actions key.
const nextActionsKeyEnv = "NEXT_SERVER_ACTIONS_ENCRYPTION_KEY"

// nextActionsMinMajor is the first Next.js version with encrypted action closures.
const nextActionsMinMajor = 14

const nextDetectFileCap = 256 << 10

// ensureNextActionsKey stores a random Server Actions key once for an app the
// wizard detected as Next.js and marks it a runtime-only secret on req. It
// never touches a build: secrets are not passed to builds.
func (rt *Router) ensureNextActionsKey(ctx context.Context, req *deploy.Request, name, framework string) {
	if !strings.EqualFold(strings.TrimSpace(framework), "Next.js") || rt.secrets == nil {
		return
	}
	// A nil settings service is a unit-test router: the default (on) applies.
	if rt.runtimeSettings != nil && !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyNextjsGenerateActionsKey) {
		return
	}
	if _, set := req.Service.Env[nextActionsKeyEnv]; set {
		return
	}
	if !nextMajorAtLeast(req.SourceDir, req.Service.Build.BaseDirectory, nextActionsMinMajor) {
		return
	}
	if secrets.AppNamespace(name) != nil {
		return
	}
	unlock := lockAppName(name)
	defer unlock()
	// A build finishing after the app was deleted must not leave a secret a same-name app inherits.
	var svc store.DesiredService
	if rt.apps != nil {
		cur, err := rt.apps.GetDesiredService(ctx, name)
		if err != nil || cur == nil {
			return
		}
		svc = *cur
	}
	shared, sharedErr := rt.sharedEnvKeyState(ctx, svc, nextActionsKeyEnv)
	if shared {
		return
	}
	exists, err := rt.secrets.Exists(ctx, name, nextActionsKeyEnv)
	if err != nil {
		rt.logger.Warn("api: next.js actions key check failed", slog.String("name", name), slog.String("error", err.Error()))
		return
	}
	if !exists {
		if sharedErr != nil {
			rt.logger.Warn("api: next.js actions key skipped, shared variables unreadable", slog.String("name", name), slog.String("error", sharedErr.Error()))
			return
		}
		raw := make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, raw); err != nil {
			rt.logger.Warn("api: next.js actions key generation failed", slog.String("name", name))
			return
		}
		// The secrets API does not take the app name lock, so a concurrent manual set can still race this check.
		if err := rt.secrets.SetValueGuarded(ctx, name, nextActionsKeyEnv, base64.StdEncoding.EncodeToString(raw), false); err != nil {
			rt.logger.Warn("api: next.js actions key store failed", slog.String("name", name), slog.String("error", err.Error()))
			return
		}
		rt.auditNextActionsKey(ctx, name)
	} else if sharedErr != nil && !slices.ContainsFunc(svc.SecretEnv, func(ref store.SecretEnvRef) bool { return ref.Name == nextActionsKeyEnv }) {
		// A shared value may own the name, so do not newly shadow it with the app key.
		return
	}
	if req.Service.Env == nil {
		req.Service.Env = map[string]spec.EnvVar{}
	}
	req.Service.Env[nextActionsKeyEnv] = spec.EnvVar{Secret: true}
}

// nextMajorAtLeast reads the app directory's top level and asks the wizard
// detector for the Next.js major version.
func nextMajorAtLeast(sourceDir, baseDir string, least int) bool {
	dir := filepath.Join(sourceDir, filepath.Clean("/"+baseDir))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		paths = append(paths, e.Name())
	}
	read := func(p string) (string, bool) {
		f, err := os.Open(filepath.Join(dir, filepath.Base(p))) //nolint:gosec // names come from ReadDir of the build checkout
		if err != nil {
			return "", false
		}
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(io.LimitReader(f, nextDetectFileCap))
		return string(b), err == nil
	}
	d := appwizard.Detect(appwizard.Input{Paths: paths, Read: read})
	return d.Next != nil && d.Next.Major >= least
}

// sharedEnvHasKey is sharedEnvKeyState for callers that only report: unreadable counts as unset.
func (rt *Router) sharedEnvHasKey(ctx context.Context, svc store.DesiredService, key string) bool {
	ok, _ := rt.sharedEnvKeyState(ctx, svc, key)
	return ok
}

// sharedEnvKeyState reports whether the organization, project or environment
// tier already defines key; an error means it cannot tell.
func (rt *Router) sharedEnvKeyState(ctx context.Context, svc store.DesiredService, key string) (bool, error) {
	type varsFn = func(context.Context, string) (map[string]string, error)
	type keysFn = func(context.Context, string) ([]string, error)
	has := func(vars varsFn, secretKeys keysFn, id string) (bool, error) {
		v, err := vars(ctx, id)
		if err != nil {
			return false, err
		}
		if _, ok := v[key]; ok {
			return true, nil
		}
		k, err := secretKeys(ctx, id)
		if err != nil {
			return false, err
		}
		return slices.Contains(k, key), nil
	}
	if svc.ProjectID != "" && rt.projects != nil {
		p, err := rt.projects.GetProject(ctx, svc.ProjectID)
		if err != nil && !errors.Is(err, store.ErrProjectNotFound) {
			return false, err
		}
		if err == nil && p.OrgID != "" && rt.organizations != nil {
			if ok, err := has(rt.organizations.ListOrganizationEnvVars, rt.organizations.ListOrganizationSecretEnvKeys, p.OrgID); ok || err != nil {
				return ok, err
			}
		}
		if ok, err := has(rt.projects.ListProjectEnvVars, rt.projects.ListProjectSecretEnvKeys, svc.ProjectID); ok || err != nil {
			return ok, err
		}
	}
	if svc.EnvironmentID != "" && rt.environments != nil {
		return has(rt.environments.ListEnvironmentEnvVars, rt.environments.ListEnvironmentSecretEnvKeys, svc.EnvironmentID)
	}
	return false, nil
}

// auditNextActionsKey records that a key was generated: app and secret name only, never the value.
func (rt *Router) auditNextActionsKey(ctx context.Context, name string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "levelrail", ActorName: "levelrail",
		Ability: "secrets:write", Method: http.MethodPut,
		Path:       "/api/v1/apps/" + name + "/secrets/" + nextActionsKeyEnv,
		StatusCode: http.StatusOK, CreatedAt: store.FormatAuditTime(time.Now()),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: next.js actions key audit failed", slog.String("name", name))
	}
}
