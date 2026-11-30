package cliupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestUpdate_Rollback(t *testing.T) {
	exe := setup(t) // runs as v1.0.0
	f := newFakeServer(t, listing, map[string]fakeRelease{"v1.2.0": {binary: fakeBinary("v1.2.0"), bundle: true}})
	if _, err := Update(context.Background(), Options{Source: f.source(), Current: "v1.0.0", ExePath: exe, Verify: okVerify}); err != nil {
		t.Fatal(err)
	}
	if got := content(t, exe); got != fakeBinary("v1.2.0") {
		t.Fatalf("update did not apply: %q", got)
	}

	dry, err := Rollback(context.Background(), RollbackOptions{Current: "v1.2.0", DryRun: true, ExePath: exe})
	if err != nil || dry.Action != ActionWouldRollback || dry.Target != "v1.0.0" {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if got := content(t, exe); got != fakeBinary("v1.2.0") {
		t.Fatal("dry run changed the binary")
	}

	res, err := Rollback(context.Background(), RollbackOptions{Current: "v1.2.0", ExePath: exe})
	if err != nil || res.Action != ActionRolledBack || res.Target != "v1.0.0" {
		t.Fatalf("rollback: %+v %v", res, err)
	}
	if got := content(t, exe); got != fakeBinary("v1.0.0") {
		t.Fatalf("binary not restored: %q", got)
	}
	if st, _ := os.Stat(exe); st.Mode().Perm()&0o111 == 0 {
		t.Fatal("restored binary lost its executable bit")
	}

	again, err := Rollback(context.Background(), RollbackOptions{Current: "v1.0.0", ExePath: exe})
	if err != nil || again.Action != ActionUpToDate {
		t.Fatalf("already at the kept version: %+v %v", again, err)
	}
}

func TestUpdate_RollbackRefusals(t *testing.T) {
	exe := setup(t)
	if _, err := Rollback(context.Background(), RollbackOptions{Current: "v1.2.0", ExePath: exe}); !errors.Is(err, ErrNoBackup) {
		t.Fatalf("no backup must say so, got %v", err)
	}
	bak := BackupPath(exe)
	if err := os.WriteFile(bak, []byte(fakeBinary("v0.9.0")), 0o777); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	if err := os.Chmod(bak, 0o777); err != nil { //nolint:gosec // the point of the test
		t.Fatal(err)
	}
	if _, err := Rollback(context.Background(), RollbackOptions{Current: "v1.2.0", ExePath: exe}); err == nil {
		t.Fatal("a group or world writable backup must be refused")
	}
	if got := content(t, exe); got != fakeBinary("v1.0.0") {
		t.Fatal("a refused rollback changed the binary")
	}
	_ = os.Remove(bak)
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(target, []byte(fakeBinary("v0.9.0")), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	if err := os.Symlink(target, bak); err != nil {
		t.Fatal(err)
	}
	if _, err := Rollback(context.Background(), RollbackOptions{Current: "v1.2.0", ExePath: exe}); err == nil {
		t.Fatal("a symlinked backup must be refused")
	}
	_ = os.Remove(bak)
	if err := os.WriteFile(bak, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	if _, err := Rollback(context.Background(), RollbackOptions{Current: "v1.2.0", ExePath: exe}); err == nil {
		t.Fatal("a backup that does not run must be refused")
	}
	if got := content(t, exe); got != fakeBinary("v1.0.0") {
		t.Fatal("a refused rollback changed the binary")
	}
}

func TestUpdate_RefreshesAlias(t *testing.T) {
	exe := setup(t)
	dir := filepath.Dir(exe)
	alias := filepath.Join(dir, AliasName)
	prior := sha(t, exe)

	if got := RefreshAlias(exe, prior); got != "" {
		t.Fatalf("no alias installed, nothing to refresh, got %q", got)
	}
	if _, err := os.Lstat(alias); err == nil {
		t.Fatal("refresh must never create an alias")
	}

	// A user's wrapper script named lrail is never replaced.
	wrapper := "#!/bin/sh\nexec echo mine\n"
	if err := os.WriteFile(alias, []byte(wrapper), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	if got := RefreshAlias(exe, prior); got != "" || content(t, alias) != wrapper {
		t.Fatalf("wrapper was touched: %q %q", got, content(t, alias))
	}

	// A symlink to something unrelated is left alone.
	_ = os.Remove(alias)
	other := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(other, []byte(wrapper), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	if err := os.Symlink(other, alias); err != nil {
		t.Fatal(err)
	}
	if got := RefreshAlias(exe, prior); got != "" {
		t.Fatalf("foreign symlink refreshed: %q", got)
	}
	if to, _ := os.Readlink(alias); to != other {
		t.Fatalf("foreign symlink moved to %q", to)
	}

	// A symlink that resolves to the executable's backup is re-pointed.
	_ = os.Remove(alias)
	if err := os.WriteFile(BackupPath(exe), []byte(fakeBinary("v0.9.0")), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(BackupPath(exe)), alias); err != nil {
		t.Fatal(err)
	}
	if got := RefreshAlias(exe, prior); got != alias {
		t.Fatalf("symlink to the backup not refreshed: %q", got)
	}
	if to, _ := os.Readlink(alias); to != "tool-cli" {
		t.Fatalf("alias points at %q", to)
	}

	// A copy equal to the swapped-out binary is replaced with the new bytes.
	_ = os.Remove(alias)
	if err := os.WriteFile(alias, []byte(fakeBinary("v1.0.0")), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	f := newFakeServer(t, listing, map[string]fakeRelease{"v1.2.0": {binary: fakeBinary("v1.2.0"), bundle: true}})
	res, err := Update(context.Background(), Options{Source: f.source(), Current: "v1.0.0", ExePath: exe, Verify: okVerify})
	if err != nil || res.Alias != alias {
		t.Fatalf("update result: %+v %v", res, err)
	}
	if got := content(t, alias); got != fakeBinary("v1.2.0") {
		t.Fatalf("alias copy still old after update: %q", got)
	}
}

func TestUpdate_BackupNeverWritesThroughSymlink(t *testing.T) {
	exe := setup(t)
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("do not touch"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, BackupPath(exe)); err != nil {
		t.Fatal(err)
	}
	f := newFakeServer(t, listing, map[string]fakeRelease{"v1.2.0": {binary: fakeBinary("v1.2.0"), bundle: true}})
	if _, err := Update(context.Background(), Options{Source: f.source(), Current: "v1.0.0", ExePath: exe, Verify: okVerify}); err != nil {
		t.Fatal(err)
	}
	if got := content(t, victim); got != "do not touch" {
		t.Fatalf("the backup was written through a symlink: %q", got)
	}
	st, err := os.Lstat(BackupPath(exe))
	if err != nil || !st.Mode().IsRegular() {
		t.Fatalf("backup should be a plain file now: %v %v", st, err)
	}
	if got := content(t, BackupPath(exe)); got != fakeBinary("v1.0.0") {
		t.Fatalf("backup holds %q", got)
	}
}

func TestUpdate_RollbackDryRunDoesNotRunPlantedBackup(t *testing.T) {
	exe := setup(t)
	marker := filepath.Join(t.TempDir(), "ran")
	planted := "#!/bin/sh\ntouch " + marker + "\necho '{\"cli\":{\"version\":\"v0.9.0\"}}'\n"
	bak := BackupPath(exe)
	if err := os.WriteFile(bak, []byte(planted), 0o777); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	if err := os.Chmod(bak, 0o777); err != nil { //nolint:gosec // group and world writable on purpose
		t.Fatal(err)
	}
	if _, err := Rollback(context.Background(), RollbackOptions{Current: "v1.0.0", DryRun: true, ExePath: exe}); err == nil {
		t.Fatal("a writable backup must be refused, even for --dry-run")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the planted backup was executed")
	}
}

func sha(t *testing.T, p string) string {
	t.Helper()
	h, err := hashFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return h
}
