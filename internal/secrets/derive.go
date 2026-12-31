package secrets

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
)

// ErrNoMasterKey means no master key is loaded, so no data key can be made or opened.
var ErrNoMasterKey = errors.New("secrets: no master key")

// DeriveKey returns a 32 byte key bound to purpose, or nil when no master
// key is loaded. The master key itself never leaves this package.
func (m *Manager) DeriveKey(purpose string) []byte {
	if m == nil {
		return nil
	}
	mk := m.masterKey()
	if mk == nil {
		return nil
	}
	h := hmac.New(sha256.New, []byte(mk.String()))
	h.Write([]byte("derive:" + purpose))
	return h.Sum(nil)
}

// NewDataKey makes a random data key and hands its wrapped form to save. The rotation lock is held
// until save returns, so a key cannot be stored under a master key that was just replaced.
func (m *Manager) NewDataKey(save func(wrapped []byte) error) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.mk == nil {
		return nil, ErrNoMasterKey
	}
	raw, wrapped, err := m.mk.GenerateDEK()
	if err != nil {
		return nil, err
	}
	if err := save(wrapped); err != nil {
		return nil, err
	}
	return raw, nil
}

// OpenDataKey unwraps a key made by NewDataKey.
func (m *Manager) OpenDataKey(wrapped []byte) ([]byte, error) {
	mk := m.masterKey()
	if mk == nil {
		return nil, ErrNoMasterKey
	}
	return mk.UnwrapDEK(WrappedDEK(wrapped))
}
