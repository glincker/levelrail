package secrets

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// Store is the narrow surface Manager needs from internal/store, so
// tests can fake it without a real database.
type Store interface {
	GetServiceDEK(ctx context.Context, serviceName string) ([]byte, error)
	SaveServiceDEK(ctx context.Context, serviceName string, wrappedDEK []byte) error
	GetSecretValue(ctx context.Context, serviceName, envKey string) ([]byte, error)
	SaveSecretValue(ctx context.Context, serviceName, envKey string, ciphertext []byte) error
	HasSecretValue(ctx context.Context, serviceName, envKey string) (bool, error)
	HasSecretValueForServices(ctx context.Context, serviceNames []string, envKey string) (map[string]bool, error)
	DeleteServiceSecrets(ctx context.Context, serviceName string) error
	DeleteSecretValue(ctx context.Context, serviceName, envKey string) (bool, error)
	ListSecretKeys(ctx context.Context, serviceName string) ([]store.SecretKeyInfo, error)
	GetSecretKeyLocked(ctx context.Context, serviceName, envKey string) (exists, locked bool, err error)
	SetSecretLocked(ctx context.Context, serviceName, envKey string, locked bool) error
	GetSecretBuildTime(ctx context.Context, serviceName, envKey string) (exists, buildTime bool, err error)
	SetSecretBuildTime(ctx context.Context, serviceName, envKey string, buildTime bool) error
	// RotateServiceDEKs rewraps every stored DEK in one transaction; any
	// rewrap error rolls the whole rotation back.
	RotateServiceDEKs(ctx context.Context, rewrap func(serviceName string, wrapped []byte) ([]byte, error)) error
	GetMasterKeyRotatedAt(ctx context.Context) (rotatedAt time.Time, ok bool, err error)
	CountSecretValuesByPrefix(ctx context.Context, prefix []byte) (total, withPrefix int, err error)
	ListSecretCiphertexts(ctx context.Context, afterService, afterKey string, limit int) ([]store.SecretCiphertext, error)
	// ReplaceSecretCiphertext swaps old for replacement only while the row
	// still holds old, so a concurrent SetValue is never clobbered.
	ReplaceSecretCiphertext(ctx context.Context, serviceName, envKey string, old, replacement []byte) (bool, error)
}

// ScopeServiceSecret is the Binding scope of every value Manager stores.
const ScopeServiceSecret = "service_secret"

// ErrValueNotFound means no secret value has been set for a given
// (service, env key) pair, whether the DEK or the ciphertext is missing.
var ErrValueNotFound error = valueNotFound{}

// valueNotFound carries a marker method so leaf packages can match it without importing this one.
type valueNotFound struct{}

func (valueNotFound) Error() string        { return "secrets: value not found" }
func (valueNotFound) SecretValueNotFound() {}

// ErrSecretLocked is returned by SetValueGuarded when overwriting an
// existing, locked value without overwriteLocked=true; callers surface
// it as a 409.
var ErrSecretLocked = errors.New("secrets: value is locked")

// ErrLegacyRejected is returned by Resolve for a legacy unbound
// ciphertext when the Manager was built WithRequireBound(true).
var ErrLegacyRejected = errors.New("secrets: legacy unbound ciphertext rejected")

// Manager combines a MasterKey with a Store to provide per-app envelope
// encryption end to end, binding every value to its (service, key) slot.
type Manager struct {
	store Store
	// mu guards mk: RotateMasterKey holds the write lock for the whole
	// rotation so nothing reads or wraps under the old key mid-rotation.
	mu sync.RWMutex
	mk *MasterKey
	// valueMu keeps SetValue's encrypt-then-save atomic against DEK rotation. Lock order: valueMu, then mu.
	valueMu sync.RWMutex

	logger       *slog.Logger
	requireBound bool
	legacySeen   sync.Map
	// migrated records namespaces and slots already relocated this process.
	migrated sync.Map
	rebindMu sync.Mutex
}

// ManagerOption configures a Manager.
type ManagerOption func(*Manager)

// WithLogger sets the logger Manager uses for legacy-format notices.
func WithLogger(l *slog.Logger) ManagerOption {
	return func(m *Manager) {
		if l != nil {
			m.logger = l
		}
	}
}

// WithRequireBound makes Resolve reject legacy unbound ciphertexts.
func WithRequireBound(require bool) ManagerOption {
	return func(m *Manager) { m.requireBound = require }
}

// NewManager builds a Manager around mk, the control plane's in-memory
// master key.
func NewManager(store Store, mk *MasterKey, opts ...ManagerOption) *Manager {
	m := &Manager{store: store, mk: mk, logger: slog.New(slog.DiscardHandler)}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

func slotBinding(serviceName, envKey string) Binding {
	return Binding{Scope: ScopeServiceSecret, Owner: serviceName, Key: envKey}
}

// SetValue encrypts plaintext under serviceName's DEK, generating one on
// first use, and persists only the ciphertext.
func (m *Manager) SetValue(ctx context.Context, serviceName, envKey, plaintext string) error {
	m.migrateLegacy(ctx, serviceName, envKey)
	return m.setValue(ctx, serviceName, envKey, plaintext)
}

// SetValueWith is SetValue with the caller's own save, so the ciphertext can join a larger store
// transaction. save runs under the rotation lock and must not call back into the Manager.
func (m *Manager) SetValueWith(ctx context.Context, serviceName, envKey, plaintext string, save func(ciphertext []byte) error) error {
	m.migrateLegacy(ctx, serviceName, envKey)
	return m.setValueWith(ctx, serviceName, envKey, plaintext, save)
}

func (m *Manager) setValue(ctx context.Context, serviceName, envKey, plaintext string) error {
	return m.setValueWith(ctx, serviceName, envKey, plaintext, func(ciphertext []byte) error {
		return m.store.SaveSecretValue(ctx, serviceName, envKey, ciphertext)
	})
}

func (m *Manager) setValueWith(ctx context.Context, serviceName, envKey, plaintext string, save func(ciphertext []byte) error) error {
	m.valueMu.RLock()
	defer m.valueMu.RUnlock()
	dek, err := m.dekFor(ctx, serviceName)
	if err != nil {
		return err
	}

	ciphertext, err := EncryptValue(dek, slotBinding(serviceName, envKey), plaintext)
	if err != nil {
		return fmt.Errorf("secrets: encrypt value for %q/%q: %w", serviceName, envKey, err)
	}

	if err := save(ciphertext); err != nil {
		return fmt.Errorf("secrets: save value for %q/%q: %w", serviceName, envKey, err)
	}
	secretmask.AddNamed(serviceName, envKey, plaintext)
	return nil
}

// SetValueGuarded is SetValue that refuses, with ErrSecretLocked, to
// overwrite an existing locked value unless overwriteLocked is true.
func (m *Manager) SetValueGuarded(ctx context.Context, serviceName, envKey, plaintext string, overwriteLocked bool) error {
	exists, locked, err := m.store.GetSecretKeyLocked(ctx, serviceName, envKey)
	if err != nil {
		return fmt.Errorf("secrets: check locked state for %q/%q: %w", serviceName, envKey, err)
	}
	if exists && locked && !overwriteLocked {
		return ErrSecretLocked
	}
	return m.SetValue(ctx, serviceName, envKey, plaintext)
}

// ListKeys returns every secret key set for serviceName with its locked
// state, never a value.
func (m *Manager) ListKeys(ctx context.Context, serviceName string) ([]store.SecretKeyInfo, error) {
	m.migrateLegacyNamespace(ctx, serviceName)
	keys, err := m.store.ListSecretKeys(ctx, serviceName)
	if err != nil {
		return nil, fmt.Errorf("secrets: list keys for %q: %w", serviceName, err)
	}
	// File content slots are managed through the files API, never as env.
	visible := keys[:0]
	for _, k := range keys {
		if !store.IsFileSecretKey(k.Key) {
			visible = append(visible, k)
		}
	}
	return visible, nil
}

// SetLocked toggles (serviceName, envKey)'s locked flag, reversible in
// either direction. Returns store.ErrSecretValueNotFound if no value has
// been set for that key yet.
func (m *Manager) SetLocked(ctx context.Context, serviceName, envKey string, locked bool) error {
	if err := m.store.SetSecretLocked(ctx, serviceName, envKey, locked); err != nil {
		return fmt.Errorf("secrets: set locked for %q/%q: %w", serviceName, envKey, err)
	}
	return nil
}

// Resolve decrypts and returns the plaintext value for (serviceName,
// envKey), or ErrValueNotFound if none was ever set. A ciphertext bound
// to any other slot fails with ErrBindingMismatch. Callers must never
// persist what this returns.
func (m *Manager) Resolve(ctx context.Context, serviceName, envKey string) (string, error) {
	v, err := m.resolve(ctx, serviceName, envKey)
	if !errors.Is(err, ErrValueNotFound) {
		return v, err
	}
	if m.migrateLegacy(ctx, serviceName, envKey) {
		return m.resolve(ctx, serviceName, envKey)
	}
	if legacy, ok := legacyFor(serviceName, envKey); ok {
		return m.resolve(ctx, legacy, envKey)
	}
	return v, err
}

func (m *Manager) resolve(ctx context.Context, serviceName, envKey string) (string, error) {
	wrapped, err := m.store.GetServiceDEK(ctx, serviceName)
	if errors.Is(err, store.ErrServiceDEKNotFound) {
		return "", ErrValueNotFound
	}
	if err != nil {
		return "", fmt.Errorf("secrets: get DEK for %q: %w", serviceName, err)
	}

	ciphertext, err := m.store.GetSecretValue(ctx, serviceName, envKey)
	if errors.Is(err, store.ErrSecretValueNotFound) {
		return "", ErrValueNotFound
	}
	if err != nil {
		return "", fmt.Errorf("secrets: get value for %q/%q: %w", serviceName, envKey, err)
	}

	dek, err := m.masterKey().UnwrapDEK(WrappedDEK(wrapped))
	if err != nil {
		return "", fmt.Errorf("secrets: unwrap DEK for %q: %w", serviceName, err)
	}

	plaintext, legacy, err := DecryptValue(dek, slotBinding(serviceName, envKey), ciphertext)
	if err != nil {
		return "", fmt.Errorf("secrets: decrypt value for %q/%q: %w", serviceName, envKey, err)
	}
	if legacy {
		if m.requireBound {
			return "", fmt.Errorf("secrets: decrypt value for %q/%q: %w", serviceName, envKey, ErrLegacyRejected)
		}
		m.noteLegacy(serviceName, envKey)
	}
	secretmask.AddNamed(serviceName, envKey, plaintext)
	return plaintext, nil
}

// noteLegacy logs a legacy read once per slot per process, not per read.
func (m *Manager) noteLegacy(serviceName, envKey string) {
	if _, seen := m.legacySeen.LoadOrStore(serviceName+"\x00"+envKey, struct{}{}); seen {
		return
	}
	m.logger.Debug("secrets: read a legacy unbound ciphertext, run secrets rebind to bind it",
		slog.String("scope", ScopeServiceSecret), slog.String("key", envKey))
}

// Exists reports whether a value has been set for (serviceName, envKey),
// without decrypting it.
func (m *Manager) Exists(ctx context.Context, serviceName, envKey string) (bool, error) {
	ok, err := m.exists(ctx, serviceName, envKey)
	if ok || err != nil {
		return ok, err
	}
	m.migrateLegacy(ctx, serviceName, envKey)
	return m.exists(ctx, serviceName, envKey)
}

func (m *Manager) exists(ctx context.Context, serviceName, envKey string) (bool, error) {
	ok, err := m.store.HasSecretValue(ctx, serviceName, envKey)
	if err != nil {
		return false, fmt.Errorf("secrets: check value for %q/%q: %w", serviceName, envKey, err)
	}
	return ok, nil
}

// ExistsForServices reports, for every name in serviceNames, whether a
// value has been set for (name, envKey), without decrypting it, via one
// batched store call instead of an Exists call per service.
func (m *Manager) ExistsForServices(ctx context.Context, serviceNames []string, envKey string) (map[string]bool, error) {
	out, err := m.store.HasSecretValueForServices(ctx, serviceNames, envKey)
	if err != nil {
		return nil, fmt.Errorf("secrets: check value for %d services/%q: %w", len(serviceNames), envKey, err)
	}
	return out, nil
}

// DeleteValue removes one stored value and keeps the namespace's DEK. Idempotent.
func (m *Manager) DeleteValue(ctx context.Context, serviceName, envKey string) error {
	m.migrateLegacy(ctx, serviceName, envKey)
	return m.deleteValue(ctx, serviceName, envKey)
}

func (m *Manager) deleteValue(ctx context.Context, serviceName, envKey string) error {
	if _, err := m.store.DeleteSecretValue(ctx, serviceName, envKey); err != nil {
		return fmt.Errorf("secrets: delete value for %q/%q: %w", serviceName, envKey, err)
	}
	return nil
}

// DeleteAll permanently removes every value and the wrapped DEK for
// serviceName, so nothing set under it can ever be decrypted again.
func (m *Manager) DeleteAll(ctx context.Context, serviceName string) error {
	m.migrateLegacyNamespace(ctx, serviceName)
	if err := m.store.DeleteServiceSecrets(ctx, serviceName); err != nil {
		return fmt.Errorf("secrets: delete all values for %q: %w", serviceName, err)
	}
	return nil
}

// dekFor returns serviceName's raw DEK, generating and persisting a new
// wrapped one on first use. An existing DEK is never replaced.
func (m *Manager) dekFor(ctx context.Context, serviceName string) ([]byte, error) {
	mk := m.masterKey()

	wrapped, err := m.store.GetServiceDEK(ctx, serviceName)
	if err == nil {
		return mk.UnwrapDEK(WrappedDEK(wrapped))
	}
	if !errors.Is(err, store.ErrServiceDEKNotFound) {
		return nil, fmt.Errorf("secrets: get DEK for %q: %w", serviceName, err)
	}

	raw, newlyWrapped, err := mk.GenerateDEK()
	if err != nil {
		return nil, fmt.Errorf("secrets: generate DEK for %q: %w", serviceName, err)
	}
	if err := m.store.SaveServiceDEK(ctx, serviceName, newlyWrapped); err != nil {
		return nil, fmt.Errorf("secrets: save DEK for %q: %w", serviceName, err)
	}
	return raw, nil
}

func (m *Manager) masterKey() *MasterKey {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.mk
}

// RotateMasterKey re-wraps every stored DEK from the active master key to
// newMasterKey (a serialized age identity), then swaps the active key. On
// any failure nothing changes: the DB rotation is one transaction and
// the in-memory key is only swapped after it commits.
func (m *Manager) RotateMasterKey(ctx context.Context, newMasterKey string) (time.Time, error) {
	newKey, err := LoadMasterKey(newMasterKey)
	if err != nil {
		return time.Time{}, fmt.Errorf("secrets: rotate master key: load new key: %w", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := RotateStoredDEKs(ctx, m.store, m.mk, newKey); err != nil {
		return time.Time{}, err
	}
	m.mk = newKey

	rotatedAt, ok, err := m.store.GetMasterKeyRotatedAt(ctx)
	if err != nil || !ok {
		return time.Now().UTC(), nil
	}
	return rotatedAt, nil
}

// GetMasterKeyRotatedAt returns the last time RotateMasterKey succeeded,
// or ok=false if it never has.
func (m *Manager) GetMasterKeyRotatedAt(ctx context.Context) (time.Time, bool, error) {
	rotatedAt, ok, err := m.store.GetMasterKeyRotatedAt(ctx)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("secrets: get master key rotated at: %w", err)
	}
	return rotatedAt, ok, nil
}

// BuildEnabled reports whether the secret may be mounted by build.secrets.
// A missing secret is not enabled; any lookup error is returned so callers
// fail closed.
func (m *Manager) BuildEnabled(ctx context.Context, serviceName, envKey string) (bool, error) {
	exists, enabled, err := m.store.GetSecretBuildTime(ctx, serviceName, envKey)
	if err != nil {
		return false, fmt.Errorf("secrets: check build_time for %q/%q: %w", serviceName, envKey, err)
	}
	return exists && enabled, nil
}

// SetBuildEnabled flips the build_time flag of an existing secret.
func (m *Manager) SetBuildEnabled(ctx context.Context, serviceName, envKey string, enabled bool) error {
	if err := m.store.SetSecretBuildTime(ctx, serviceName, envKey, enabled); err != nil {
		return fmt.Errorf("secrets: set build_time for %q/%q: %w", serviceName, envKey, err)
	}
	return nil
}

// preloadPageSize bounds each keyset page so startup memory stays flat.
const preloadPageSize = 500

// Preload decrypts every stored secret once so the masking registry is warm
// before log collectors and runners start. It never fails boot: bad rows are
// counted and reported as counts only. One DEK unwrap per service.
func (m *Manager) Preload(ctx context.Context) (loaded, failed int) {
	var afterSvc, afterKey string
	deks := map[string][]byte{}
	bad := map[string]bool{}
	for {
		rows, err := m.store.ListSecretCiphertexts(ctx, afterSvc, afterKey, preloadPageSize)
		if err != nil {
			m.logger.Warn("secrets: preload list failed", slog.String("error", err.Error()))
			failed++
			break
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			afterSvc, afterKey = row.ServiceName, row.EnvKey
			if bad[row.ServiceName] {
				failed++
				continue
			}
			dek, ok := deks[row.ServiceName]
			if !ok {
				wrapped, err := m.store.GetServiceDEK(ctx, row.ServiceName)
				if err == nil {
					dek, err = m.masterKey().UnwrapDEK(WrappedDEK(wrapped))
				}
				if err != nil {
					bad[row.ServiceName] = true
					failed++
					continue
				}
				deks[row.ServiceName] = dek
			}
			plaintext, _, err := DecryptValue(dek, slotBinding(row.ServiceName, row.EnvKey), row.Ciphertext)
			if err != nil {
				failed++
				continue
			}
			secretmask.AddNamed(row.ServiceName, row.EnvKey, plaintext)
			loaded++
		}
		if len(rows) < preloadPageSize {
			break
		}
	}
	if failed > 0 {
		m.logger.Warn("secrets: preload skipped some values", slog.Int("loaded", loaded), slog.Int("failed", failed))
	}
	return loaded, failed
}
