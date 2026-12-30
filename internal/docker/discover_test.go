package docker

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestContextHost(t *testing.T) {
	sum := sha256.Sum256([]byte("colima"))
	meta := filepath.Join("/h", ".docker", "contexts", "meta", hex.EncodeToString(sum[:]), "meta.json")
	for _, tc := range []struct{ name, current, host, want string }{
		{"unix context", "colima", "unix:///c.sock", "unix:///c.sock"},
		{"remote context is ignored", "colima", "ssh://box", ""},
		{"default context", "default", "unix:///c.sock", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				filepath.Join("/h", ".docker", "config.json"): `{"currentContext":"` + tc.current + `"}`,
				meta: `{"Endpoints":{"docker":{"Host":"` + tc.host + `"}}}`,
			}
			read := func(p string) ([]byte, error) {
				if v, ok := files[p]; ok {
					return []byte(v), nil
				}
				return nil, os.ErrNotExist
			}
			if got := ContextHost(lookupFrom(map[string]string{"HOME": "/h"}), read); got != tc.want {
				t.Fatalf("ContextHost = %q, want %q", got, tc.want)
			}
		})
	}
}
