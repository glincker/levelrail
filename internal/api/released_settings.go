package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretrotation"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// queryReleaseChanges carries the plan of a start that releases the saved changes too. Only root may, and only the
// changes that were shown.
const queryReleaseChanges = "release_changes"

const (
	msgReleasedUnreadable = "the settings of the last release cannot be read, so this app cannot start without releasing saved changes: deploy it, or ask an administrator to release the changes and start it"
	msgReleaseNeedsRoot   = "releasing saved changes without approval needs an administrator: start it without them, or deploy the app so they go through approval"
	msgReleasePlanStale   = "the saved changes are not the ones that were shown: look at them again before releasing them"
	msgReleasedStart      = "started with the settings of the last release; saved changes still wait for a deploy"
)

// releasedEditAttempts bounds the retries when a data key rotation or a new release replaces the copy mid-edit.
const releasedEditAttempts = 3

// errNoReleasedCopy ends an edit of an app that has no copy of its current release.
var errNoReleasedCopy = errors.New("no released settings")

type releasedRecordStore interface {
	GetReleasedRecord(ctx context.Context, name string) (*store.ReleasedRecord, error)
	GetReleasedCandidate(ctx context.Context, name string) (*store.ReleasedRecord, error)
	ReplaceReleasedSealed(ctx context.Context, name string, from, to []byte) error
	RestartServiceHeld(ctx context.Context, name string, clearLatch bool) (bool, error)
	KeepReleased(ctx context.Context, name string) error
	RetireReleased(ctx context.Context, name string, sealed []byte) error
}

type releasedSealer interface {
	SealReleased(ctx context.Context, serviceName string, s store.ReleasedSettings, save func(sealed []byte) error) error
	OpenReleased(ctx context.Context, serviceName string, load func() ([]byte, error)) (store.ReleasedSettings, error)
}

// releasedStatus says what an app in an environment that needs approval runs with. It names keys, never values.
type releasedStatus struct {
	ReleasedAt string `json:"released_at"`
	Stopped    bool   `json:"stopped"`
	// Readable is false when the copy cannot be opened; the app then stays down rather than release changes.
	Readable bool            `json:"readable"`
	Waiting  int             `json:"waiting"`
	Changes  []pendingChange `json:"changes"`
	// CanRelease reports whether this caller may start the app with the saved changes.
	CanRelease bool `json:"can_release"`
	// Plan names exactly the changes above for release_changes. Only a caller who may release gets it.
	Plan    string `json:"plan,omitempty"`
	Message string `json:"message"`
}

// matchingCopy returns the released copy that belongs to the release svc is on, nil when there is none.
func (rt *Router) matchingCopy(ctx context.Context, svc store.DesiredService) (*store.ReleasedRecord, error) {
	// ref: 4b01456335ab
	st, ok := rt.apps.(releasedRecordStore)
	if !ok {
		return nil, nil
	}
	rec, err := st.GetReleasedRecord(ctx, svc.Name)
	if err != nil || rec == nil || !rec.Matches(svc) {
		return nil, err
	}
	return rec, nil
}

// releasedCopy is matchingCopy where the reconciler uses it: in an environment that needs approval.
func (rt *Router) releasedCopy(ctx context.Context, svc store.DesiredService) (*store.ReleasedRecord, error) {
	rec, err := rt.matchingCopy(ctx, svc)
	if err != nil || rec == nil {
		return nil, err
	}
	if _, protected, err := rt.protectedEnvironmentOf(ctx, svc.Name); err != nil || !protected {
		return nil, err
	}
	return rec, nil
}

// openReleased decrypts rec. It reads the row again under the key lock, since a data key rotation may have sealed
// it anew.
func (rt *Router) openReleased(ctx context.Context, rec *store.ReleasedRecord) (store.ReleasedSettings, error) {
	st, ok := rt.apps.(releasedRecordStore)
	s, sealOK := rt.secrets.(releasedSealer)
	if !ok || !sealOK {
		return store.ReleasedSettings{}, errors.New("no master key is configured")
	}
	return s.OpenReleased(ctx, rec.ServiceName, func() ([]byte, error) {
		now, err := st.GetReleasedRecord(ctx, rec.ServiceName)
		if err != nil {
			return nil, err
		}
		if now == nil || now.Release != rec.Release || now.ReleaseKey != rec.ReleaseKey {
			return nil, store.ErrReleasedSettingsChanged
		}
		return now.Sealed, nil
	})
}

func (rt *Router) releasedReadable(ctx context.Context, rec *store.ReleasedRecord) bool {
	if _, err := rt.openReleased(ctx, rec); err != nil {
		rt.logger.Error("api: released settings unreadable", slog.String("name", rec.ServiceName), slog.String("error", err.Error()))
		return false
	}
	return true
}

// unattendedStartReason says why nothing but a person may bring svc up now, "" when it may start. A readable copy
// lets it start, since the saved changes then stay pending.
func (rt *Router) unattendedStartReason(ctx context.Context, svc store.DesiredService) (string, error) {
	reason, err := rt.protectedStartReason(ctx, svc)
	if err != nil || reason == "" {
		return "", err
	}
	rec, err := rt.releasedCopy(ctx, svc)
	switch {
	case err != nil:
		return "", err
	case rec == nil:
		return reason, nil
	case !rt.releasedReadable(ctx, rec):
		return msgReleasedUnreadable, nil
	}
	return "", nil
}

func pendingChangeTotal(changes []pendingChange) int {
	n := 0
	for _, c := range changes {
		n += max(len(c.Keys), 1)
	}
	return n
}

// releasedStatusOf reads svc's released status, nil when no copy is in use for it.
func (rt *Router) releasedStatusOf(ctx context.Context, svc store.DesiredService) (*releasedStatus, error) {
	rec, err := rt.releasedCopy(ctx, svc)
	if err != nil || rec == nil {
		return nil, err
	}
	// A stopped app reports nothing pending, but its changes wait all the same.
	up := svc
	up.Suspended = false
	res, err := rt.computePendingChanges(ctx, up)
	if err != nil {
		return nil, err
	}
	settings, openErr := rt.openReleased(ctx, rec)
	in, inErr := rt.inheritedInputs(ctx, svc)
	if openErr != nil {
		rt.logger.Error("api: released settings unreadable", slog.String("name", svc.Name), slog.String("error", openErr.Error()))
	} else if inErr == nil {
		shared, config := in.changedSince(svc, settings, rec.ReleasedAt)
		res.Changes = withInheritedChanges(res.Changes, shared, config, rec.ReleasedAt.UTC().Format(time.RFC3339))
	}
	out := &releasedStatus{
		ReleasedAt: rec.ReleasedAt.UTC().Format(time.RFC3339), Stopped: svc.Suspended, Readable: openErr == nil,
		Waiting: pendingChangeTotal(res.Changes), Changes: res.Changes,
	}
	// Without a plan nothing can be released past the approval, so an unreadable input only takes that away.
	if out.Plan, err = rt.releasePlan(ctx, svc, rec); err != nil {
		rt.logger.Error("api: read what a release would change failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
	}
	verb := "runs"
	if svc.Suspended {
		verb = "starts"
	}
	switch {
	case !out.Readable && out.Waiting > 0:
		out.Message = msgReleasedUnreadable
	case out.Waiting == 0:
		out.Message = fmt.Sprintf("%s %s on the settings released at %s, and no saved change waits.", svc.Name, verb, out.ReleasedAt)
	default:
		out.Message = fmt.Sprintf("%s %s on the settings released at %s, and %d saved change(s) wait for an approved deploy.", svc.Name, verb, out.ReleasedAt, out.Waiting)
	}
	return out, nil
}

// detachReleasedCopy gives name a new release identity, so its next container is created from the saved settings.
// Without a copy there is nothing to detach and the start behaves as it always did.
func (rt *Router) detachReleasedCopy(ctx context.Context, name string) error {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return err
	}
	rec, err := rt.matchingCopy(ctx, *svc)
	if err != nil || rec == nil {
		return err
	}
	return rt.apps.RestartService(ctx, name)
}

// restartKeepingPending restarts name for the system, not for a person who released anything: where changes need
// approval the new container still gets the released settings.
func (rt *Router) restartKeepingPending(ctx context.Context, name string) error {
	return rt.restartHeld(ctx, name, false)
}

// restartHeld is restartKeepingPending. clearLatch also clears the env latch, see RestartServiceHeld.
func (rt *Router) restartHeld(ctx context.Context, name string, clearLatch bool) error {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return err
	}
	// A stopped app keeps its copy in every environment: approval may be switched on before it starts.
	find := rt.releasedCopy
	if svc.Suspended {
		find = rt.matchingCopy
	}
	rec, err := find(ctx, *svc)
	if err != nil {
		return fmt.Errorf("check released settings: %w", err)
	}
	if st, ok := rt.apps.(releasedRecordStore); ok && rec != nil {
		held, err := st.RestartServiceHeld(ctx, name, clearLatch)
		if err != nil || held {
			return err
		}
	}
	return rt.apps.RestartService(ctx, name)
}

// restartRequested restarts name for a person. stopped says the caller's checks saw a stopped app: those let it pass
// because a stopped app releases nothing, so its next start must not either.
func (rt *Router) restartRequested(ctx context.Context, name string, stopped bool) error {
	if !stopped {
		svc, err := rt.apps.GetDesiredService(ctx, name)
		if err != nil {
			return err
		}
		stopped = svc.Suspended
	}
	if stopped {
		return rt.restartKeepingPending(ctx, name)
	}
	return rt.apps.RestartService(ctx, name)
}

// releaseUnchanged reports whether an approved redeploy of the stopped app svc approved exactly what its copy holds,
// and keeps the copy then. Otherwise the next start uses the saved settings, which were approved.
func (rt *Router) releaseUnchanged(ctx context.Context, svc store.DesiredService) (bool, error) {
	st, ok := rt.apps.(releasedRecordStore)
	events := rt.appEvents()
	if !ok || events == nil {
		return false, nil
	}
	if applied, err := events.GetAppliedConfig(ctx, svc.Name); err != nil || applied == nil {
		return false, err
	}
	svc.Suspended = false
	res, err := rt.computePendingChanges(ctx, svc)
	if err != nil || res.Pending {
		return false, err
	}
	return true, st.KeepReleased(ctx, svc.Name)
}

// ReleaseKeeper is called before a build saves name, for a stopped app whose copy matches and that has no saved
// change waiting. The func it returns, for after the save, keeps the copy when the build changed nothing.
func (rt *Router) ReleaseKeeper(ctx context.Context, name string) func(ctx context.Context) {
	before, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil || !before.Suspended || before.EnvDirty {
		return nil
	}
	warn := func(err error) {
		// Without the copy the next start uses the saved settings, which this deploy approved.
		rt.logger.Warn("api: released settings of a stopped app not kept", slog.String("name", name), slog.String("error", err.Error()))
	}
	held, err := rt.matchingCopy(ctx, *before)
	if err != nil {
		warn(err)
	}
	if held == nil {
		return nil
	}
	return func(ctx context.Context) {
		after, err := rt.apps.GetDesiredService(ctx, name)
		if err == nil && after.Suspended && after.ReleaseKey() == held.ReleaseKey && after.RestartNonce == held.RestartNonce {
			_, err = rt.releaseUnchanged(ctx, *after)
		}
		if err != nil {
			warn(err)
		}
	}
}

// editReleased changes name's released copy in place, and the one of a container that is not proven ready yet. edit
// reports whether it changed anything. An app without a copy is left alone. It covers unprotected apps too, so
// protecting one later never brings an old value back.
func (rt *Router) editReleased(ctx context.Context, name string, edit func(*store.ReleasedSettings) bool) error {
	st, ok := rt.apps.(releasedRecordStore)
	sealer, sealOK := rt.secrets.(releasedSealer)
	if !ok || !sealOK {
		return nil
	}
	// The candidate first: one promoted in between is then found as the live copy.
	for _, read := range []func(context.Context, string) (*store.ReleasedRecord, error){st.GetReleasedCandidate, st.GetReleasedRecord} {
		if err := rt.editReleasedCopy(ctx, name, st, sealer, read, edit); err != nil {
			return err
		}
	}
	return nil
}

func (rt *Router) editReleasedCopy(ctx context.Context, name string, st releasedRecordStore, sealer releasedSealer,
	read func(context.Context, string) (*store.ReleasedRecord, error), edit func(*store.ReleasedSettings) bool) error {
	if err := secrets.AppNamespace(name); err != nil {
		return err
	}
	var err error
	for range releasedEditAttempts {
		svc, gerr := rt.apps.GetDesiredService(ctx, name)
		if gerr != nil {
			return gerr
		}
		var from []byte
		s, gerr := sealer.OpenReleased(ctx, name, func() ([]byte, error) {
			rec, err := read(ctx, name)
			if err != nil {
				return nil, err
			}
			if rec == nil || !rec.Matches(*svc) {
				return nil, errNoReleasedCopy
			}
			from = rec.Sealed
			return from, nil
		})
		if errors.Is(gerr, errNoReleasedCopy) {
			return nil
		}
		if errors.Is(gerr, store.ErrReleasedSettingsUnreadable) {
			if err = rt.retireUnreadable(ctx, name, st, from, gerr); !errors.Is(err, store.ErrReleasedSettingsChanged) {
				return err
			}
			continue
		}
		if gerr != nil {
			return gerr
		}
		if !edit(&s) {
			return nil
		}
		err = sealer.SealReleased(ctx, name, s, func(sealed []byte) error {
			return st.ReplaceReleasedSealed(ctx, name, from, sealed)
		})
		if !errors.Is(err, store.ErrReleasedSettingsChanged) {
			return err
		}
	}
	return err
}

// retireUnreadable gives up a copy that no longer opens where saved changes need no approval, so an edit of the
// platform still reaches the app. Where they do need it, openErr is returned and the app keeps what it runs with.
func (rt *Router) retireUnreadable(ctx context.Context, name string, st releasedRecordStore, sealed []byte, openErr error) error {
	if _, protected, err := rt.protectedEnvironmentOf(ctx, name); err != nil || protected {
		return errors.Join(openErr, err)
	}
	rt.logger.Warn("api: unreadable released settings retired", slog.String("name", name), slog.String("error", openErr.Error()))
	return st.RetireReleased(ctx, name, sealed)
}

// restartWithEnv restarts name for a value the platform itself rewrote. Only those keys enter the released copy, and
// with expect set only where the copy still holds the value that was replaced. wasDirty is the env latch before the
// platform saved its edit: a latch that edit alone set is cleared, since nothing of it waits.
func (rt *Router) restartWithEnv(ctx context.Context, name string, wasDirty bool, expect, set map[string]string, unset []string) error {
	if err := rt.editReleased(ctx, name, func(s *store.ReleasedSettings) bool {
		changed := false
		for k, v := range set {
			cur, had := s.Env[k]
			if want, checked := expect[k]; (checked && (!had || cur != want)) || (had && cur == v) {
				continue
			}
			if s.Env == nil {
				s.Env = map[string]string{}
			}
			s.Env[k], changed = v, true
		}
		for _, k := range unset {
			if _, had := s.Env[k]; had {
				delete(s.Env, k)
				changed = true
			}
		}
		return changed
	}); err != nil {
		return fmt.Errorf("update released settings: %w", err)
	}
	return rt.restartHeld(ctx, name, !wasDirty)
}

// releasedTier splits a rotation scope into the shared tier it belongs to, "" for the app itself.
func (b rotationBackend) releasedTier(scope string) (string, error) {
	if !secretrotation.IsSharedScope(scope) {
		return "", nil
	}
	if _, err := b.shared(scope); err != nil {
		return "", err
	}
	tier, _, _ := strings.Cut(strings.TrimPrefix(scope, secretrotation.SharedPrefix), ":")
	return tier, nil
}

func (b rotationBackend) editRotated(ctx context.Context, app string, edit func(*store.ReleasedSettings) bool) error {
	err := b.rt.editReleased(ctx, app, edit)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("update released settings of %q: %w", app, err)
	}
	return nil
}

// ApplyRotated puts a rotated value into app's released copy, so a later recreate never brings the old one back.
// scope is the app itself or a shared scope. A key the release never had stays pending. With keepPrevious the value
// it replaces in the copy stays there under the grace name: that is the one the app really ran with, while the
// saved one may be an edit nobody released.
func (b rotationBackend) ApplyRotated(ctx context.Context, app, scope, key, value string, keepPrevious bool) error {
	tier, err := b.releasedTier(scope)
	if err != nil {
		return err
	}
	prev := secretrotation.PreviousKey(key)
	return b.editRotated(ctx, app, func(s *store.ReleasedSettings) bool {
		vars := s.Secrets
		if tier != "" {
			vars = s.Tiers[tier]
		}
		old, released := vars[key]
		if !released || old == value {
			return false
		}
		names := []string{key}
		vars[key] = value
		if keepPrevious {
			vars[prev] = old
			names = append(names, prev)
		}
		for _, k := range names {
			if tier != "" {
				if !slices.Contains(s.TierSecrets, k) {
					s.TierSecrets = append(s.TierSecrets, k)
				}
				continue
			}
			s.Unset = slices.DeleteFunc(s.Unset, func(u string) bool { return u == k })
			if !slices.ContainsFunc(s.SecretEnv, func(r store.SecretEnvRef) bool { return r.Name == k }) {
				s.SecretEnv = append(s.SecretEnv, store.SecretEnvRef{Name: k})
			}
		}
		return true
	})
}

// dropReleasedPrevious removes the expired grace value previousKey from app's released copy and touches nothing else:
// the current value of the secret may still wait for a release.
func (b rotationBackend) dropReleasedPrevious(ctx context.Context, app, scope, previousKey string) error {
	if !secretrotation.IsPreviousKey(previousKey) {
		return nil
	}
	tier, err := b.releasedTier(scope)
	if err != nil {
		return err
	}
	err = b.editRotated(ctx, app, func(s *store.ReleasedSettings) bool {
		vars := s.Secrets
		if tier != "" {
			vars = s.Tiers[tier]
		}
		if _, had := vars[previousKey]; !had {
			return false
		}
		delete(vars, previousKey)
		if tier == "" {
			s.SecretEnv = slices.DeleteFunc(s.SecretEnv, func(r store.SecretEnvRef) bool { return r.Name == previousKey })
		}
		return true
	})
	if errors.Is(err, store.ErrReleasedSettingsUnreadable) {
		// A copy nobody can open hands out no value either, so it must not hold up the expiry.
		b.rt.logger.Warn("api: expired previous secret value left in unreadable released settings", slog.String("name", app), slog.String("error", err.Error()))
		return nil
	}
	return err
}
