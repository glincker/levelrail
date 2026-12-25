package secretrotation

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/store"
)

// Reasons stored on a policy. Fixed strings only: an error from a restart or
// a store call is logged, never persisted, so no value can leak into state.
const (
	ReasonLocked        = "the secret is locked, unlock it to allow rotation"
	ReasonMissing       = "the secret or its app no longer exists"
	ReasonPreviousInUse = "the grace key is already used by another secret"
	ReasonWriteFailed   = "writing the new value failed, nothing was changed"
	ReasonRestartFailed = "the new value is stored but restarting the app failed, retry the restart"
	ReasonUnfinished    = "the new value was not stored: the last rotation has not restarted every app yet. Rotate once without a value to finish it, then send the new value again"

	ActionRotate        = "secret.rotate"
	ActionRestartFailed = "secret.rotate.restart_failed"
	ActionRotateFailed  = "secret.rotate.failed"
	ActionGraceExpired  = "secret.rotate.grace_expired"
	// ActionRotateConsumer is one audit entry per app that picked up a shared value.
	ActionRotateConsumer       = "secret.rotate.consumer"
	ActionRotateConsumerFailed = "secret.rotate.consumer_failed"

	secretByteLen = 32
	systemActor   = "system"
)

// ErrNotAuto is returned when rotation is requested for a policy that is
// not marked auto-rotatable.
var ErrNotAuto = errors.New("secretrotation: policy is not auto-rotatable")

// ErrSameValue means the supplied value is already the stored one. Nothing was changed.
var ErrSameValue = errors.New("secretrotation: the new value is the same as the stored one")

// Store is the policy persistence the engine needs.
type Store interface {
	GetSecretRotationPolicy(ctx context.Context, service, key string) (store.SecretRotationPolicy, error)
	ListSecretRotationPolicies(ctx context.Context, service string) ([]store.SecretRotationPolicy, error)
	SaveSecretRotationProgress(ctx context.Context, p store.SecretRotationPolicy, now time.Time) error
	DeleteSecretRotationPolicy(ctx context.Context, service, key string) (bool, error)
}

// Backend is the secret and app surface rotation acts through.
type Backend interface {
	// AppState reports whether the app exists and whether it is stopped.
	AppState(ctx context.Context, app string) (exists, suspended bool, err error)
	// Value reads a secret in plaintext. Only the engine's rotate path calls it.
	Value(ctx context.Context, app, key string) (string, error)
	SetValue(ctx context.Context, app, key, value string) error
	DeleteValue(ctx context.Context, app, key string) error
	// KeyState reports existence, lock state and last write time without a value.
	KeyState(ctx context.Context, app, key string) (exists, locked bool, updatedAt time.Time, err error)
	// Restart recreates the app through the normal health-gated cutover.
	Restart(ctx context.Context, app string) error
}

// SharedPrefix marks a policy whose service name is a shared variable scope
// (for example "shared:project:<id>") instead of an app.
const SharedPrefix = "shared:"

// IsSharedScope reports whether a policy service name is a shared scope.
func IsSharedScope(service string) bool { return strings.HasPrefix(service, SharedPrefix) }

// SharedBackend lists the apps that consume a shared scope. A backend that
// does not implement it cannot rotate shared variables.
type SharedBackend interface {
	Consumers(ctx context.Context, scope string) ([]string, error)
}

// RestartTracker is an optional backend part that reports whether an app was
// already restarted since a time, so a retry skips consumers that finished.
type RestartTracker interface {
	RestartedSince(ctx context.Context, app string, since time.Time) (bool, error)
}

// RotatedApplier is an optional backend part that puts a rotated value into the settings an app was last released
// with, so a recreate of a held app never starts on the old value. With keepPrevious the value it replaces there
// stays usable for the grace window.
type RotatedApplier interface {
	ApplyRotated(ctx context.Context, app, scope, key, value string, keepPrevious bool) error
}

// applyRotated hands the value a rotation wrote to app's released settings. A value someone saved over it since is
// theirs, not the rotation's, and waits for a release like any other change.
func (e *Engine) applyRotated(ctx context.Context, app string, p store.SecretRotationPolicy) error {
	a, ok := e.Backend.(RotatedApplier)
	if !ok {
		return nil
	}
	// The value is read before its age, so a save in between shows up as an edit.
	value, err := e.Backend.Value(ctx, p.ServiceName, p.EnvKey)
	if err != nil {
		return err
	}
	_, _, updated, err := e.Backend.KeyState(ctx, p.ServiceName, p.EnvKey)
	if err != nil {
		return err
	}
	if p.LastRotatedAt.IsZero() || updated.After(p.LastRotatedAt) {
		return nil
	}
	return a.ApplyRotated(ctx, app, p.ServiceName, p.EnvKey, value, !p.PreviousExpiresAt.IsZero())
}

// ReleaseRotated puts the value RotateValue just wrote into app's released settings without a restart.
func (e *Engine) ReleaseRotated(ctx context.Context, app, key string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, err := e.Store.GetSecretRotationPolicy(ctx, app, key)
	if err != nil {
		return fmt.Errorf("secretrotation: load policy: %w", err)
	}
	return e.applyRotated(ctx, app, p)
}

// AppLocker is an optional backend part for apps nobody may change right now. It
// reports whether app is protected and leaves one note on it per protection.
type AppLocker interface {
	HoldIfLocked(ctx context.Context, app, key string) (bool, error)
}

// appHeld reports whether app must be left alone. An unreadable lock holds too.
func (e *Engine) appHeld(ctx context.Context, app, key string) bool {
	l, ok := e.Backend.(AppLocker)
	if !ok {
		return false
	}
	held, err := l.HoldIfLocked(ctx, app, key)
	if err != nil {
		e.log().Warn("secret rotation: app protection unreadable, left as is", slog.String("app", app), slog.String("key", key), slog.String("error", err.Error()))
		return true
	}
	return held
}

// policyHeld is appHeld for a policy; a shared value waits while any app using it is protected.
func (e *Engine) policyHeld(ctx context.Context, p store.SecretRotationPolicy) bool {
	if !IsSharedScope(p.ServiceName) {
		return e.appHeld(ctx, p.ServiceName, p.EnvKey)
	}
	sb, ok := e.Backend.(SharedBackend)
	if !ok {
		return false
	}
	apps, err := sb.Consumers(ctx, p.ServiceName)
	if err != nil {
		e.log().Warn("secret rotation: list consumers", slog.String("scope", p.ServiceName), slog.String("error", err.Error()))
		return true
	}
	held := false
	for _, app := range apps {
		held = e.appHeld(ctx, app, p.EnvKey) || held
	}
	return held
}

// Auditor records one rotation event. It is never handed a value.
type Auditor interface {
	Record(ctx context.Context, action, app, key, actor string)
}

// Engine runs rotation policies.
type Engine struct {
	Store   Store
	Backend Backend
	Audit   Auditor
	Logger  *slog.Logger
	Now     func() time.Time
	// MaxPerPass bounds scheduled rotations per pass so restarts spread out.
	MaxPerPass int
	// ConsumerBatch caps apps restarted per shared rotation run (live setting,
	// 0 means no cap). The rest stay pending and a repeat call or sweep goes on.
	ConsumerBatch func(ctx context.Context) int
	// ConsumerPause is the wait between two consumer restarts (live setting).
	ConsumerPause func(ctx context.Context) time.Duration
	mu            sync.Mutex
	// skipAudited holds the rotation a skipped app was last audited for, in seconds as stored times lose the rest.
	// Guarded by mu.
	skipAudited map[string]int64
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Engine) log() *slog.Logger {
	if e.Logger != nil {
		return e.Logger
	}
	return slog.Default()
}

func (e *Engine) audit(ctx context.Context, action, app, key, actor string) {
	if e.Audit != nil {
		e.Audit.Record(ctx, action, app, key, actor)
	}
}

func generateValue() (string, error) {
	b := make([]byte, secretByteLen)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("secretrotation: generate value: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Rotate performs one rotation of a policy's secret, as actor. A failure
// before the new value is written leaves every value untouched. A failure
// after leaves the policy in restart_failed so the next pass retries only
// the restart and the failure stays visible.
func (e *Engine) Rotate(ctx context.Context, app, key, actor string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, err := e.Store.GetSecretRotationPolicy(ctx, app, key)
	if err != nil {
		return fmt.Errorf("secretrotation: load policy: %w", err)
	}
	return e.rotateLocked(ctx, p, actor)
}

func (e *Engine) fail(ctx context.Context, p store.SecretRotationPolicy, reason, actor string) error {
	p.State, p.LastError = store.SecretRotationFailed, reason
	if err := e.Store.SaveSecretRotationProgress(ctx, p, e.now()); err != nil {
		e.log().Error("secret rotation: record failure", slog.String("app", p.ServiceName), slog.String("key", p.EnvKey), slog.String("error", err.Error()))
	}
	e.audit(ctx, ActionRotateFailed, p.ServiceName, p.EnvKey, actor)
	return errors.New("secretrotation: " + reason)
}

func (e *Engine) rotateLocked(ctx context.Context, p store.SecretRotationPolicy, actor string) error {
	if !p.AutoRotate {
		return ErrNotAuto
	}
	if p.State == store.SecretRotationRestartFailed || p.State == store.SecretRotationPending {
		return e.retryRestart(ctx, p, actor)
	}
	return e.apply(ctx, p, actor, "", true)
}

// ConflictError is a refused rotation that left the stored value and the progress as they were.
type ConflictError struct {
	Reason string
	// Apps still wait for the restart of an earlier rotation.
	Apps []string
}

func (e *ConflictError) Error() string { return "secretrotation: " + e.Reason }

// NotAppliedError names the apps a shared rotation left on the old value because their released settings could not
// take the new one. The other apps got it.
type NotAppliedError struct {
	Apps []string
	Err  error
}

func (e *NotAppliedError) Error() string {
	return "not updated: [" + strings.Join(e.Apps, ", ") + "]: " + e.Err.Error()
}

func (e *NotAppliedError) Unwrap() error { return e.Err }

// RotateOutcome says what a requested rotation did beyond storing the value.
type RotateOutcome struct {
	// RestartsOnly means an earlier rotation was finished and no new value was written.
	RestartsOnly bool
	// Held are the protected apps that still run on an older value.
	Held []string
}

// RotateNow rotates a policy on request, whether or not it is auto-rotatable, then restarts its
// consumers. Without a value it finishes restarts an earlier run left open; a supplied value it
// cannot store is a ConflictError. Protected apps alone never block a new value.
func (e *Engine) RotateNow(ctx context.Context, app, key, value, actor string) (RotateOutcome, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, err := e.Store.GetSecretRotationPolicy(ctx, app, key)
	if err != nil {
		return RotateOutcome{}, fmt.Errorf("secretrotation: load policy: %w", err)
	}
	if p.State != store.SecretRotationRestartFailed && p.State != store.SecretRotationPending {
		if err := e.apply(ctx, p, actor, value, true); err != nil {
			return RotateOutcome{}, err
		}
		return RotateOutcome{Held: e.heldConsumers(ctx, app, key)}, nil
	}
	open, held := []string{p.ServiceName}, []string(nil)
	if IsSharedScope(p.ServiceName) {
		if open, held, err = e.unfinishedConsumers(ctx, p); err != nil {
			return RotateOutcome{}, fmt.Errorf("secretrotation: list unfinished apps: %w", err)
		}
	}
	if len(open) == 0 && (value != "" || len(held) > 0) {
		if err := e.applyOverHeld(ctx, p, actor, value); err != nil {
			return RotateOutcome{}, err
		}
		return RotateOutcome{Held: e.heldConsumers(ctx, app, key)}, nil
	}
	if value != "" && !e.alreadyStored(ctx, p, value) {
		e.audit(ctx, ActionRotateFailed, p.ServiceName, p.EnvKey, actor)
		return RotateOutcome{}, &ConflictError{Reason: ReasonUnfinished, Apps: open}
	}
	if err := e.retryRestart(ctx, p, actor); err != nil {
		return RotateOutcome{}, err
	}
	return RotateOutcome{RestartsOnly: true, Held: e.heldConsumers(ctx, app, key)}, nil
}

// applyOverHeld rotates while protected apps wait for an earlier rotation. A refusal puts the progress
// back, or those apps would never be restarted after their unprotect.
func (e *Engine) applyOverHeld(ctx context.Context, p store.SecretRotationPolicy, actor, value string) error {
	err := e.apply(ctx, p, actor, value, true)
	if err == nil || errors.Is(err, ErrSameValue) {
		return err
	}
	after, gerr := e.Store.GetSecretRotationPolicy(ctx, p.ServiceName, p.EnvKey)
	if gerr != nil || after.State != store.SecretRotationFailed {
		return err
	}
	if serr := e.Store.SaveSecretRotationProgress(ctx, p, e.now()); serr != nil {
		return fmt.Errorf("secretrotation: save progress: %w", serr)
	}
	return &ConflictError{Reason: after.LastError}
}

// alreadyStored lets a repeat of the same call finish its restarts. A locked secret never says whether a guess was right.
func (e *Engine) alreadyStored(ctx context.Context, p store.SecretRotationPolicy, value string) bool {
	exists, locked, _, err := e.Backend.KeyState(ctx, p.ServiceName, p.EnvKey)
	if err != nil || !exists || locked {
		return false
	}
	stored, err := e.Backend.Value(ctx, p.ServiceName, p.EnvKey)
	return err == nil && subtle.ConstantTimeCompare([]byte(stored), []byte(value)) == 1
}

// unfinishedConsumers lists the running apps not restarted since the last rotation, protected ones apart.
func (e *Engine) unfinishedConsumers(ctx context.Context, p store.SecretRotationPolicy) (open, held []string, err error) {
	sb, ok := e.Backend.(SharedBackend)
	if !ok {
		return nil, nil, errors.New("shared scopes are not supported")
	}
	apps, err := sb.Consumers(ctx, p.ServiceName)
	if err != nil {
		return nil, nil, err
	}
	tracker, _ := e.Backend.(RestartTracker)
	for _, app := range apps {
		if tracker != nil && !p.LastRotatedAt.IsZero() {
			done, err := tracker.RestartedSince(ctx, app, p.LastRotatedAt)
			if err != nil {
				return nil, nil, err
			}
			if done {
				continue
			}
		}
		exists, suspended, err := e.Backend.AppState(ctx, app)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case !exists || suspended:
		case e.appHeld(ctx, app, p.EnvKey):
			held = append(held, app)
		default:
			open = append(open, app)
		}
	}
	return open, held, nil
}

// heldConsumers names the protected apps a finished run left on an older value.
func (e *Engine) heldConsumers(ctx context.Context, service, key string) []string {
	if !IsSharedScope(service) {
		return nil
	}
	p, err := e.Store.GetSecretRotationPolicy(ctx, service, key)
	if err != nil || p.State != store.SecretRotationPending {
		return nil
	}
	_, held, err := e.unfinishedConsumers(ctx, p)
	if err != nil {
		e.log().Warn("secret rotation: list protected apps", slog.String("scope", service), slog.String("key", key), slog.String("error", err.Error()))
	}
	return held
}

// RotateValue writes a new value for a secret (value, or a generated one
// when empty) without restarting the app, so the caller can offer a redeploy.
// The policy must already exist; it carries the grace window and progress.
func (e *Engine) RotateValue(ctx context.Context, app, key, value, actor string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, err := e.Store.GetSecretRotationPolicy(ctx, app, key)
	if err != nil {
		return fmt.Errorf("secretrotation: load policy: %w", err)
	}
	return e.apply(ctx, p, actor, value, false)
}

func (e *Engine) apply(ctx context.Context, p store.SecretRotationPolicy, actor, value string, restart bool) error {
	exists, locked, _, err := e.Backend.KeyState(ctx, p.ServiceName, p.EnvKey)
	if err != nil {
		return fmt.Errorf("secretrotation: read key state: %w", err)
	}
	if !exists {
		return e.fail(ctx, p, ReasonMissing, actor)
	}
	if locked {
		return e.fail(ctx, p, ReasonLocked, actor)
	}
	prevKey := PreviousKey(p.EnvKey)
	keepPrevious := p.GraceHours > 0
	if keepPrevious {
		prevExists, _, _, perr := e.Backend.KeyState(ctx, p.ServiceName, prevKey)
		if perr != nil {
			return fmt.Errorf("secretrotation: read grace key state: %w", perr)
		}
		if prevExists && p.PreviousExpiresAt.IsZero() {
			return e.fail(ctx, p, ReasonPreviousInUse, actor)
		}
	}
	old, err := e.Backend.Value(ctx, p.ServiceName, p.EnvKey)
	if err != nil {
		return e.fail(ctx, p, ReasonMissing, actor)
	}
	// After the lock check, so a locked secret answers the same for a right and a wrong guess. Audited like
	// any refusal, but the policy keeps its state.
	if value != "" && subtle.ConstantTimeCompare([]byte(old), []byte(value)) == 1 {
		e.audit(ctx, ActionRotateFailed, p.ServiceName, p.EnvKey, actor)
		return ErrSameValue
	}
	next := value
	if next == "" {
		if next, err = generateValue(); err != nil {
			return err
		}
	}
	if keepPrevious {
		if err := e.Backend.SetValue(ctx, p.ServiceName, prevKey, old); err != nil {
			e.log().Error("secret rotation: store previous value", slog.String("app", p.ServiceName), slog.String("key", p.EnvKey), slog.String("error", err.Error()))
			return e.fail(ctx, p, ReasonWriteFailed, actor)
		}
	}
	// Progress is saved before the new value lands so a crash between the
	// two leaves a retryable restart, never a changed value nobody tracks.
	now := e.now()
	pending := p
	pending.LastRotatedAt = now
	pending.State, pending.LastError = store.SecretRotationPending, ""
	pending.PreviousExpiresAt = time.Time{}
	if keepPrevious {
		pending.PreviousExpiresAt = now.Add(time.Duration(p.GraceHours) * time.Hour)
	}
	if err := e.Store.SaveSecretRotationProgress(ctx, pending, now); err != nil {
		e.cleanupPrevious(ctx, p, keepPrevious)
		return fmt.Errorf("secretrotation: save progress: %w", err)
	}
	if err := e.Backend.SetValue(ctx, p.ServiceName, p.EnvKey, next); err != nil {
		e.log().Error("secret rotation: write new value", slog.String("app", p.ServiceName), slog.String("key", p.EnvKey), slog.String("error", err.Error()))
		e.cleanupPrevious(ctx, p, keepPrevious)
		return e.fail(ctx, p, ReasonWriteFailed, actor)
	}
	e.audit(ctx, ActionRotate, p.ServiceName, p.EnvKey, actor)
	// The rotation's time is that of the stored value, so a later pass can tell a value saved by hand apart.
	if _, _, updated, serr := e.Backend.KeyState(ctx, p.ServiceName, p.EnvKey); serr == nil && updated.After(pending.LastRotatedAt) {
		pending.LastRotatedAt = updated
		if err := e.Store.SaveSecretRotationProgress(ctx, pending, e.now()); err != nil {
			e.log().Warn("secret rotation: record value time", slog.String("app", p.ServiceName), slog.String("key", p.EnvKey), slog.String("error", err.Error()))
		}
	}
	if restart {
		return e.retryRestart(ctx, pending, actor)
	}
	pending.State = store.SecretRotationIdle
	if err := e.Store.SaveSecretRotationProgress(ctx, pending, e.now()); err != nil {
		return fmt.Errorf("secretrotation: save progress: %w", err)
	}
	return nil
}

func (e *Engine) cleanupPrevious(ctx context.Context, p store.SecretRotationPolicy, kept bool) {
	if !kept {
		return
	}
	if err := e.Backend.DeleteValue(ctx, p.ServiceName, PreviousKey(p.EnvKey)); err != nil {
		e.log().Warn("secret rotation: remove unused previous value", slog.String("app", p.ServiceName), slog.String("key", p.EnvKey), slog.String("error", err.Error()))
	}
}

func (e *Engine) retryRestart(ctx context.Context, p store.SecretRotationPolicy, actor string) error {
	if IsSharedScope(p.ServiceName) {
		return e.restartConsumers(ctx, p, actor)
	}
	exists, suspended, err := e.Backend.AppState(ctx, p.ServiceName)
	if err != nil {
		return e.restartFailed(ctx, p, actor, err)
	}
	if !exists {
		return e.fail(ctx, p, ReasonMissing, actor)
	}
	if err := e.applyRotated(ctx, p.ServiceName, p); err != nil {
		return e.restartFailed(ctx, p, actor, err)
	}
	if !suspended {
		if err := e.Backend.Restart(ctx, p.ServiceName); err != nil {
			return e.restartFailed(ctx, p, actor, err)
		}
	}
	p.State, p.LastError = store.SecretRotationIdle, ""
	if err := e.Store.SaveSecretRotationProgress(ctx, p, e.now()); err != nil {
		return fmt.Errorf("secretrotation: save progress: %w", err)
	}
	return nil
}

// restartConsumers restarts each consumer of a shared variable one at a time
// and stops at the first failure so one bad app never takes the rest down. An app that
// cannot take the value is not restarted at all, so the others still get theirs.
func (e *Engine) restartConsumers(ctx context.Context, p store.SecretRotationPolicy, actor string) error {
	sb, ok := e.Backend.(SharedBackend)
	if !ok {
		return e.fail(ctx, p, ReasonMissing, actor)
	}
	apps, err := sb.Consumers(ctx, p.ServiceName)
	if err != nil {
		return e.restartFailed(ctx, p, actor, err)
	}
	tracker, _ := e.Backend.(RestartTracker)
	batch := 0
	if e.ConsumerBatch != nil {
		batch = e.ConsumerBatch(ctx)
	}
	var pause time.Duration
	if e.ConsumerPause != nil {
		pause = e.ConsumerPause(ctx)
	}
	var updated []string
	var skipped NotAppliedError
	// Every sweep comes back to a skipped app, so it is audited once per rotation.
	news := actor != systemActor
	skip := func(app string, err error) {
		id := p.ServiceName + "/" + p.EnvKey + "/" + app
		if last, seen := e.skipAudited[id]; !seen || last != p.LastRotatedAt.Unix() {
			if e.skipAudited == nil {
				e.skipAudited = map[string]int64{}
			}
			e.skipAudited[id], news = p.LastRotatedAt.Unix(), true
			e.audit(ctx, ActionRotateConsumerFailed, app, p.EnvKey, actor)
		}
		skipped.Apps, skipped.Err = append(skipped.Apps, app), errors.Join(skipped.Err, err)
	}
	held := false
	for i, app := range apps {
		if tracker != nil && !p.LastRotatedAt.IsZero() {
			done, terr := tracker.RestartedSince(ctx, app, p.LastRotatedAt)
			if terr != nil {
				return e.restartFailed(ctx, p, actor, terr)
			}
			if done {
				continue
			}
		}
		exists, suspended, serr := e.Backend.AppState(ctx, app)
		if serr != nil {
			return e.restartFailed(ctx, p, actor, serr)
		}
		if !exists {
			continue
		}
		if suspended {
			// It starts later, and must not start on the old value.
			if aerr := e.applyRotated(ctx, app, p); aerr != nil {
				skip(app, aerr)
			}
			continue
		}
		if e.appHeld(ctx, app, p.EnvKey) {
			held = true
			continue
		}
		if len(updated) > 0 && pause > 0 {
			if werr := sleepCtx(ctx, pause); werr != nil {
				return e.restartFailed(ctx, p, actor, werr)
			}
		}
		if aerr := e.applyRotated(ctx, app, p); aerr != nil {
			skip(app, aerr)
			continue
		}
		if rerr := e.Backend.Restart(ctx, app); rerr != nil {
			e.audit(ctx, ActionRotateConsumerFailed, app, p.EnvKey, actor)
			cause := fmt.Errorf("%s failed, apps updated so far: [%s]: %w", app, strings.Join(updated, ", "), rerr)
			if len(skipped.Apps) > 0 {
				cause = errors.Join(cause, &skipped)
			}
			return e.restartFailed(ctx, p, actor, cause)
		}
		e.audit(ctx, ActionRotateConsumer, app, p.EnvKey, actor)
		updated = append(updated, app)
		if batch > 0 && len(updated) >= batch && i < len(apps)-1 {
			if len(skipped.Apps) > 0 {
				break
			}
			p.State, p.LastError = store.SecretRotationPending, ""
			if err := e.Store.SaveSecretRotationProgress(ctx, p, e.now()); err != nil {
				return fmt.Errorf("secretrotation: save progress: %w", err)
			}
			return nil
		}
	}
	if len(skipped.Apps) > 0 {
		// Stays open, so a later sweep tries them again and reaches the apps of the next batch.
		if !news {
			return e.leaveOpen(ctx, p, &skipped)
		}
		return e.restartFailed(ctx, p, actor, &skipped)
	}
	p.State, p.LastError = store.SecretRotationIdle, ""
	if held {
		// Stays pending, so a later sweep restarts the protected apps once they are open again.
		p.State = store.SecretRotationPending
	}
	if err := e.Store.SaveSecretRotationProgress(ctx, p, e.now()); err != nil {
		return fmt.Errorf("secretrotation: save progress: %w", err)
	}
	return nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (e *Engine) restartFailed(ctx context.Context, p store.SecretRotationPolicy, actor string, cause error) error {
	err := e.leaveOpen(ctx, p, cause)
	e.audit(ctx, ActionRestartFailed, p.ServiceName, p.EnvKey, actor)
	return err
}

// leaveOpen is restartFailed without the audit entry.
func (e *Engine) leaveOpen(ctx context.Context, p store.SecretRotationPolicy, cause error) error {
	e.log().Error("secret rotation: restart failed", slog.String("app", p.ServiceName), slog.String("key", p.EnvKey), slog.String("error", cause.Error()))
	p.State, p.LastError = store.SecretRotationRestartFailed, ReasonRestartFailed
	if err := e.Store.SaveSecretRotationProgress(ctx, p, e.now()); err != nil {
		e.log().Error("secret rotation: record restart failure", slog.String("app", p.ServiceName), slog.String("key", p.EnvKey), slog.String("error", err.Error()))
	}
	return fmt.Errorf("secretrotation: %s: %w", ReasonRestartFailed, cause)
}

// Sweep runs one pass: retry stuck restarts, expire grace values, rotate
// what is due. It returns how many scheduled rotations it started.
func (e *Engine) Sweep(ctx context.Context) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	policies, err := e.Store.ListSecretRotationPolicies(ctx, "")
	if err != nil {
		e.log().Error("secret rotation: list policies", slog.String("error", err.Error()))
		return 0
	}
	limit := e.MaxPerPass
	if limit <= 0 {
		limit = DefaultMaxPerRun
	}
	now := e.now()
	rotated := 0
	for _, p := range policies {
		if ctx.Err() != nil {
			break
		}
		if e.dropIfAppGone(ctx, p) {
			continue
		}
		expired := !p.PreviousExpiresAt.IsZero() && !now.Before(p.PreviousExpiresAt)
		if p.State == store.SecretRotationRestartFailed || p.State == store.SecretRotationPending {
			// One app that stays open must not keep the old value usable for all the others.
			if expired && IsSharedScope(p.ServiceName) && !e.policyHeld(ctx, p) {
				p = e.expireGrace(ctx, p)
			}
			// A shared scope skips its protected apps one by one while restarting the others.
			if IsSharedScope(p.ServiceName) || !e.policyHeld(ctx, p) {
				_ = e.retryRestart(ctx, p, systemActor)
			}
			continue
		}
		if expired {
			if e.policyHeld(ctx, p) {
				continue
			}
			p = e.expireGrace(ctx, p)
		}
		if p.State != store.SecretRotationIdle || !p.AutoRotate || rotated >= limit {
			continue
		}
		_, _, updated, kerr := e.Backend.KeyState(ctx, p.ServiceName, p.EnvKey)
		if kerr != nil {
			continue
		}
		due := NextDue(Basis(p.LastRotatedAt, updated), p.IntervalDays)
		if due.IsZero() || now.Before(due) || e.policyHeld(ctx, p) {
			continue
		}
		rotated++
		if err := e.rotateLocked(ctx, p, systemActor); err != nil {
			e.log().Warn("secret rotation: scheduled rotation did not complete", slog.String("app", p.ServiceName), slog.String("key", p.EnvKey))
		}
	}
	return rotated
}

// AppCreatedAter is an optional Backend capability: when it knows the app's
// creation time, a policy older than the app is treated as left over from a
// deleted app of the same name.
type AppCreatedAter interface {
	AppCreatedAt(ctx context.Context, app string) (time.Time, error)
}

func (e *Engine) dropIfAppGone(ctx context.Context, p store.SecretRotationPolicy) bool {
	if IsSharedScope(p.ServiceName) {
		return false
	}
	exists, _, err := e.Backend.AppState(ctx, p.ServiceName)
	if err != nil {
		return false
	}
	if exists && !e.policyPredatesApp(ctx, p) {
		return false
	}
	if _, err := e.Store.DeleteSecretRotationPolicy(ctx, p.ServiceName, p.EnvKey); err != nil {
		e.log().Warn("secret rotation: drop policy of deleted app", slog.String("app", p.ServiceName), slog.String("error", err.Error()))
	}
	return true
}

func (e *Engine) policyPredatesApp(ctx context.Context, p store.SecretRotationPolicy) bool {
	c, ok := e.Backend.(AppCreatedAter)
	if !ok || p.CreatedAt.IsZero() {
		return false
	}
	created, err := c.AppCreatedAt(ctx, p.ServiceName)
	return err == nil && !created.IsZero() && p.CreatedAt.Before(created)
}

// expireGrace removes the previous value and returns p as it is stored afterwards.
func (e *Engine) expireGrace(ctx context.Context, p store.SecretRotationPolicy) store.SecretRotationPolicy {
	if err := e.Backend.DeleteValue(ctx, p.ServiceName, PreviousKey(p.EnvKey)); err != nil {
		e.log().Warn("secret rotation: expire previous value", slog.String("app", p.ServiceName), slog.String("key", p.EnvKey), slog.String("error", err.Error()))
		return p
	}
	done := p
	done.PreviousExpiresAt = time.Time{}
	if err := e.Store.SaveSecretRotationProgress(ctx, done, e.now()); err != nil {
		e.log().Warn("secret rotation: record grace expiry", slog.String("app", p.ServiceName), slog.String("key", p.EnvKey), slog.String("error", err.Error()))
		return p
	}
	e.audit(ctx, ActionGraceExpired, p.ServiceName, p.EnvKey, systemActor)
	return done
}

// Run sweeps at boot and then every interval until ctx ends.
func (e *Engine) Run(ctx context.Context, interval time.Duration) error {
	loop := footprint.Track("secret rotation sweep", interval)
	defer loop.Active()()
	sweep := func() {
		start := time.Now()
		e.Sweep(ctx)
		loop.Observe(start, nil)
	}
	sweep()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			sweep()
		}
	}
}
