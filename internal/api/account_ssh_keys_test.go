package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/gitsshkey"
)

func TestValidSSHKeyName(t *testing.T) {
	for name, want := range map[string]bool{"laptop": true, "": false, "a\nb": false, strings.Repeat("x", 65): false} {
		if got := validSSHKeyName(name); got != want {
			t.Errorf("validSSHKeyName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestParsePublicRefusals(t *testing.T) {
	pair, err := gitsshkey.Generate()
	if err != nil {
		t.Fatal(err)
	}
	norm, typ, fp, err := gitsshkey.ParsePublic(pair.PublicKey)
	if err != nil || typ != "ssh-ed25519" || !strings.HasPrefix(fp, "SHA256:") || strings.Contains(norm, "levelrail") {
		t.Fatalf("valid key rejected or not normalized: %q %q %q %v", norm, typ, fp, err)
	}
	for _, bad := range []string{"", "not a key", "-----BEGIN OPENSSH PRIVATE KEY-----\nabc", `command="x" ` + pair.PublicKey, pair.PublicKey + "\n" + pair.PublicKey} {
		if _, _, _, err := gitsshkey.ParsePublic(bad); err == nil {
			t.Errorf("ParsePublic(%q) accepted", bad)
		}
	}
}
