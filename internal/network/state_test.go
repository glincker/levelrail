package network

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func stateTestSink(t *testing.T, path string, priv Key) (*LocalSink, *Disabled) {
	t.Helper()
	mesh := NewDisabled("test")
	sink, err := NewLocalSink("self", mesh, priv, WithStateFile(path, quietLogger()))
	if err != nil {
		t.Fatalf("NewLocalSink: %v", err)
	}
	return sink, mesh
}

func stateTestConfig(t *testing.T) (Key, DeviceConfig) {
	t.Helper()
	priv, err := GeneratePrivateKey()
	if err != nil {
		t.Fatalf("GeneratePrivateKey: %v", err)
	}
	return priv, DeviceConfig{
		NodeID: "self", ListenPort: 51820, Address: netip.MustParsePrefix("10.181.0.2/16"),
		Peers: []PeerConfig{{
			NodeID: "peer", PublicKey: node("peer", 7, "10.181.0.1", "").PublicKey, Endpoint: "203.0.113.4:51820",
			AllowedIPs: []netip.Prefix{netip.MustParsePrefix("10.181.0.1/32")}, PersistentKeepalive: 25 * time.Second,
		}},
	}
}

func TestLocalSinkState_RestoresWithoutControlPlane(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "mesh-state.json")
	priv, cfg := stateTestConfig(t)
	first, _ := stateTestSink(t, path, priv)
	if _, err := first.ApplyMesh(context.Background(), "self", cfg); err != nil {
		t.Fatalf("ApplyMesh: %v", err)
	}

	raw, err := os.ReadFile(path) //nolint:gosec // test temp dir
	if err != nil {
		t.Fatalf("state file: %v", err)
	}
	if strings.Contains(string(raw), priv.String()) || strings.Contains(string(raw), priv.Hex()) {
		t.Error("the private key was written to the state file")
	}
	if info, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", info.Mode().Perm())
	}

	second, mesh := stateTestSink(t, path, priv)
	if ok, err := second.Restore(context.Background()); !ok || err != nil {
		t.Fatalf("Restore = %v, %v, want true", ok, err)
	}
	cfg.PrivateKey = priv
	if !reflect.DeepEqual(mesh.last, cfg) {
		t.Error("the restored config differs from the one applied before the restart")
	}
}

func TestLocalSinkState_PushWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mesh-state.json")
	priv, cfg := stateTestConfig(t)
	old, _ := stateTestSink(t, path, priv)
	if _, err := old.ApplyMesh(context.Background(), "self", cfg); err != nil {
		t.Fatalf("ApplyMesh: %v", err)
	}
	stale, err := os.ReadFile(path) //nolint:gosec // test temp dir
	if err != nil {
		t.Fatal(err)
	}

	sink, mesh := stateTestSink(t, path, priv)
	if _, err := sink.Restore(context.Background()); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	cfg.Peers = nil
	if _, err := sink.ApplyMesh(context.Background(), "self", cfg); err != nil {
		t.Fatalf("ApplyMesh: %v", err)
	}
	saved, err := os.ReadFile(path) //nolint:gosec // test temp dir
	if err != nil {
		t.Fatal(err)
	}
	if got, err := decodeState(saved); err != nil || len(got.Peers) != 0 {
		t.Errorf("saved peers = %d, err = %v, want the pushed empty list", len(got.Peers), err)
	}

	if err := os.WriteFile(path, stale, 0o600); err != nil { //nolint:gosec // test temp dir
		t.Fatal(err)
	}
	if ok, err := sink.Restore(context.Background()); ok || err != nil || len(mesh.last.Peers) != 0 {
		t.Errorf("Restore after a push = %v, %v with %d peers, want no change", ok, err, len(mesh.last.Peers))
	}
}

func TestLocalSinkState_SkipsUnusableFiles(t *testing.T) {
	priv, cfg := stateTestConfig(t)
	cfg.NodeID = "someone-else"
	foreign, err := encodeState(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		content string
		want    error
	}{
		"foreign node": {content: string(foreign), want: ErrForeignState},
		"truncated":    {content: string(foreign[:len(foreign)/2])},
		"bad peer key": {content: `{"node_id":"self","peers":[{"node_id":"p","public_key":"nope"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "mesh-state.json")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			sink, mesh := stateTestSink(t, path, priv)
			ok, err := sink.Restore(context.Background())
			if ok || err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Errorf("Restore = %v, %v, want an error and nothing applied", ok, err)
			}
			if mesh.last.NodeID != "" {
				t.Error("an unusable file reached the mesh")
			}
		})
	}

	sink, _ := stateTestSink(t, filepath.Join(t.TempDir(), "missing.json"), priv)
	if ok, err := sink.Restore(context.Background()); ok || err != nil {
		t.Errorf("Restore with no file = %v, %v, want false and no error", ok, err)
	}
}

func TestLocalSinkState_FailedSaveDropsTheOldFile(t *testing.T) {
	// The name fits the limit, the longer temp name does not, so saving fails while removing works.
	path := filepath.Join(t.TempDir(), strings.Repeat("s", 250))
	priv, cfg := stateTestConfig(t)
	stale, err := encodeState(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, stale, 0o600); err != nil {
		t.Fatal(err)
	}
	sink, _ := stateTestSink(t, path, priv)
	if ok, err := sink.Restore(context.Background()); !ok || err != nil {
		t.Fatalf("Restore = %v, %v", ok, err)
	}
	cfg.Peers = nil
	if _, err := sink.ApplyMesh(context.Background(), "self", cfg); err != nil {
		t.Fatalf("ApplyMesh: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the outdated peer list is still on disk: %v", err)
	}
	if sink.state.saved != nil {
		t.Error("the sink still believes a config is saved, so it would not retry")
	}
}
