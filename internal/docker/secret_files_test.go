package docker

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteSecretFiles(t *testing.T) {
	saved := memoryBacked
	t.Cleanup(func() { memoryBacked = saved })
	files := []SecretFile{{Name: "TOKEN", Value: []byte("v")}}

	memoryBacked = func(string) (bool, error) { return false, nil }
	if _, err := writeSecretFiles(t.TempDir(), "web", files); !errors.Is(err, ErrSecretFilesUnavailable) {
		t.Fatalf("disk backed: error = %v, want ErrSecretFilesUnavailable", err)
	}

	memoryBacked = func(string) (bool, error) { return true, nil }
	root := t.TempDir()
	s, err := writeSecretFiles(root, "web", files)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	info, err := os.Stat(filepath.Join(s.dir, "TOKEN"))
	if err != nil || info.Mode().Perm() != 0o400 {
		t.Fatalf("file mode = %v, error = %v", info, err)
	}
	if len(s.mounts) != 1 || !s.mounts[0].ReadOnly || s.mounts[0].Target != "/run/secrets/TOKEN" {
		t.Fatalf("mounts = %+v", s.mounts)
	}
	if !ownedSecretDir(root, "web", s.dir) {
		t.Errorf("own directory rejected")
	}
	for _, dir := range []string{"", root, filepath.Join(root, "web2~aa"), filepath.Join(s.dir, "..", "..", "web~aa")} {
		if ownedSecretDir(root, "web", dir) {
			t.Errorf("ownedSecretDir(%q) = true", dir)
		}
	}
}

func TestWriteSecretFilesOnUnsupportedHost(t *testing.T) {
	saved := memoryBacked
	t.Cleanup(func() { memoryBacked = saved })
	memoryBacked = func(string) (bool, error) { return false, errSecretFilesHost }

	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, root := range map[string]string{"directory cannot be made": filepath.Join(blocker, "secrets"), "directory exists": t.TempDir()} {
		_, err := writeSecretFiles(root, "web", []SecretFile{{Name: "TOKEN", Value: []byte("v")}})
		if !errors.Is(err, ErrSecretFilesUnavailable) || !errors.Is(err, errSecretFilesHost) {
			t.Errorf("%s: error = %v, want the unsupported host reason", name, err)
		}
	}
}

func TestCheckSecretFilesHostNeedsAMemoryBackedDir(t *testing.T) {
	saved := memoryBacked
	t.Cleanup(func() { memoryBacked = saved })
	t.Setenv(EnvSecretFilesDir, t.TempDir())

	memoryBacked = func(string) (bool, error) { return false, nil }
	if err := CheckSecretFilesHost(); !errors.Is(err, ErrSecretFilesUnavailable) {
		t.Fatalf("disk backed dir: err = %v", err)
	}
	memoryBacked = func(string) (bool, error) { return true, nil }
	if err := CheckSecretFilesHost(); err != nil {
		t.Fatalf("memory backed dir: err = %v", err)
	}
}
