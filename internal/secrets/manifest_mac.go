package secrets

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

// manifestMACLabel separates the backup manifest subkey from any other use of the master key.
const manifestMACLabel = "levelrail control plane backup manifest v1"

// ManifestMAC authenticates a backup manifest under a subkey of the master key.
func (mk *MasterKey) ManifestMAC(payload []byte) string {
	// ref: 12be4a05110e
	sub := hmac.New(sha256.New, []byte(mk.identity.String()))
	_, _ = sub.Write([]byte(manifestMACLabel))
	h := hmac.New(sha256.New, sub.Sum(nil))
	_, _ = h.Write(payload)
	return hex.EncodeToString(h.Sum(nil))
}
