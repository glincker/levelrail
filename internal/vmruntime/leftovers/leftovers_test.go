package leftovers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime/limadist"
)

func TestListKeepsWhatSetupNeedsAndSkipsLinks(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "control-plane"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "fetch-link")); err != nil {
		t.Fatal(err)
	}
	if got := List(dir, Keep{SetupUnfinished: true}); len(got) != 0 {
		t.Fatalf("unfinished setup: %+v", got)
	}
	got := List(dir, Keep{})
	if len(got) != 1 || filepath.Base(got[0].Path) != "control-plane" {
		t.Fatalf("got %+v", got)
	}
}

func TestTrimLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.log")
	if err := os.WriteFile(p, []byte(strings.Repeat("a", 90)+"0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := TrimLog(p, 20); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "0123456789" { //nolint:gosec // test temp file
		t.Fatalf("log = %q", b)
	}
}

func TestOlderLimaStaysUnlessVMStopped(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "limactl-dist", "0.0.1")
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	pinned := limadist.PinnedPath(dir)
	if err := os.MkdirAll(filepath.Dir(pinned), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pinned, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := List(dir, Keep{SetupUnfinished: true}); len(got) != 0 {
		t.Fatalf("running: %+v", got)
	}
	if got := List(dir, Keep{SetupUnfinished: true, VMStopped: true}); len(got) != 1 || got[0].Path != old {
		t.Fatalf("stopped: %+v", got)
	}
}
