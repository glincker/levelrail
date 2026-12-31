package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploycontext"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretconn"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/secretsource"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/vault"
)

const (
	envPreviewMigrateTimeout     = "APP_PREVIEW_MIGRATE_TIMEOUT"
	defaultPreviewMigrateTimeout = 10 * time.Minute
	envPreviewMigrateWait        = "APP_PREVIEW_MIGRATE_WAIT"
	defaultPreviewMigrateWait    = 2 * time.Minute
	maxPreviewMigrateSeconds     = 24 * 3600
	maxPreviewMigrateCommand     = 4096
	maxPreviewImageTemplate      = 512
	// previewMigrateReasonCap keeps the failure reason readable in a PR comment.
	previewMigrateReasonCap = 3000
	previewMigratePoll      = 2 * time.Second
)

var previewImagePlaceholder = lazyre.New(`\{(number|sha|short_sha|branch)\}`)

// previewMigrateTimeout is the app's own bound, else the platform default.
func previewMigrateTimeout(s store.PreviewAppSettings) time.Duration {
	return previewMigrateTimeoutOr(s, envDuration(envPreviewMigrateTimeout, defaultPreviewMigrateTimeout))
}

func previewMigrateTimeoutOr(s store.PreviewAppSettings, platform time.Duration) time.Duration {
	if s.MigrateTimeoutSeconds > 0 {
		return time.Duration(s.MigrateTimeoutSeconds) * time.Second
	}
	return platform
}

// applyPreviewMigrateFields validates the migrate and image tag fields of a
// policy update, returning a client-facing message for the first bad value.
func applyPreviewMigrateFields(s *store.PreviewAppSettings, req setPreviewPolicyRequest) string {
	if req.MigrateCommand != nil {
		c := strings.TrimSpace(*req.MigrateCommand)
		if len(c) > maxPreviewMigrateCommand {
			return "migrate_command must be at most " + strconv.Itoa(maxPreviewMigrateCommand) + " characters"
		}
		s.MigrateCommand = c
	}
	if req.MigrateTimeoutSeconds != nil {
		if *req.MigrateTimeoutSeconds < 0 || *req.MigrateTimeoutSeconds > maxPreviewMigrateSeconds {
			return "migrate_timeout_seconds must be between 0 and " + strconv.Itoa(maxPreviewMigrateSeconds) + " (0 uses the platform default)"
		}
		s.MigrateTimeoutSeconds = *req.MigrateTimeoutSeconds
	}
	if req.ImageTagTemplate != nil {
		t := strings.TrimSpace(*req.ImageTagTemplate)
		if t != "" {
			if len(t) > maxPreviewImageTemplate || strings.ContainsAny(t, " \t\r\n") {
				return "image_tag_template must be an image reference without spaces, at most " + strconv.Itoa(maxPreviewImageTemplate) + " characters"
			}
			if !previewImagePlaceholder.MatchString(t) {
				return "image_tag_template must contain {number}, {sha}, {short_sha} or {branch} so each pull request gets its own tag"
			}
		}
		s.ImageTagTemplate = t
	}
	return ""
}

// previewImageTag expands template for one pull request, or returns "" when
// no template is set. The branch is reduced to characters valid in a tag.
func previewImageTag(template string, number int, sha, branch string) string {
	if template == "" {
		return ""
	}
	short := sha
	if len(short) > 7 {
		short = short[:7]
	}
	return strings.NewReplacer(
		"{number}", strconv.Itoa(number), "{sha}", sha, "{short_sha}", short, "{branch}", sanitizeImageTagPart(branch),
	).Replace(template)
}

func sanitizeImageTagPart(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-.")
}

// runPreviewMigrate runs the app's migrate command once in the preview's
// container, which already carries the preview env and database. It returns a
// note on success and an error carrying the masked output on failure; no
// command configured is a quiet no-op, and an empty name (a stack with no public
// service) skips it with a note.
func (rt *Router) runPreviewMigrate(ctx context.Context, previewName string, s store.PreviewAppSettings, appYAMLDatabases bool) (string, error) {
	if s.MigrateCommand == "" {
		return "", nil
	}
	if previewName == "" {
		return "migration skipped: the stack has no public service to run it in", nil
	}
	if err := previewMigrateDatabaseGuard(s, appYAMLDatabases); err != nil {
		return "", err
	}
	if rt.execRuntime == nil {
		return "", errors.New("migrate: this control plane cannot run commands in containers")
	}
	svc, err := rt.apps.GetDesiredService(ctx, previewName)
	if err != nil {
		return "", fmt.Errorf("migrate: load preview service: %w", err)
	}
	runtime, err := rt.execRuntime(svc.NodeID)
	if err != nil {
		return "", fmt.Errorf("migrate: preview node is not reachable: %w", err)
	}
	target := application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce)

	containerID, err := waitPreviewContainer(ctx, runtime, target, rt.previewMigrateWait(ctx))
	if err != nil {
		return "", fmt.Errorf("migrate: %w", err)
	}

	migrateBound := previewMigrateTimeoutOr(s, rt.previewMigratePlatformTimeout(ctx))
	execCtx, cancel := context.WithTimeout(ctx, migrateBound)
	defer cancel()
	rc, err := runtime.Exec(execCtx, containerID, []string{"sh", "-c", s.MigrateCommand})
	if err != nil {
		return "", fmt.Errorf("migrate: start command: %w", err)
	}
	defer func() { _ = rc.Close() }()

	out := &cappedWriter{limit: execMaxOutputBytes}
	_, copyErr := io.Copy(out, rc)
	text := out.buf.String()
	if copyErr == nil {
		return "migration ran: " + s.MigrateCommand, nil
	}
	var execErr *docker.ExecExitError
	switch {
	case errors.As(copyErr, &execErr):
		text += "\n" + execErr.Stderr
		return "", fmt.Errorf("migration failed (exit %d): %s", execErr.ExitCode, tailMasked(text))
	case errors.Is(execCtx.Err(), context.DeadlineExceeded):
		return "", fmt.Errorf("migration timed out after %s: %s", migrateBound, tailMasked(text))
	default:
		return "", fmt.Errorf("migration output could not be read: %w", copyErr)
	}
}

// previewMigrateDatabaseGuard allows a migration only where the control plane
// can prove the database is ready: none, seed (restore finishes first) or fresh
// (readiness probe first). shared would migrate production, and app.yaml
// databases are attached asynchronously.
func previewMigrateDatabaseGuard(s store.PreviewAppSettings, appYAMLDatabases bool) error {
	if appYAMLDatabases || s.DatabaseStrategy == store.PreviewDatabaseStrategyShared {
		return fmt.Errorf("migration skipped: the preview database (%s strategy) cannot be verified ready before the migration; use the none, seed or fresh strategy, or run the migration from your app start command", s.DatabaseStrategy)
	}
	return nil
}

// waitPreviewContainer polls until the named container runs, since the
// reconciler may still be replacing it after the database was attached.
func waitPreviewContainer(ctx context.Context, rtm docker.Runtime, name string, wait time.Duration) (string, error) {
	deadline := time.Now().Add(wait)
	for {
		inspectCtx, cancel := context.WithTimeout(ctx, dockerInspectTimeout)
		state, err := rtm.InspectByName(inspectCtx, name)
		cancel()
		if err == nil && state != nil && state.Running {
			return state.ID, nil
		}
		if !time.Now().Before(deadline) {
			return "", errors.New("the preview container is not running")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(previewMigratePoll):
		}
	}
}

// tailMasked masks secrets, then keeps the end of the output where a failing
// command states its error.
func tailMasked(s string) string {
	s = strings.TrimSpace(secretmask.Mask(s))
	if len(s) > previewMigrateReasonCap {
		s = "..." + s[len(s)-previewMigrateReasonCap:]
	}
	return s
}

// checkPreviewMigrateEnv refuses a migration when the copy's env could name a database that neither its own
// attachment nor a preview, branch or pull request override set, since that may be production.
func (rt *Router) checkPreviewMigrateEnv(ctx context.Context, appName, previewName string, gs store.GitSource, vars previewEnvVars) error {
	// The shared strategy never migrates, runPreviewMigrate refuses it; a stack brings its own database.
	if vars.Policy.MigrateCommand == "" || previewName == "" || gs.ComposePath != "" || vars.Policy.DatabaseStrategy == store.PreviewDatabaseStrategyShared {
		return nil
	}
	if err := rt.checkPreviewDatabaseIsolation(ctx, appName, previewName, gs, vars); err != nil {
		return fmt.Errorf("migration skipped: %w", err)
	}
	return nil
}

// checkPreviewDatabaseIsolation refuses a copy whose env or attachment could reach a database production uses.
func (rt *Router) checkPreviewDatabaseIsolation(ctx context.Context, appName, previewName string, gs store.GitSource, vars previewEnvVars) error {
	svc, err := rt.apps.GetDesiredService(ctx, previewName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil // nothing to run in, the caller reports it
	}
	if err != nil {
		return fmt.Errorf("load preview service: %w", err)
	}
	prod, err := rt.apps.GetDesiredService(ctx, appName)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	if svc.ProjectID != "" && svc.Labels[spec.NoSharedEnvLabel] == "" && svc.Labels[spec.NoSharedDatabaseEnvLabel] == "" {
		return errors.New("shared project variables are not filtered for this copy, deploy it again")
	}
	attached := ""
	if a := svc.DatabaseAttachment; a != nil {
		if p := prod.DatabaseAttachment; p != nil && p.DatabaseName == a.DatabaseName {
			return errors.New(previewName + " is connected to the production database " + a.DatabaseName)
		}
		attached = a.EnvVar
	}
	explicit, err := rt.explicitPreviewEnv(ctx, appName, prod.PreviewEnvOverrides, gs, vars)
	if err != nil {
		return err
	}
	return rt.checkPreviewEnvValues(ctx, *svc, attached, explicit)
}

// checkPreviewEnvValues refuses env that could name production's database, unless the copy's own attachment or an override set it.
func (rt *Router) checkPreviewEnvValues(ctx context.Context, svc store.DesiredService, attached string, explicit map[string]spec.EnvVar) error {
	var unknown, unreadable []string
	check := func(key, value string) {
		// The mail catcher's own URL, as in MAILER_DSN, is not a database.
		if value == previewMailURL {
			return
		}
		if _, ok := explicit[key]; !ok && key != attached && spec.IsDatabaseEnv(key, value) {
			unknown = append(unknown, key)
		}
	}
	for k, v := range svc.Env {
		check(k, v)
	}
	// A connection URL can hide under any name, so a value not set for this copy is read, in memory only.
	checkStored := func(key string, read func() (string, error)) {
		if _, ok := explicit[key]; ok || key == attached {
			return
		}
		if spec.IsDatabaseEnvKey(key) {
			unknown = append(unknown, key)
			return
		}
		value, err := read()
		if err != nil {
			unreadable = append(unreadable, key)
			return
		}
		check(key, value)
	}
	for _, ref := range svc.SecretEnv {
		checkStored(ref.Name, func() (string, error) { return rt.previewSecretValue(ctx, svc.Name, ref) })
	}
	for k, ref := range svc.VaultEnv {
		checkStored(k, func() (string, error) { return rt.previewVaultValue(ctx, svc.EnvironmentID, ref) })
	}
	for k := range svc.DatabaseEnv {
		if k != attached {
			unknown = append(unknown, k)
		}
	}
	// Key names only: a value or a reader's error could carry a credential.
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return fmt.Errorf("%s may point at production; set a preview override for it", strings.Join(slices.Compact(unknown), ", "))
	}
	if len(unreadable) > 0 {
		slices.Sort(unreadable)
		return fmt.Errorf("%s could not be read, so it may point at production; set a preview override for it", strings.Join(slices.Compact(unreadable), ", "))
	}
	return nil
}

// previewSecretValue reads a secret the way the container gets it: an optional one with no value stays unset.
func (rt *Router) previewSecretValue(ctx context.Context, previewName string, ref store.SecretEnvRef) (string, error) {
	if rt.secrets == nil || spec.IsReservedName(previewName) {
		return "", errors.New("secrets are not available")
	}
	exists, err := rt.secrets.Exists(ctx, previewName, ref.Name)
	if err != nil {
		return "", err
	}
	if !exists {
		if ref.Required {
			return "", errors.New("required secret has no value")
		}
		return "", nil
	}
	return rt.secrets.Resolve(ctx, previewName, ref.Name)
}

// previewVaultValue reads a Vault or connection reference behind the same gates as container creation.
func (rt *Router) previewVaultValue(ctx context.Context, envID string, ref store.VaultEnvRef) (string, error) {
	sc, ok := rt.secretConns.(*secretconn.Service)
	if !ok || sc == nil || sc.Sources == nil {
		return "", errors.New("no secret connections")
	}
	conn := ref.Conn
	if conn == "" {
		if ref.Unvetted && !rt.legacyVaultPathAllowed(ctx, ref.Path) {
			return "", errors.New("vault path is not allowed")
		}
		conn = secretconn.LegacyVaultName
	} else {
		if err := sc.CheckResolve(ctx, conn, envID, ref.Path); err != nil {
			return "", err
		}
		if ref.Unvetted {
			if err := sc.CheckUnvettedRef(ctx, conn, envID, ref.Path); err != nil {
				return "", err
			}
		}
	}
	v, err := sc.Sources.Resolve(ctx, secretsource.Ref{Conn: conn, Path: ref.Path, Key: ref.Key, Version: ref.Version})
	if err != nil {
		return "", err
	}
	return string(v.Reveal()), nil
}

func (rt *Router) legacyVaultPathAllowed(ctx context.Context, path string) bool {
	var prefixes []string
	if rt.runtimeSettings != nil {
		prefixes = rt.runtimeSettings.List(ctx, runtimesettings.KeyVaultLegacyAllowedPrefixes)
	}
	return vault.LegacyPathAllowed(path, prefixes)
}

// explicitPreviewEnv is every variable an operator set for this copy on purpose, resolved the way the deploy does.
func (rt *Router) explicitPreviewEnv(ctx context.Context, appName string, overrides map[string]string, gs store.GitSource, vars previewEnvVars) (map[string]spec.EnvVar, error) {
	var set spec.Service
	if !previewInheritsEnv(vars.Fork, vars.Policy) {
		return nil, nil
	}
	applyPreviewEnvOverrides(&set, overrides)
	contexts, err := rt.loadContextConfigs(ctx, appName)
	if err != nil {
		return nil, fmt.Errorf("load deploy contexts: %w", err)
	}
	applyContextConfig(&set, deploycontext.For(vars.PRNumber, vars.Branch, productionBranch(gs)), vars.configBranch(), vars.usableContexts(contexts))
	branch, err := rt.apps.ListServiceBranchEnvOverrides(ctx, appName)
	if err != nil {
		return nil, fmt.Errorf("load branch env overrides: %w", err)
	}
	if err := applyBranchEnvOverrides(ctx, &set, appName, vars.configBranch(), branch, rt.secrets); err != nil {
		return nil, fmt.Errorf("apply branch env overrides: %w", err)
	}
	if err := rt.applyPRPreviewEnv(ctx, &set, appName, vars.PRNumber); err != nil {
		return nil, fmt.Errorf("apply pr env overrides: %w", err)
	}
	return set.Env, nil
}

// restartIfNewlyFiltered replaces a container started before the shared env limit, which still holds the old variables.
func (rt *Router) restartIfNewlyFiltered(ctx context.Context, previewName string, before *store.DesiredService, labels map[string]string) error {
	if before == nil {
		return nil
	}
	for _, mark := range []string{spec.NoSharedEnvLabel, spec.NoSharedDatabaseEnvLabel} {
		if labels[mark] != "" && before.Labels[mark] == "" {
			return rt.apps.RestartService(ctx, previewName)
		}
	}
	return nil
}
