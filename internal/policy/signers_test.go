package policy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"testing"
)

func TestParseSigner(t *testing.T) {
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	good := []string{
		"key:" + base64.StdEncoding.EncodeToString(der),
		"keyless:" + "https://token.actions.githubusercontent.com" + "|" + "https://github.com/acme/app/.github/workflows/release.yml@refs/tags/v1",
	}
	for _, g := range good {
		if _, err := ParseSigner(g); err != nil {
			t.Errorf("ParseSigner(%q) = %v", g, err)
		}
	}
	bad := []string{
		"", "key:not base64!", "key:" + base64.StdEncoding.EncodeToString([]byte("junk")),
		"keyless:" + "https://token.actions.githubusercontent.com", "keyless:http://issuer|me", "keyless:" + "https://token.actions.githubusercontent.com" + "|", "keyless:" + "https://token.actions.githubusercontent.com" + "|.*@evil.dev",
		"cosign:abc",
	}
	for _, b := range bad {
		if _, err := ParseSigner(b); err == nil {
			t.Errorf("ParseSigner(%q) accepted", b)
		}
	}
}
