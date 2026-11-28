//go:build addons_dev

package addons

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"
)

func TestDevBuildAcceptsUnpinnedRoot(t *testing.T) {
	if !devKeysAllowed {
		t.Fatal("addons_dev must allow dev keys")
	}
	pub, _, _ := ed25519.GenerateKey(nil)
	if _, err := TrustRoot(base64.StdEncoding.EncodeToString(pub), nil); err != nil {
		t.Errorf("dev root: %v", err)
	}
}
