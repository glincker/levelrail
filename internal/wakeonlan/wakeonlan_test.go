package wakeonlan

import (
	"bytes"
	"context"
	"net"
	"testing"
)

func TestPacketLayout(t *testing.T) {
	p, err := Packet("aa:bb:cc:dd:ee:ff")
	if err != nil || len(p) != 102 {
		t.Fatalf("packet len %d err %v", len(p), err)
	}
	if !bytes.Equal(p[:6], bytes.Repeat([]byte{0xff}, 6)) || !bytes.Equal(p[96:], []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}) {
		t.Fatalf("bad layout %x", p)
	}
}

func TestParseMACAndBroadcast(t *testing.T) {
	if m, err := ParseMAC("AA-BB-CC-DD-EE-FF"); err != nil || m != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("mac %q %v", m, err)
	}
	if _, err := ParseMAC("aa:bb"); err == nil {
		t.Fatal("short mac accepted")
	}
	for _, ok := range []string{"", "192.168.1.255", "10.0.0.255", "255.255.255.255"} {
		if _, err := CheckBroadcast(ok); err != nil {
			t.Fatalf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"8.8.8.8", "example.com", "::1"} {
		if _, err := CheckBroadcast(bad); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestSendWritesPacket(t *testing.T) {
	c1, c2 := net.Pipe()
	got := make(chan []byte, 1)
	go func() {
		buf := make([]byte, 200)
		n, _ := c2.Read(buf)
		got <- buf[:n]
	}()
	var addr string
	dial := func(_ context.Context, _, a string) (net.Conn, error) { addr = a; return c1, nil }
	if err := Send(context.Background(), dial, "aa:bb:cc:dd:ee:ff", "192.168.1.255", 9); err != nil {
		t.Fatal(err)
	}
	if addr != "192.168.1.255:9" || len(<-got) != 102 {
		t.Fatalf("addr %q", addr)
	}
	if err := Send(context.Background(), dial, "aa:bb:cc:dd:ee:ff", "8.8.8.8", 9); err == nil {
		t.Fatal("public target allowed")
	}
}
