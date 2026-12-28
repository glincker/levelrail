package mcptools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackDirectoryRefusesSecretFilesAndTracksChanges(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pack := func() (string, error) {
		f, _, digest, _, err := packDirectory(context.Background(), dir, 1<<20)
		if err == nil {
			closeTemp(f)
		}
		return digest, err
	}
	write("main.go", "package main")
	first, err := pack()
	if err != nil {
		t.Fatal(err)
	}
	write("main.go", "package main // v2")
	if second, err := pack(); err != nil || second == first {
		t.Fatalf("digest after change = %q, %v, first %q", second, err, first)
	}
	write("client.p12", "key")
	if _, err := pack(); err == nil || !strings.Contains(err.Error(), "client.p12") {
		t.Fatalf("secret file accepted or unnamed: %v", err)
	}
}
