package plugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRemoveOrphansWaitsForPluginLockThenRechecksRecord(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	dir := filepath.Join(h.m.cfg.DataDir, "plugins", "example")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	in := h.m.inst("example")
	in.opMu.Lock()
	done := make(chan error, 1)
	go func() {
		_, err := h.m.RemoveOrphans(ctx, "example", "admin")
		done <- err
	}()
	select {
	case err := <-done:
		in.opMu.Unlock()
		t.Fatalf("cleanup ran while the plugin lock was held: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err := h.store.InsertPlugin(ctx, Record{Name: "example", State: StateInstalled}); err != nil {
		t.Fatal(err)
	}
	in.opMu.Unlock()
	if err := <-done; !errors.Is(err, ErrHasRecord) {
		t.Fatalf("err = %v, want ErrHasRecord", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("installed plugin files were removed: %v", err)
	}
}

func TestReconcileSkipsAPluginThatIsBeingUpdated(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if err := h.store.InsertPlugin(ctx, Record{Name: "example", State: StateInstalled}); err != nil {
		t.Fatal(err)
	}
	in := h.m.inst("example")
	in.opMu.Lock()
	defer in.opMu.Unlock()
	done := make(chan struct{})
	go func() { h.m.Reconcile(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("one plugin's update held up the check of all plugins")
	}
}

func TestOnlyTheKnownSignerReadsStoredSettings(t *testing.T) {
	signed, unsigned := Record{KeyID: "k", Digest: "d"}, Record{Digest: "d"}
	if !mayReuseConfig(signed, "k", "other") || mayReuseConfig(signed, "", "d") || mayReuseConfig(signed, "x", "d") {
		t.Fatal("a signed plugin's settings are for its signer only")
	}
	if !mayReuseConfig(unsigned, "", "d") || mayReuseConfig(unsigned, "", "other") {
		t.Fatal("an unsigned package may read the settings only when it is the installed one")
	}
}
