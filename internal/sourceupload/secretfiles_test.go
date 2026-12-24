package sourceupload

import (
	"slices"
	"testing"
)

func TestSecretFiles(t *testing.T) {
	root := t.TempDir()
	secret := []string{".ENV", ".aws/credentials", "certs/tls.key", "prod.env", "web/.env.local"}
	files := map[string]string{".env.example": "A=", "app.conf": "x", "compose.yaml": "x", "environment.ts": "x", "keys.go": "x"}
	for _, n := range secret {
		files[n] = "x"
	}
	writeTree(t, root, files)
	got, err := SecretFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if !slices.Equal(got, secret) {
		t.Fatalf("SecretFiles() = %v, want %v", got, secret)
	}
}
