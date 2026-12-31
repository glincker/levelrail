package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretrotation"
	"github.com/glincker/levelrail/internal/store"
)

const (
	sharedKindProject      = "project"
	sharedKindOrganization = "organization"
	sharedKindEnvironment  = "environment"
)

type rotateSharedEnvRequest struct {
	Value string `json:"value"`
}

// sharedRotationScope is what rotation needs from one shared variable scope.
type sharedRotationScope struct {
	sec       sharedEnvSecretScope
	id        string
	consumers func(ctx context.Context) ([]string, error)
}

// sharedPolicyName is the policy service name for a shared scope.
func sharedPolicyName(kind, id string) string {
	return secretrotation.SharedPrefix + kind + ":" + id
}

func (rt *Router) sharedRotationScope(kind, id string) (sharedRotationScope, bool) {
	s := sharedRotationScope{id: id}
	switch kind {
	case sharedKindProject:
		s.sec = rt.projectEnvSecretScope()
		s.consumers = func(ctx context.Context) ([]string, error) { return rt.projectConsumers(ctx, id) }
	case sharedKindEnvironment:
		s.sec = rt.environmentEnvSecretScope()
		s.consumers = func(ctx context.Context) ([]string, error) {
			svcs, err := rt.apps.ListDesiredServicesByEnvironment(ctx, id)
			return serviceNames(svcs), err
		}
	case sharedKindOrganization:
		s.sec = rt.organizationEnvSecretScope()
		s.consumers = func(ctx context.Context) ([]string, error) {
			ps, err := rt.projects.ListProjects(ctx)
			if err != nil {
				return nil, err
			}
			var out []string
			for _, p := range ps {
				if p.OrgID != id {
					continue
				}
				names, perr := rt.projectConsumers(ctx, p.ID)
				if perr != nil {
					return nil, perr
				}
				out = append(out, names...)
			}
			return out, nil
		}
	default:
		return s, false
	}
	return s, true
}

func (rt *Router) projectConsumers(ctx context.Context, projectID string) ([]string, error) {
	svcs, err := rt.apps.ListDesiredServicesByProject(ctx, projectID)
	return serviceNames(svcs), err
}

func serviceNames(svcs []store.DesiredService) []string {
	out := make([]string, 0, len(svcs))
	for _, s := range svcs {
		out = append(out, s.Name)
	}
	return out
}

// sharedFromPolicyName splits "shared:<kind>:<id>" back into its scope.
func (rt *Router) sharedFromPolicyName(name string) (sharedRotationScope, bool) {
	kind, id, ok := strings.Cut(strings.TrimPrefix(name, secretrotation.SharedPrefix), ":")
	if !ok || id == "" {
		return sharedRotationScope{}, false
	}
	return rt.sharedRotationScope(kind, id)
}

var (
	errUnknownSharedScope = errors.New("unknown shared variable scope")
	errRotationRefused    = errors.New("the caller may not set this shared variable")
)

// rotationGate checks and locks a requested write of a shared key; false means it answered the request.
type rotationGate func(key string) (release func(), ok bool)

type rotationGateKey struct{}

func (b rotationBackend) shared(name string) (sharedRotationScope, error) {
	s, ok := b.rt.sharedFromPolicyName(name)
	if !ok {
		return s, errUnknownSharedScope
	}
	return s, nil
}

func (b rotationBackend) sharedValue(ctx context.Context, scope, key string) (string, error) {
	s, err := b.shared(scope)
	if err != nil {
		return "", err
	}
	return b.rt.secrets.Resolve(ctx, s.sec.namespace(s.id), key)
}

func (b rotationBackend) sharedSetValue(ctx context.Context, scope, key, value string) error {
	s, err := b.shared(scope)
	if err != nil {
		return err
	}
	// The engine may wait for other rotations first, so a caller's gate runs again here.
	if gate, ok := ctx.Value(rotationGateKey{}).(rotationGate); ok {
		release, ok := gate(key)
		if !ok {
			return errRotationRefused
		}
		defer release()
	}
	sharedEnvWriteMu.Lock()
	defer sharedEnvWriteMu.Unlock()
	if err := b.rt.secrets.SetValueGuarded(ctx, s.sec.namespace(s.id), key, value, true); err != nil {
		return err
	}
	return s.sec.markSecret(ctx, s.id, key)
}

func (b rotationBackend) sharedDeleteValue(ctx context.Context, scope, key string) error {
	// Skips the env contract guard, so it must never drop anything but a grace-window copy.
	if !secretrotation.IsPreviousKey(key) {
		return errors.New("only a grace-window shared value can be deleted")
	}
	s, err := b.shared(scope)
	if err != nil {
		return err
	}
	deleter, ok := b.rt.apps.(secretValueDeleter)
	if !ok {
		return errors.New("secret deletion is not supported by this store")
	}
	// The lock is released before the consumers are walked, which can take a while.
	err = func() error {
		sharedEnvWriteMu.Lock()
		defer sharedEnvWriteMu.Unlock()
		if err := s.sec.unmark(ctx, s.id, key); err != nil {
			return err
		}
		_, err := deleter.DeleteSecretValue(ctx, s.sec.namespace(s.id), key)
		return err
	}()
	if err != nil {
		return err
	}
	apps, err := s.consumers(ctx)
	if err != nil {
		return err
	}
	// Every consumer is tried, so one unreadable copy does not keep the expired value in the others.
	var failed error
	for _, app := range apps {
		failed = errors.Join(failed, b.dropReleasedPrevious(ctx, app, scope, key))
	}
	return failed
}

func (b rotationBackend) sharedKeyState(ctx context.Context, scope, key string) (bool, bool, time.Time, error) {
	s, err := b.shared(scope)
	if err != nil {
		return false, false, time.Time{}, err
	}
	keys, err := b.rt.secrets.ListKeys(ctx, s.sec.namespace(s.id))
	if err != nil {
		return false, false, time.Time{}, err
	}
	for _, k := range keys {
		if k.Key == key {
			return true, k.Locked, k.UpdatedAt, nil
		}
	}
	return false, false, time.Time{}, nil
}

// Consumers lists the apps that inherit a shared scope.
func (b rotationBackend) Consumers(ctx context.Context, scope string) ([]string, error) {
	s, err := b.shared(scope)
	if err != nil {
		return nil, err
	}
	return s.consumers(ctx)
}

// RestartedSince reports a restart event for app at or after since, so a retry
// leaves consumers that already picked up the new value alone.
func (b rotationBackend) RestartedSince(ctx context.Context, app string, since time.Time) (bool, error) {
	events := b.rt.appEvents()
	if events == nil {
		return false, nil
	}
	list, err := events.ListAppEvents(ctx, app, nil, since, []string{store.AppEventRestart}, 1)
	return len(list) > 0, err
}

func (rt *Router) handleRotateProjectEnvSecret(w http.ResponseWriter, r *http.Request) {
	rt.handleRotateSharedEnvSecret(w, r, sharedKindProject)
}

func (rt *Router) handleRotateOrganizationEnvSecret(w http.ResponseWriter, r *http.Request) {
	rt.handleRotateSharedEnvSecret(w, r, sharedKindOrganization)
}

func (rt *Router) handleRotateEnvironmentEnvSecret(w http.ResponseWriter, r *http.Request) {
	rt.handleRotateSharedEnvSecret(w, r, sharedKindEnvironment)
}

// sharedRotationResource is a shared rotation result: the policy and the protected apps left behind.
type sharedRotationResource struct {
	secretRotationPolicyResource
	// HeldApps still run on an older value until they are unprotected.
	HeldApps       []string `json:"held_apps,omitempty"`
	HeldAppsHidden int      `json:"held_apps_hidden,omitempty"`
	// RestartsOnly means an earlier rotation was finished and no new value was written.
	RestartsOnly bool   `json:"restarts_only,omitempty"`
	Note         string `json:"note,omitempty"`
}

// readableApps splits names into those the caller may read and a count of the rest.
func (rt *Router) readableApps(r *http.Request, names []string) (shown []string, hidden int) {
	principal, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.logger.Warn("api: resolve caller for app names failed", slog.String("error", err.Error()))
		return nil, len(names)
	}
	for _, n := range names {
		if principal.allowed(AbilityRead, n) {
			shown = append(shown, n)
		} else {
			hidden++
		}
	}
	return shown, hidden
}

func appNamesText(shown []string, hidden int) string {
	parts := shown
	if hidden > 0 {
		parts = append(slices.Clone(shown), fmt.Sprintf("%d app(s) you cannot see", hidden))
	}
	return strings.Join(parts, ", ")
}

const msgRotationNotApplied = "the value was rotated, but these apps still have the old one because the settings of their last release could not be updated: %s. Deploy them, then rotate again without a value to finish"

func (rt *Router) writeRotationConflict(w http.ResponseWriter, r *http.Request, c *secretrotation.ConflictError) {
	msg := c.Reason
	if len(c.Apps) > 0 {
		msg += " (not restarted yet: " + appNamesText(rt.readableApps(r, c.Apps)) + ")"
	}
	writeError(w, http.StatusConflict, msg)
}

func (rt *Router) writeSharedRotation(w http.ResponseWriter, r *http.Request, p store.SecretRotationPolicy, out secretrotation.RotateOutcome) {
	res := sharedRotationResource{
		secretRotationPolicyResource: rt.rotationResources(r.Context(), []store.SecretRotationPolicy{p}, false)[0],
		RestartsOnly:                 out.RestartsOnly,
	}
	res.HeldApps, res.HeldAppsHidden = rt.readableApps(r, out.Held)
	if len(out.Held) > 0 {
		res.Note = "Protected, still running on the old value until unprotected: " + appNamesText(res.HeldApps, res.HeldAppsHidden) + "."
		if p.GraceHours > 0 {
			res.Note += " Another rotation also replaces the previous copy they may still depend on."
		}
	}
	writeJSON(w, http.StatusOK, res)
}

// handleRotateSharedEnvSecret handles POST /api/v1/{scope}/{id}/env/secrets/{key}/rotate.
// It writes a new value (the request's or a generated one) and restarts the
// consumers one at a time. After a failed restart a repeat call restarts only
// the consumers that did not finish, and another value answers 409 until then.
// Protected consumers are named and left running. No value is returned.
func (rt *Router) handleRotateSharedEnvSecret(w http.ResponseWriter, r *http.Request, kind string) {
	w, auditDone := rt.auditRotationScope(w, r, "shared_env."+kind+".secret.rotate", r.PathValue("id")+"/"+r.PathValue("key"))
	defer auditDone()
	if !rt.rotationReady(w) {
		return
	}
	id, key := r.PathValue("id"), r.PathValue("key")
	if secretrotation.IsPreviousKey(key) {
		writeError(w, http.StatusBadRequest, "a grace-window key cannot be rotated")
		return
	}
	scope, _ := rt.sharedRotationScope(kind, id)
	if !rt.loadSharedEnvScope(w, r, scope.sec, id, "rotate") {
		return
	}
	var req rotateSharedEnvRequest
	if r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	if rt.refuseSharedRunKeys(w, r, kind, id, []string{key}) {
		return
	}
	ns := scope.sec.namespace(id)
	exists, err := rt.secrets.Exists(r.Context(), ns, key)
	if err != nil {
		rt.internalError(w, "api: rotate shared secret: check secret failed", err, slog.String("id", id), slog.String("key", key))
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "no secret with this key, set its value first")
		return
	}
	state := rt.rotation.Load()
	name, actor := sharedPolicyName(kind, id), rt.accessActor(r).name
	if _, err := state.store.GetSecretRotationPolicy(r.Context(), name, key); errors.Is(err, store.ErrSecretRotationPolicyNotFound) {
		p := store.SecretRotationPolicy{
			ServiceName: name, EnvKey: key, Owner: actor,
			IntervalDays: secretrotation.IntFromEnv(os.Getenv, secretrotation.EnvDefaultDays, secretrotation.DefaultDays),
			GraceHours:   rotationGraceHours(),
		}
		if err := state.store.UpsertSecretRotationPolicy(r.Context(), p, time.Now()); err != nil {
			rt.internalError(w, "api: rotate shared secret: create policy failed", err, slog.String("id", id), slog.String("key", key))
			return
		}
	} else if err != nil {
		rt.internalError(w, "api: rotate shared secret: load policy failed", err, slog.String("id", id), slog.String("key", key))
		return
	}
	refused := false
	ctx := context.WithValue(r.Context(), rotationGateKey{}, rotationGate(func(k string) (func(), bool) {
		release := rt.holdRunKeys(r, []string{k})
		if rt.refuseSharedRunKeys(w, r, kind, id, []string{k}) {
			release()
			refused = true
			return nil, false
		}
		return release, true
	}))
	out, rotErr := state.engine.RotateNow(ctx, name, key, req.Value, actor)
	if refused {
		return
	}
	p, perr := state.store.GetSecretRotationPolicy(r.Context(), name, key)
	var conflict *secretrotation.ConflictError
	var notApplied *secretrotation.NotAppliedError
	switch {
	case errors.As(rotErr, &conflict):
		rt.writeRotationConflict(w, r, conflict)
	case errors.Is(rotErr, secretrotation.ErrSameValue):
		writeSameSecretValue(w)
	case perr == nil && p.State == store.SecretRotationFailed:
		writeError(w, http.StatusConflict, p.LastError)
	case errors.As(rotErr, &notApplied):
		writeError(w, http.StatusBadGateway, fmt.Sprintf(msgRotationNotApplied, appNamesText(rt.readableApps(r, notApplied.Apps))))
	case perr == nil && p.State == store.SecretRotationRestartFailed:
		writeError(w, http.StatusBadGateway, p.LastError)
	case rotErr != nil:
		rt.internalError(w, "api: rotate shared secret failed", rotErr, slog.String("id", id), slog.String("key", key))
	case perr != nil:
		rt.internalError(w, "api: rotate shared secret: reload policy failed", perr, slog.String("id", id), slog.String("key", key))
	default:
		rt.writeSharedRotation(w, r, p, out)
	}
}
