package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// ProvenReleaseStore remembers the release whose rollout fully succeeded.
// *store.DB satisfies it.
type ProvenReleaseStore interface {
	SetProvenRelease(ctx context.Context, serviceName, fingerprint string) error
	ProvenRelease(ctx context.Context, serviceName string) (string, error)
}

// pendingMark prefixes a release that is still rolling out and not yet trusted.
const pendingMark = "?"

// resolvedFingerprint covers exactly what the container was created with: the
// merged env (shared, secret, Vault, database values) and file contents.
func (c *Controller) resolvedFingerprint(env map[string]string, files []docker.FileMount) string {
	// ref: ad9ec1f1a739
	fileHashes := make(map[string]string, len(files))
	for _, f := range files {
		fileHashes[f.Path] = store.FileContentHash(c.serviceName, f.Path, string(f.Content))
	}
	return hashJSON(struct{ Env, Files map[string]string }{store.AppEnvHashes(c.serviceName, env, nil), fileHashes})
}

// staticFingerprint covers the image content and stored config, needing no secret
// lookup. Rev stays in, so an explicit redeploy of an unchanged spec is not a wake.
func staticFingerprint(imageID string, desired *store.DesiredService) string {
	d := *desired
	d.Suspended, d.EnvDirty, d.CheckRev, d.SkipRelease, d.IsTrial = false, false, false, false, false
	d.ProcessUpdate, d.Domains = nil, nil
	d.ImageID, d.ImageIDRef, d.MaintenanceHold, d.ProjectID, d.EnvironmentID = "", "", "", "", ""
	d.LogDrain, d.PreviewEnvOverrides = nil, nil
	d.AutoRollbackOnCrashloop, d.AutoRollbackOnSLOBurn = false, ""
	d.Health = withoutSelfHealToggle(d.Health)
	return hashJSON(struct {
		Desired store.DesiredService
		ImageID string
	}{d, imageID})
}

// withoutSelfHealToggle keeps flipping the self-heal switch from looking like a new release.
func withoutSelfHealToggle(h *store.ServiceHealth) *store.ServiceHealth {
	if h == nil || (h.SelfHealOverride == "" && !h.SelfHealOn) {
		return h
	}
	out := *h
	out.SelfHealOverride, out.SelfHealOn = "", false
	if out.Readiness == nil && out.Liveness == nil && out.Startup == nil && out.ReadyTimeout == 0 &&
		out.Restart == "" && len(out.DependsOnCompleted) == 0 && !out.SelfHealOff {
		return nil
	}
	return &out
}

func hashJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// holdResolved keeps a new container's resolved fingerprint until it is classified.
func (c *Controller) holdResolved(containerName, fingerprint string) {
	c.unconfirmedMu.Lock()
	defer c.unconfirmedMu.Unlock()
	if c.createdResolved == nil {
		c.createdResolved = map[string]string{}
	}
	c.createdResolved[containerName] = fingerprint
}

func (c *Controller) takeResolved(containerName string) string {
	c.unconfirmedMu.Lock()
	defer c.unconfirmedMu.Unlock()
	fingerprint := c.createdResolved[containerName]
	delete(c.createdResolved, containerName)
	return fingerprint
}

// classifyCreate reports whether a just created container is a wake of the proven
// release. Anything else starts a rollout and replaces the mark with a pending one.
func (c *Controller) classifyCreate(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) bool {
	resolved, static := c.takeResolved(state.Name), staticFingerprint(state.ImageID, desired)
	mark := ""
	if resolved != "" && static != "" {
		mark = static + "/" + resolved
	}
	if mark != "" && c.provenMark(ctx) == mark && c.recentlyWoken(ctx, desired) {
		return true
	}
	if mark != "" {
		mark = pendingMark + mark
	}
	c.setMark(ctx, mark)
	return false
}

// recentlyWoken is true while a wake can still be converging.
func (c *Controller) recentlyWoken(ctx context.Context, desired *store.DesiredService) bool {
	if c.wakeWindow == nil {
		return false
	}
	a, err := c.wakeWindow.GetAppSleep(ctx, desired.Name)
	if err != nil || a.Sleeping || a.Since.IsZero() {
		return false
	}
	// Twice the budget: the verdict is read after the readiness wait has used its own.
	return time.Since(a.Since) <= 2*c.effectiveReadyBudget(desired)
}

func (c *Controller) provenMark(ctx context.Context) string {
	s, ok := c.gateRecorder.(ProvenReleaseStore)
	if !ok {
		return ""
	}
	mark, err := s.ProvenRelease(ctx, c.serviceName)
	if err != nil {
		return ""
	}
	return mark
}

// wokeReleased reports whether this container is a wake of the very release
// that already succeeded, so no deploy-only step or deploy record applies.
func (c *Controller) wokeReleased(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) bool {
	if !c.recentlyWoken(ctx, desired) {
		return false
	}
	// A pending mark starts with "?", so it never matches the static prefix.
	return strings.HasPrefix(c.provenMark(ctx), staticFingerprint(state.ImageID, desired)+"/")
}

type quietWakeKey struct{}

// quietWake keeps a wake from writing to, or failing, the deploy that already succeeded.
func quietWake(ctx context.Context) context.Context {
	return context.WithValue(ctx, quietWakeKey{}, true)
}

func isQuietWake(ctx context.Context) bool {
	quiet, _ := ctx.Value(quietWakeKey{}).(bool)
	return quiet
}

func (c *Controller) setMark(ctx context.Context, mark string) {
	s, ok := c.gateRecorder.(ProvenReleaseStore)
	if !ok {
		return
	}
	// Best effort: a lost mark only costs one slower wake.
	if err := s.SetProvenRelease(ctx, c.serviceName, mark); err != nil {
		slog.Warn("reconcile: proven release save failed", slog.String("service", c.serviceName), slog.String("error", err.Error()))
	}
}

// promoteRelease trusts a pending release once its rollout has fully succeeded.
func (c *Controller) promoteRelease(ctx context.Context, desired *store.DesiredService) {
	c.unconfirmedMu.Lock()
	imageID := c.servingImageID
	c.unconfirmedMu.Unlock()
	mark := c.provenMark(ctx)
	if strings.HasPrefix(mark, pendingMark+staticFingerprint(imageID, desired)+"/") {
		c.setMark(ctx, strings.TrimPrefix(mark, pendingMark))
	}
}

// forgetOnRestart drops trust when a container died while rolling out or right after a wake.
func (c *Controller) forgetOnRestart(ctx context.Context, desired *store.DesiredService) {
	mark := c.provenMark(ctx)
	if mark != "" && (strings.HasPrefix(mark, pendingMark) || c.recentlyWoken(ctx, desired)) {
		c.setMark(ctx, "")
	}
}

// gateNewContainer runs the stability gate for a created container, or only a
// liveness check when it wakes an already proven release.
func (c *Controller) gateNewContainer(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) error {
	if !c.wokeReleased(ctx, state, desired) {
		return c.stabilityGate(ctx, state, desired)
	}
	if c.deployReadinessProbeFor(desired) == nil {
		// Running is the only readiness here, so give an instant exit one tick to show.
		return c.restartSettle(ctx, state.Name)
	}
	if crash := c.exitedCrash(ctx, state.Name); crash != nil {
		return crash
	}
	return nil
}
