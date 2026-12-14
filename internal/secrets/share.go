package secrets

import "fmt"

// ScopeSecretShare binds a one-time share to its own slot so it opens nowhere else.
const ScopeSecretShare = "secret_share"

const secretShareKeyPurpose = "secret-share"

func secretShareBinding(id string) Binding {
	// ref: 5aee1664301b
	return Binding{Scope: ScopeSecretShare, Owner: id, Key: "value"}
}

// SealShare encrypts a shared value under a key derived from the master key, bound to the share id.
func (m *Manager) SealShare(id, value string) ([]byte, error) {
	key := m.DeriveKey(secretShareKeyPurpose)
	if key == nil {
		return nil, fmt.Errorf("secrets: seal share: no master key")
	}
	out, err := EncryptValue(key, secretShareBinding(id), value)
	if err != nil {
		return nil, fmt.Errorf("secrets: seal share: %w", err)
	}
	return out, nil
}

// OpenShare decrypts a value sealed by SealShare.
func (m *Manager) OpenShare(id string, blob []byte) (string, error) {
	key := m.DeriveKey(secretShareKeyPurpose)
	if key == nil {
		return "", fmt.Errorf("secrets: open share: no master key")
	}
	plain, _, err := DecryptValue(key, secretShareBinding(id), blob)
	if err != nil {
		return "", fmt.Errorf("secrets: open share: %w", err)
	}
	return plain, nil
}
