package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ReasonReleasedSettingsUnreadable is the result reason while the copy of the released settings cannot be opened.
const ReasonReleasedSettingsUnreadable = "ReleasedSettingsUnreadable"

// ErrReleasedSettingsUnreadable stops a recreate that could only use settings nobody approved.
var ErrReleasedSettingsUnreadable = errors.New("the settings of the last release cannot be read, and using the saved ones would release changes that wait for approval: deploy the app, or restore the master key they were sealed with")

// ReleasedStore keeps the sealed copy of each live release. *store.DB satisfies it.
type ReleasedStore interface {
	GetReleasedRecord(ctx context.Context, name string) (*store.ReleasedRecord, error)
	SaveReleasedCandidate(ctx context.Context, c store.AppliedConfig, r store.ReleasedRecord) error
	DeleteReleasedCandidate(ctx context.Context, name string) error
	PromoteReleased(ctx context.Context, name, release string, at time.Time) (bool, error)
	SaveRecreatedConfig(ctx context.Context, c store.AppliedConfig) error
	SupersedeReleased(ctx context.Context, name, nonce string) error
}

// ReleasedSealer seals and opens a copy with the app's own data key. *secrets.Manager satisfies it.
type ReleasedSealer interface {
	SealReleased(ctx context.Context, serviceName string, s store.ReleasedSettings, save func(sealed []byte) error) error
	OpenReleased(ctx context.Context, serviceName string, load func() ([]byte, error)) (store.ReleasedSettings, error)
}

// WithReleasedSettings keeps a sealed copy of what each live release runs with, and recreates a container from it
// where needsApproval says saved changes must not go live on their own. The secret resolver must be built on
// ReleasedSecrets, else no copy is taken for an app with secrets.
func WithReleasedSettings(st ReleasedStore, sealer ReleasedSealer, needsApproval func(ctx context.Context, environmentID string) (bool, error)) Option {
	// ref: 397cbf810556
	return func(c *Controller) {
		c.releasedStore, c.releasedSealer, c.releaseNeedsApproval = st, sealer, needsApproval
	}
}

// releasedScope travels in a pass's context: view answers from a copy, capture records what a new container gets.
type releasedScope struct {
	service string
	view    *store.ReleasedSettings
	at      time.Time
	hash    string
	capture *store.ReleasedSettings
}

type releasedScopeKey struct{}

func releasedScopeOf(ctx context.Context) *releasedScope {
	sc, _ := ctx.Value(releasedScopeKey{}).(*releasedScope)
	return sc
}

func withReleasedScope(ctx context.Context, sc *releasedScope) context.Context {
	return context.WithValue(ctx, releasedScopeKey{}, sc)
}

func releasedViewOf(ctx context.Context) *store.ReleasedSettings {
	if sc := releasedScopeOf(ctx); sc != nil {
		return sc.view
	}
	return nil
}

// ReleasedSecrets answers an app's own secrets from the released copy while a pass runs on it, and records them
// while a container is created. It sits below provider references, so those keep resolving live.
type ReleasedSecrets struct{ Inner SecretResolver }

func (r ReleasedSecrets) scope(ctx context.Context, service string) *releasedScope {
	if sc := releasedScopeOf(ctx); sc != nil && sc.service == service {
		return sc
	}
	return &releasedScope{}
}

// Exists implements SecretResolver.
func (r ReleasedSecrets) Exists(ctx context.Context, service, key string) (bool, error) {
	sc := r.scope(ctx, service)
	if sc.view != nil {
		if _, ok := sc.view.Secrets[key]; ok {
			return true, nil
		}
		if slices.Contains(sc.view.Unset, key) {
			return false, nil
		}
	}
	ok, err := r.Inner.Exists(ctx, service, key)
	if err == nil && !ok && sc.capture != nil && !slices.Contains(sc.capture.Unset, key) {
		sc.capture.Unset = append(sc.capture.Unset, key)
	}
	return ok, err
}

// Resolve implements SecretResolver.
func (r ReleasedSecrets) Resolve(ctx context.Context, service, key string) (string, error) {
	sc := r.scope(ctx, service)
	if sc.view != nil {
		if v, ok := sc.view.Secrets[key]; ok {
			return v, nil
		}
	}
	v, err := r.Inner.Resolve(ctx, service, key)
	if err == nil && sc.capture != nil {
		sc.capture.Secrets[key] = v
	}
	return v, err
}

// withReleased swaps the saved settings for the released ones when desired is a release that already went live and
// its environment needs approval. Any other case returns desired unchanged, as does an app without a copy.
func (c *Controller) withReleased(ctx context.Context, desired *store.DesiredService) (context.Context, *store.DesiredService, error) {
	if c.releasedStore == nil || c.releasedSealer == nil || c.releaseNeedsApproval == nil || releasedViewOf(ctx) != nil {
		return ctx, desired, nil
	}
	rec, err := c.releasedStore.GetReleasedRecord(ctx, c.serviceName)
	if err != nil {
		return ctx, desired, fmt.Errorf("read released settings: %w", err)
	}
	if rec == nil || !rec.Matches(*desired) {
		return ctx, desired, nil
	}
	needs, err := c.releaseNeedsApproval(ctx, desired.EnvironmentID)
	if err != nil {
		return ctx, desired, fmt.Errorf("check whether changes need approval: %w", err)
	}
	if !needs {
		return ctx, desired, nil
	}
	s, err := c.releasedSealer.OpenReleased(ctx, c.serviceName, func() ([]byte, error) {
		// A data key rotation may have sealed it anew since it was read above.
		now, err := c.releasedStore.GetReleasedRecord(ctx, c.serviceName)
		if err != nil {
			return nil, err
		}
		if now == nil || !now.Matches(*desired) {
			return nil, store.ErrReleasedSettingsChanged
		}
		rec = now
		return now.Sealed, nil
	})
	if errors.Is(err, store.ErrReleasedSettingsChanged) {
		return ctx, desired, fmt.Errorf("read released settings: %w", err)
	}
	if err != nil {
		slog.Error("reconcile: released settings unreadable", slog.String("service", c.serviceName), slog.String("error", err.Error()))
		// With nothing waiting, the saved settings are the released ones.
		if c.savedIsReleased(ctx, desired, rec) {
			return ctx, desired, nil
		}
		// The port is kept in the clear, and it is the one an existing container listens on.
		out := *desired
		out.Port = rec.Port
		return ctx, &out, ErrReleasedSettingsUnreadable
	}
	out := s.Overlay(*desired)
	return withReleasedScope(ctx, &releasedScope{service: c.serviceName, view: &s, at: rec.ReleasedAt, hash: rec.SettingsHash}), &out, nil
}

// savedIsReleased reports whether nothing saved waits for a release. The platform's own edits of a copy, like a
// rotation, move the applied config along but not the copy's hash, so either may match.
func (c *Controller) savedIsReleased(ctx context.Context, desired *store.DesiredService, rec *store.ReleasedRecord) bool {
	if desired.EnvDirty {
		return false
	}
	snap := c.appliedSnapshot(ctx, rec.Release, desired)
	if snap == nil {
		return false
	}
	saved := store.ReleasedSettingsHash(*snap)
	if saved == rec.SettingsHash {
		return true
	}
	st, ok := c.applied.(interface {
		GetAppliedConfig(ctx context.Context, name string) (*store.AppliedConfig, error)
	})
	if !ok {
		return false
	}
	applied, err := st.GetAppliedConfig(ctx, c.serviceName)
	return err == nil && applied != nil && store.ReleasedSettingsHash(*applied) == saved
}

// releasedReason is fallback, unless err comes from released settings that cannot be read.
func releasedReason(err error, fallback string) string {
	if errors.Is(err, ErrReleasedSettingsUnreadable) {
		return ReasonReleasedSettingsUnreadable
	}
	return fallback
}

// ReleasedJob is withReleased for a one-off container built outside a pass, so a scheduled job sees what its app runs with.
func (c *Controller) ReleasedJob(ctx context.Context, desired *store.DesiredService) (context.Context, *store.DesiredService, error) {
	return c.withReleased(ctx, desired)
}

// captureReleased starts recording what the container about to be created gets. A pass on a copy keeps that copy,
// and a retained deploy copy borrows its parent's secrets, so neither takes one. A live copy of the same release
// that differs is retired first, since this container does not run on it.
func (c *Controller) captureReleased(ctx context.Context, desired *store.DesiredService) (context.Context, error) {
	if c.releasedStore == nil || c.releasedSealer == nil || releasedViewOf(ctx) != nil || appspec.IsReservedName(c.serviceName) ||
		(c.retained != nil && c.retained.IsRetained(ctx, c.serviceName)) {
		return ctx, nil
	}
	rec, err := c.releasedStore.GetReleasedRecord(ctx, c.serviceName)
	if err != nil {
		return ctx, fmt.Errorf("read released settings: %w", err)
	}
	if rec != nil && rec.Matches(*desired) && !c.savedIsReleased(ctx, desired, rec) {
		if err := c.releasedStore.SupersedeReleased(ctx, c.serviceName, desired.RestartNonce); err != nil {
			return ctx, err
		}
	}
	s := store.ReleasedSettingsOf(*desired)
	return withReleasedScope(ctx, &releasedScope{service: c.serviceName, capture: &s}), nil
}

// liveReleased hands the finished capture over and returns a context that answers from it, so the applied snapshot
// hashes exactly what the container got even when a secret is saved right now.
func (c *Controller) liveReleased(ctx context.Context) (context.Context, *store.ReleasedSettings) {
	sc := releasedScopeOf(ctx)
	if sc == nil || sc.capture == nil {
		return ctx, nil
	}
	s := sc.capture
	for _, ref := range s.SecretEnv {
		if _, ok := s.Secrets[ref.Name]; !ok && !slices.Contains(s.Unset, ref.Name) {
			// Without the value a later recreate could not tell a changed secret apart.
			return withReleasedScope(ctx, nil), nil
		}
	}
	return withReleasedScope(ctx, &releasedScope{service: sc.service, view: s}), s
}

// releaseSnapshot is appliedSnapshot, and stores the sealed copy of what the container gets as a candidate. It is
// stored before the container exists, so a control plane restart or a slow first start does not lose it.
func (c *Controller) releaseSnapshot(ctx context.Context, name string, desired *store.DesiredService) (*store.AppliedConfig, error) {
	view := releasedViewOf(ctx)
	liveCtx, captured := c.liveReleased(ctx)
	snap := c.appliedSnapshot(liveCtx, name, desired)
	if snap == nil || c.releasedStore == nil {
		return snap, nil
	}
	if view != nil {
		// A recreate is not a new release: what is pending keeps its age.
		sc := releasedScopeOf(ctx)
		snap.AppliedAt, snap.CopyHash = sc.at, sc.hash
	}
	if captured != nil {
		rec := store.ReleasedRecord{
			ServiceName: c.serviceName, Release: name, ReleaseKey: desired.ReleaseKey(), RestartNonce: desired.RestartNonce,
			Image: desired.Image, Port: desired.Port, Volumes: captured.VolumeNames(), SettingsHash: store.ReleasedSettingsHash(*snap),
		}
		err := c.releasedSealer.SealReleased(ctx, c.serviceName, *captured, func(sealed []byte) error {
			rec.Sealed = sealed
			return c.releasedStore.SaveReleasedCandidate(ctx, *snap, rec)
		})
		if err == nil {
			return snap, nil
		}
		slog.Warn("reconcile: released settings not kept", slog.String("service", c.serviceName), slog.String("error", err.Error()))
	}
	// The candidate of an earlier container under this name must not be promoted for this one.
	if err := c.releasedStore.DeleteReleasedCandidate(ctx, c.serviceName); err != nil {
		return nil, err
	}
	return snap, nil
}

// tierEnv returns one shared tier: the released values while a pass runs on a copy, else the live ones.
func (c *Controller) tierEnv(ctx context.Context, tier string, enabled bool, live func() (map[string]string, error)) (map[string]string, error) {
	sc := releasedScopeOf(ctx)
	if sc != nil && sc.view != nil {
		return sc.view.Tiers[tier], nil
	}
	if !enabled {
		return nil, nil
	}
	vars, err := live()
	if err != nil || sc == nil || sc.capture == nil || len(vars) == 0 {
		return vars, err
	}
	kept := make(map[string]string, len(vars))
	for k, v := range vars {
		kept[k] = v
		if secretmask.Mask(v) != v && !slices.Contains(sc.capture.TierSecrets, k) {
			sc.capture.TierSecrets = append(sc.capture.TierSecrets, k)
		}
	}
	sc.capture.Tiers[tier] = kept
	return vars, nil
}

// platformEnv keeps an attachment made since the release out of a container recreated from the copy. The values of
// the ones it already had are always the live ones.
func (c *Controller) platformEnv(ctx context.Context, vars map[string]string) map[string]string {
	sc := releasedScopeOf(ctx)
	if sc == nil {
		return vars
	}
	if sc.view != nil {
		out := make(map[string]string, len(vars))
		for k, v := range vars {
			if slices.Contains(sc.view.Platform, k) {
				out[k] = v
			}
		}
		return out
	}
	if sc.capture != nil {
		for k := range vars {
			sc.capture.Platform = append(sc.capture.Platform, k)
		}
	}
	return vars
}

// liveSecrets resolves platform credentials stored in the app's own namespace without the copy.
func liveSecrets(ctx context.Context) context.Context { return withReleasedScope(ctx, nil) }
