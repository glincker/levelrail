package secretscan

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...) //nolint:gosec // test fixture argv
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func TestScanGitHistory_FindsDeletedSecretAndHonorsDepthAndShallow(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	f := filepath.Join(dir, "app.env")
	if err := os.WriteFile(f, []byte("KEY="+fixtures()["aws-access-key-id"]+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "app.env")
	gitIn(t, dir, "commit", "-q", "-m", "add")
	if err := os.WriteFile(f, []byte("KEY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "commit", "-q", "-am", "remove")

	res, st, err := ScanGitHistory(context.Background(), dir, 5, DefaultLimits())
	if err != nil || st != HistoryScanned || len(res.Findings) != 1 || res.Findings[0].Source != SourceGitHistory {
		t.Fatalf("depth 5 = %+v %q %v, want one history finding", res.Findings, st, err)
	}
	if res, st, _ := ScanGitHistory(context.Background(), dir, 0, DefaultLimits()); st != HistoryOff || len(res.Findings) != 0 {
		t.Fatalf("depth 0 = %+v %q, want off", res.Findings, st)
	}
	clone := t.TempDir()
	if out, err := exec.Command("git", "clone", "-q", "--depth", "1", "file://"+dir, clone).CombinedOutput(); err != nil { //nolint:gosec // test fixture argv
		t.Fatalf("clone: %v %s", err, out)
	}
	if _, st, err := ScanGitHistory(context.Background(), clone, 5, DefaultLimits()); err != nil || st != HistoryShallow {
		t.Fatalf("shallow = %q %v, want shallow", st, err)
	}
}
