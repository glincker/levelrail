package termrec

import (
	"testing"

	"github.com/glincker/levelrail/internal/secretmask"
)

// The patterns compile on first use, so a bad one only shows when they are exercised.
func TestMaskPatternsCompileAndHideAPrivateKey(t *testing.T) {
	m := newMasker(secretmask.New())
	for _, line := range []string{"-----BEGIN RSA PRIVATE KEY-----", "MIIEpAIBAAKCAQEA0123456789"} {
		m.privateKeyLine(line)
	}
	if !m.privateKeyLine("-----END RSA PRIVATE KEY-----") {
		t.Fatal("key end line was not treated as part of the key")
	}
	if m.privateKeyLine("$ ls -la") {
		t.Fatal("shell output after the key was hidden")
	}
}
