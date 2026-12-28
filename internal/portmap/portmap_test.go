package portmap

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"testing"
	"time"
)

// fakeNATPMP answers NAT-PMP only and reports the last requested lifetime.
func fakeNATPMP(t *testing.T) (string, <-chan uint32) {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	lifetimes := make(chan uint32, 4)
	go func() {
		buf := make([]byte, 100)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var out []byte
			switch {
			case n == 2:
				out = make([]byte, 12)
				out[1] = 128
			case n == 12:
				lifetimes <- binary.BigEndian.Uint32(buf[8:])
				out = make([]byte, 16)
				out[1] = 130
				copy(out[10:12], buf[4:6])
			default:
				out = []byte{0, 0, 0, 1}
			}
			_, _ = conn.WriteTo(out, from)
		}
	}()
	return conn.LocalAddr().String(), lifetimes
}

func TestNATPMPMapAndUnmap(t *testing.T) {
	addr, lifetimes := fakeNATPMP(t)
	ctx := context.Background()
	r, err := Discover(ctx, Options{Gateway: net.ParseIP("127.0.0.1"), Internal: net.ParseIP("192.168.1.5"), Timeout: 200 * time.Millisecond, PMPAddr: addr})
	if err != nil || r.Method() != MethodNATPMP {
		t.Fatalf("Discover = %v, %v", r, err)
	}
	m := Mapping{Internal: 443, External: 443, Lifetime: time.Hour}
	if got, err := r.Map(ctx, m); err != nil || got != 443 {
		t.Fatalf("Map = %d, %v", got, err)
	}
	if got := <-lifetimes; got != 3600 {
		t.Fatalf("lifetime = %d", got)
	}
	if err := r.Unmap(ctx, m); err != nil || <-lifetimes != 0 {
		t.Fatalf("Unmap = %v", err)
	}
}

func TestNoRouter(t *testing.T) {
	_, err := Discover(context.Background(), Options{})
	if !errors.Is(err, ErrNoRouter) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseGateway(t *testing.T) {
	table := "Iface Destination Gateway Flags RefCnt Use Metric Mask\neth0 00000000 0101A8C0 0003 0 0 100 00000000\n"
	if got := parseGateway(table); got.String() != "192.168.1.1" {
		t.Fatalf("gateway = %v", got)
	}
}
