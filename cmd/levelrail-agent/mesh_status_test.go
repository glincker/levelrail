package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/network"
)

func TestMeshStatusPrintsNoKeys(t *testing.T) {
	t.Setenv("APP_AGENT_IDENTITY_FILE", filepath.Join(t.TempDir(), "identity"))
	var out bytes.Buffer
	if err := printMeshStatus(&out, time.Now()); err == nil {
		t.Fatal("want an error with no files")
	}

	const key = "c2VjcmV0LXB1YmxpYy1rZXktdmFsdWUtMTIzNDU2Nzg="
	saved := `{"node_id":"n1","address":"10.90.0.2/32","peers":[{"node_id":"n2","public_key":"` + key + `","endpoint":"192.0.2.1:51820"}]}`
	if err := os.WriteFile(meshStatePath(), []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := printMeshStatus(&out, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"saved config", "n2", "192.0.2.1:51820", "unknown"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("saved output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), key) {
		t.Error("public key printed")
	}

	parsed, err := network.ParseKey(key)
	if err != nil {
		t.Fatal(err)
	}
	st := network.Status{
		Backend: network.BackendUserspace, PublicKey: parsed, Address: netip.MustParsePrefix("10.90.0.2/32"),
		Peers: []network.PeerStatus{{NodeID: "n2", PublicKey: parsed, LastHandshake: time.Now().Add(-time.Minute)}},
	}
	if err := writeMeshSnapshot(meshStatusPath(), snapshotOf(st, time.Now())); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := runMeshCommand([]string{"status"}, &out, io.Discard); code != 0 {
		t.Fatalf("exit %d", code)
	}
	raw, err := os.ReadFile(meshStatusPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String()+string(raw), key) || !strings.Contains(out.String(), "userspace") || !strings.Contains(out.String(), "1m0s ago") {
		t.Errorf("live output:\n%s", out.String())
	}

	publishMeshStatus(context.Background(), func(context.Context) (network.Status, error) { return st, nil },
		meshStatusPath(), time.Hour, slog.New(slog.DiscardHandler))()
	if _, err := os.Stat(meshStatusPath()); !os.IsNotExist(err) {
		t.Errorf("snapshot left after stop: %v", err)
	}
}
