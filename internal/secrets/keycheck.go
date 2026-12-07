package secrets

// CountUnwrappable reports how many of wrapped unwrap under mk, so a restore
// can warn when the key in place cannot read a backup's secrets.
func (mk *MasterKey) CountUnwrappable(wrapped [][]byte) int {
	n := 0
	for _, w := range wrapped {
		if _, err := mk.UnwrapDEK(WrappedDEK(w)); err == nil {
			n++
		}
	}
	return n
}

// MasterFingerprint returns the active master key's fingerprint.
func (m *Manager) MasterFingerprint() string { return m.masterKey().Fingerprint() }

// ActiveKey returns the active master key for read-only checks such as an escrow comparison.
func (m *Manager) ActiveKey() *MasterKey { return m.masterKey() }
