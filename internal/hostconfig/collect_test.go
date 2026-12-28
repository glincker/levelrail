package hostconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectRedactsAndSkipsLinks(t *testing.T) {
	root := t.TempDir()
	etc := filepath.Join(root, "etc")
	if err := os.MkdirAll(filepath.Join(etc, "cron.d"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etc, "cron.d", "job"), []byte("* * * * * root API_TOKEN=abc123 run\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(etc, "cron.d", "job"), filepath.Join(etc, "hosts")); err != nil {
		t.Skip("symlinks unavailable")
	}
	files, err := Collect(root, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || !files[0].Redacted || strings.Contains(files[0].Content, "abc123") {
		t.Fatalf("files = %+v", files)
	}
	if err := write(root, files[0]); err == nil {
		t.Fatal("a redacted file was written back")
	}
}

func TestListed(t *testing.T) {
	for p, want := range map[string]bool{"etc/fstab": true, "etc/shadow": false, "etc/cron.d/../shadow": false, "/etc/fstab": false} {
		if Listed(p) != want {
			t.Errorf("Listed(%q) = %v", p, !want)
		}
	}
}

func TestRestoreKeepsOwner(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o750); err != nil {
		t.Fatal(err)
	}
	hosts := filepath.Join(root, "etc", "hosts")
	if err := os.WriteFile(hosts, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := Collect(root, 1<<20)
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %+v, %v", files, err)
	}
	if files[0].Owner == nil {
		t.Skip("no unix ownership here")
	}
	if err := write(root, files[0]); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		return
	}
	// Without root the owner cannot be given back, and a file owned by the wrong user must not appear.
	other := files[0]
	other.Content, other.Owner = "two\n", &Owner{UID: 0, GID: 0}
	if err := write(root, other); err == nil {
		t.Fatal("restored without the captured owner")
	}
	if got, err := os.ReadFile(hosts); err != nil || string(got) != "one\n" { //nolint:gosec // file in the test temp dir
		t.Fatalf("hosts = %q, %v", got, err)
	}
}
