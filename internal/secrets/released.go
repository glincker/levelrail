package secrets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// SealReleased encrypts s under serviceName's own data key and passes the ciphertext to save. save runs under the
// rotation lock, so a data key rotation can never leave a copy sealed under the old key.
func (m *Manager) SealReleased(ctx context.Context, serviceName string, s store.ReleasedSettings, save func(sealed []byte) error) error {
	// ref: a39758bc2b79
	if err := AppNamespace(serviceName); err != nil {
		return err
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("secrets: encode released settings of %q: %w", serviceName, err)
	}
	m.valueMu.RLock()
	defer m.valueMu.RUnlock()
	dek, err := m.dekFor(ctx, serviceName)
	if err != nil {
		return err
	}
	sealed, err := EncryptValue(dek, slotBinding(serviceName, store.ReleasedSettingsKey), string(raw))
	if err != nil {
		return fmt.Errorf("secrets: seal released settings of %q: %w", serviceName, err)
	}
	return save(sealed)
}

// OpenReleased decrypts the copy load returns and registers its secret values for masking. load runs under the
// rotation lock, so the copy and the data key always belong together. It never creates a key: a missing one is an
// error, so the caller fails closed. store.ErrReleasedSettingsUnreadable marks a copy that will not open on a retry.
func (m *Manager) OpenReleased(ctx context.Context, serviceName string, load func() (sealed []byte, err error)) (store.ReleasedSettings, error) {
	var out store.ReleasedSettings
	if err := AppNamespace(serviceName); err != nil {
		return out, err
	}
	m.valueMu.RLock()
	defer m.valueMu.RUnlock()
	sealed, err := load()
	if err != nil {
		return out, err
	}
	// Held over both steps: a master key rotation in between would make a good copy look dead.
	m.mu.RLock()
	defer m.mu.RUnlock()
	wrapped, err := m.store.GetServiceDEK(ctx, serviceName)
	if errors.Is(err, store.ErrServiceDEKNotFound) {
		return out, fmt.Errorf("secrets: get DEK for %q: %w: %w", serviceName, store.ErrReleasedSettingsUnreadable, err)
	}
	if err != nil {
		return out, fmt.Errorf("secrets: get DEK for %q: %w", serviceName, err)
	}
	dek, err := m.mk.UnwrapDEK(WrappedDEK(wrapped))
	if err != nil {
		return out, fmt.Errorf("secrets: unwrap DEK for %q: %w: %w", serviceName, store.ErrReleasedSettingsUnreadable, err)
	}
	raw, legacy, err := DecryptValue(dek, slotBinding(serviceName, store.ReleasedSettingsKey), sealed)
	if err != nil {
		return out, fmt.Errorf("secrets: open released settings of %q: %w: %w", serviceName, store.ErrReleasedSettingsUnreadable, err)
	}
	if legacy {
		return out, fmt.Errorf("secrets: open released settings of %q: %w: %w", serviceName, store.ErrReleasedSettingsUnreadable, ErrLegacyRejected)
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		// The decoder's error can quote the input, so it is not passed on.
		return store.ReleasedSettings{}, fmt.Errorf("secrets: decode released settings of %q: %w", serviceName, store.ErrReleasedSettingsUnreadable)
	}
	for k, v := range out.Secrets {
		secretmask.AddNamed(serviceName, k, v)
	}
	for _, tier := range out.Tiers {
		for _, k := range out.TierSecrets {
			if v, ok := tier[k]; ok {
				secretmask.Add(v)
			}
		}
	}
	return out, nil
}
