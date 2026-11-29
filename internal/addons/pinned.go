package addons

import (
	"crypto/ed25519"
	"strings"

	"github.com/glincker/levelrail/internal/plugin"
)

// pinnedRoots is empty on purpose: no signing key ships in the source. Until a
// root is provisioned here or by an operator, every index fails closed.
var pinnedRoots = []ed25519.PublicKey{}

// PinnedRoots returns a copy of the roots compiled into this build.
func PinnedRoots() []ed25519.PublicKey {
	return append([]ed25519.PublicKey{}, pinnedRoots...)
}

// ParseOperatorRoot checks one base64 ed25519 public key an operator wants to pin.
func ParseOperatorRoot(b64 string) (ed25519.PublicKey, error) {
	return plugin.ParsePublicKey(strings.TrimSpace(b64))
}

// Roots joins the pinned roots with the operator's list. Entries that no longer
// parse are skipped, because the setting validates on write.
func Roots(pinned []ed25519.PublicKey, operator []string) []ed25519.PublicKey {
	out := append([]ed25519.PublicKey{}, pinned...)
	for _, s := range operator {
		if pub, err := ParseOperatorRoot(s); err == nil {
			out = append(out, pub)
		}
	}
	return out
}
