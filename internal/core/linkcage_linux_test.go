//go:build linux

package core_test

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/core"
)

const cageUser = "nobody"

// TestLinkRoleIsCaged needs root to switch users, so it only runs in a root container or CI job.
func TestLinkRoleIsCaged(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	start := func(mode os.FileMode) (*core.LinkSupervisor, *testBackend) {
		dir := shortDir(t)
		secret := filepath.Join(dir, "master.key")
		// World readable on purpose: the directory alone must keep the child out.
		if err := os.WriteFile(secret, []byte("key"), 0o644); err != nil { //nolint:gosec // see above
			t.Fatal(err)
		}
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		path, cfg := linkEngine(t, core.MinLinkEngineVersion, "probe")
		cfg.ChildEnv = append(cfg.ChildEnv, envProbe+"="+secret)
		s := core.NewLinkSupervisor(core.LinkConfig{Engine: cfg, Enabled: true, CallTimeout: 2 * time.Second, StateMaxBytes: linkStateMax,
			MaxInflight: 4, User: cageUser, MemoryMaxBytes: 512 << 20}, dir, slog.New(slog.NewTextHandler(io.Discard, nil)))
		runLink(t, s, path)
		b := &testBackend{}
		s.SetBackend(b)
		s.SetNeeded(true)
		return s, b
	}
	s, b := start(0o750)
	waitLink(t, s, core.StateReady)
	waitFor(t, "the probe", func() bool { _, ok := b.event("done"); return ok })
	want := map[string]string{"root": "false", "groups": "0", "master key": "denied", "parent environ": "denied", "data dir": "denied",
		"memory": "536870912", "no_new_privs": "1", "big allocation": "refused", "own dir": "ok"}
	for k, v := range want {
		if got, _ := b.event(k); got != v {
			t.Errorf("%s: got %q want %q", k, got, v)
		}
	}
	open, ob := start(0o755)
	waitLink(t, open, core.StateNotIsolated)
	if ob.startCount() != 0 {
		t.Fatal("link state was read with an open data directory")
	}
}
