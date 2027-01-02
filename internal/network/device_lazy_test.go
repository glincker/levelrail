package network

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"testing"
)

func TestLazyDevice_CreatedOnFirstPeer(t *testing.T) {
	ctx := context.Background()
	wg := &fakeWG{}
	created := 0
	count := func(o *deviceOptions) {
		o.newTUN = func(string, int) (tunDevice, error) {
			created++
			return &fakeTUN{name: "wg-test"}, nil
		}
		o.newWG = func(tunDevice, *slog.Logger, string) wgDevice { return wg }
		o.backend = BackendUserspace
	}
	m, err := NewLazyDevice(ctx, privilegedProbe(), WithLogger(quietLogger()), count)
	if err != nil {
		t.Fatalf("NewLazyDevice: %v", err)
	}

	cfg := DeviceConfig{NodeID: "n1", PrivateKey: testKey(1), Address: netip.MustParsePrefix("10.181.0.1/16"), ListenPort: 51820}
	if err := m.Apply(ctx, cfg); err != nil {
		t.Fatalf("Apply without peers: %v", err)
	}
	st, err := m.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if created != 0 || st.Interface != "" || st.Address.IsValid() {
		t.Fatalf("created=%d interface=%q address=%v, want no device without peers", created, st.Interface, st.Address)
	}
	if st.Backend != BackendUserspace || st.ListenPort != 51820 || st.PublicKey.IsZero() {
		t.Errorf("status = %+v, want backend, port and public key before the device exists", st)
	}

	cfg.Peers = []PeerConfig{{NodeID: "n2", PublicKey: testKey(2), AllowedIPs: []netip.Prefix{netip.MustParsePrefix("10.181.0.2/32")}}}
	if err := m.Apply(ctx, cfg); err != nil {
		t.Fatalf("Apply with a peer: %v", err)
	}
	cfg.Peers = nil
	sets := len(wg.sets)
	if err := m.Apply(ctx, cfg); err != nil {
		t.Fatalf("Apply after peer removal: %v", err)
	}
	if created != 1 || len(wg.sets) <= sets {
		t.Errorf("created=%d sets=%d, want one device that also takes the peer removal", created, len(wg.sets))
	}

	if err := m.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
	if !wg.closed {
		t.Error("device not closed")
	}
	if err := m.Apply(ctx, cfg); !errors.Is(err, ErrMeshClosed) {
		t.Errorf("Apply after Close = %v, want ErrMeshClosed", err)
	}
}

func TestLazyDevice_DisabledHostReportsAtOnce(t *testing.T) {
	m, err := NewLazyDevice(context.Background(), fakeProbe{os: "linux"}, WithLogger(quietLogger()))
	if err != nil {
		t.Fatalf("NewLazyDevice: %v", err)
	}
	if _, ok := m.(*Disabled); !ok {
		t.Fatalf("got %T, want *Disabled", m)
	}
}
