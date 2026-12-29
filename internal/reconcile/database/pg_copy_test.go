package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/store"
)

func TestCopyHealth(t *testing.T) {
	tests := []struct {
		name, sender, primaryLag, copyAge, want string
	}{
		{"healthy", "streaming", "1", "0", store.DatabaseCopyStreaming},
		{"not connected", "", "", "0", store.DatabaseCopyDisconnected},
		{"catching up", "catchup", "0", "0", store.DatabaseCopyLagging},
		{"unknown lag", "streaming", "", "-1", store.DatabaseCopyLagging},
		{"past the limit", "streaming", "", "31", store.DatabaseCopyLagging},
		{"primary sees more lag", "streaming", "40", "0", store.DatabaseCopyLagging},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := copyHealth(tt.sender, "10", tt.primaryLag, tt.copyAge, 30); got.State != tt.want {
				t.Errorf("state = %q (%s), want %q", got.State, got.Message, tt.want)
			}
		})
	}
}

func TestNamesForCopyKeepsZonesApart(t *testing.T) {
	a, b := namesForCopy("orders", "eu-b"), namesForCopy("orders", "eu_b")
	if a.slot == b.slot || a.role == b.role || a.container == b.container {
		t.Errorf("names collide: %+v and %+v", a, b)
	}
}

type fixedEndpoints map[string]string

func (f fixedEndpoints) Endpoint(_ context.Context, id string) (meshpath.Path, error) {
	ip, ok := f[id]
	return meshpath.Path{Usable: ok, Address: ip}, nil
}

type readerStore struct {
	copies []store.DatabaseCopy
	labels map[string]map[string]string
}

func (s readerStore) ListDatabaseCopies(context.Context, string) ([]store.DatabaseCopy, error) {
	return s.copies, nil
}

func (s readerStore) ListNodeLabels(context.Context) (map[string]map[string]string, error) {
	return s.labels, nil
}

func (s readerStore) GetDatabaseMeshPort(context.Context, string) (int, error) { return 25000, nil }

func TestCopyReaderReadEndpoint(t *testing.T) {
	labels := map[string]map[string]string{"app-b": {"zone": "b"}, "app-a": {"zone": "a"}}
	endpoints := fixedEndpoints{"app-b": "10.0.0.3", "app-a": "10.0.0.4", "node-b": "10.0.0.2"}
	lag := func(n int64) *int64 { return &n }
	tests := []struct {
		name, app, state string
		lag              *int64
		want             bool
	}{
		{"same zone healthy", "app-b", store.DatabaseCopyStreaming, lag(1), true},
		{"other zone", "app-a", store.DatabaseCopyStreaming, lag(1), false},
		{"past the lag limit", "app-b", store.DatabaseCopyStreaming, lag(31), false},
		{"unknown lag", "app-b", store.DatabaseCopyStreaming, nil, false},
		{"not streaming", "app-b", store.DatabaseCopyLagging, lag(1), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := CopyReader{
				Store: readerStore{labels: labels, copies: []store.DatabaseCopy{{NodeID: "node-b", Zone: "b",
					Role: store.DatabaseCopyReplica, State: tt.state, LagSeconds: tt.lag}}},
				Endpoints:     endpoints,
				MaxLagSeconds: func(context.Context) int { return 30 },
			}
			host, port, ok, err := r.ReadEndpoint(context.Background(), tt.app, "orders")
			if err != nil || ok != tt.want {
				t.Fatalf("ok = %v err = %v, want ok %v", ok, err, tt.want)
			}
			if ok && (host != "10.0.0.2" || port != 25000) {
				t.Errorf("endpoint = %s:%d", host, port)
			}
		})
	}
}

type readSecrets struct {
	CopySecrets
	stored bool
}

func (s readSecrets) Exists(context.Context, string, string) (bool, error) { return s.stored, nil }
func (s readSecrets) Resolve(context.Context, string, string) (string, error) {
	return "test-only-read", nil
}

func TestCopyReaderReadLogin(t *testing.T) {
	tests := []struct {
		name, state string
		stored      bool
		wantOK      bool
		wantErr     bool
	}{
		{"copy with a login", store.DatabaseCopyLagging, true, true, false},
		{"login not created yet never falls back", store.DatabaseCopyPending, false, false, true},
		{"last copy being removed", store.DatabaseCopyRemoving, true, false, false},
		{"no copy", "", true, false, false},
	}
	for _, tt := range tests {
		var copies []store.DatabaseCopy
		if tt.state != "" {
			copies = []store.DatabaseCopy{{Role: store.DatabaseCopyReplica, State: tt.state}}
		}
		user, _, ok, err := CopyReader{Store: readerStore{copies: copies}, Secrets: readSecrets{stored: tt.stored}}.ReadLogin(context.Background(), "orders")
		if ok != tt.wantOK || (err != nil) != tt.wantErr || (ok && user != CopyReadUser) {
			t.Errorf("%s: user %q ok %v err %v", tt.name, user, ok, err)
		}
	}
}

func TestCopyReplicationRuleAndSlotCap(t *testing.T) {
	c := NewCopyController(CopyConfig{})
	for ip, want := range map[string]string{
		"10.181.0.3": "host replication r 10.181.0.3/32 scram-sha-256",
		"fd00::3":    "host replication r fd00::3/128 scram-sha-256",
	} {
		if got, err := c.replicationRule("r", ip); err != nil || got != want {
			t.Errorf("rule for %s = %q, %v", ip, got, err)
		}
	}
	for _, tt := range []struct {
		setting     int
		freeKB, wal int64
		percent     int
		want        int
	}{
		{4096, 100 << 20, 0, 50, 4096},
		{4096, 2 << 20, 0, 50, 1024},
		{4096, 1 << 20, 1 << 20, 50, 1024},
		{4096, 0, 0, 50, copyMinCapMB},
	} {
		if got := slotCap(tt.setting, tt.freeKB, tt.wal, tt.percent); got != tt.want {
			t.Errorf("slotCap(%d, %d, %d, %d) = %d, want %d", tt.setting, tt.freeKB, tt.wal, tt.percent, got, tt.want)
		}
	}
}

func TestCopyFingerprintChangesOnlyForAlpineKeyOwner(t *testing.T) {
	c := NewCopyController(CopyConfig{Database: "main", Zone: "b", TLS: &TLSMaterial{CertPEM: []byte("CERT"), KeyPEM: []byte("KEY")}})
	for version, unchanged := range map[string]bool{"16": true, "16-alpine": false} {
		spec, err := c.replicaSpec(&store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: version},
			namesForCopy("main", "b"), &copyPrimary{port: 5432}, "10.181.0.3")
		if err != nil {
			t.Fatalf("replicaSpec() error = %v", err)
		}
		// The shape released copies were fingerprinted with.
		before, err := json.Marshal(struct {
			Image     string
			Command   []string
			Ports     []docker.PortBinding
			Resources *docker.Resources
			TLS       bool
		}{spec.Image, spec.Command, spec.Ports, spec.Resources, true})
		if err != nil {
			t.Fatalf("Marshal() error = %v", err)
		}
		sum := sha256.Sum256(before)
		if got := spec.Labels[copyConfigLabel] == hex.EncodeToString(sum[:8]); got != unchanged {
			t.Errorf("%s: fingerprint unchanged = %v, want %v", version, got, unchanged)
		}
	}
}
