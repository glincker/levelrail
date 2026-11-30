//go:build windows

package agentupdate

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// runningCopy starts a copy of a system exe from a temp folder and returns
// its path, so the update swaps a file Windows has mapped as a running image.
func runningCopy(t *testing.T) (string, <-chan struct{}) {
	t.Helper()
	src, err := os.Open(filepath.Join(os.Getenv("SystemRoot"), "System32", "ping.exe")) //nolint:gosec // fixed system binary, test only
	if err != nil {
		t.Skip("ping.exe not available: ", err)
	}
	defer func() { _ = src.Close() }()
	exe := filepath.Join(t.TempDir(), "levelrail-agent.exe")
	dst, err := os.Create(exe) //nolint:gosec // test temp file
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, exe, "-n", "60", "127.0.0.1") //nolint:gosec // test copy of ping.exe
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() { cancel(); <-exited })
	return exe, exited
}

// Windows refuses to replace or delete a running exe but allows renaming it,
// so install and rollback must move the running binary aside, never over it.
func TestInstallAndRollbackSwapARunningExe(t *testing.T) {
	exe, exited := runningCopy(t)
	rel := &fakeRelease{body: []byte("new")}
	o, svc := setup(t, rel, install)
	o.ExePath, o.DataDir = exe, filepath.Dir(exe)
	o.Apply = true
	res, err := Run(context.Background(), o)
	if err != nil || res.Action != ActionRestarted {
		t.Fatalf("install over a running exe: res=%+v err=%v", res, err)
	}
	if read(t, exe) != "new" || svc.restarts != 1 {
		t.Fatalf("new binary not in place, restarts=%d", svc.restarts)
	}
	if st, err := os.Stat(PrevPath(exe)); err != nil || st.Size() < 1000 {
		t.Fatalf("running binary not kept as .prev: %v", err)
	}
	if _, err := Rollback(context.Background(), exe, o.DataDir, svc); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if st, err := os.Stat(exe); err != nil || st.Size() < 1000 {
		t.Fatalf("previous binary not restored: %v", err)
	}
	if read(t, exe+".failed") != "new" {
		t.Fatal("failed binary not kept as .failed")
	}
	select {
	case <-exited:
		t.Fatal("the copied exe exited early, so the swap did not prove anything about a running image")
	default:
	}
}
