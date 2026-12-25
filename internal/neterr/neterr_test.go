package neterr

import (
	"context"
	"net"
	"testing"
)

func TestRecognisesRealSocketErrors(t *testing.T) {
	ctx := context.Background()
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if second, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", addr); err == nil {
		_ = second.Close()
		t.Error("bound an address that is in use")
	} else if !AddrInUse(err) || Refused(err) {
		t.Errorf("address in use not recognised: %v", err)
	}

	accepted := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		accepted <- c
	}()
	client, err := (&net.Dialer{}).DialContext(ctx, "tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	// Closing with no linger sends a reset instead of a normal end.
	if server, ok := (<-accepted).(*net.TCPConn); ok {
		_ = server.SetLinger(0)
		_ = server.Close()
	}
	if _, err := client.Read(make([]byte, 1)); !Reset(err) {
		t.Errorf("reset not recognised: %v", err)
	}

	_ = ln.Close()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp4", addr)
	if err == nil {
		_ = c.Close()
		t.Fatal("dialed a closed port")
	}
	if !Refused(err) {
		t.Errorf("refusal not recognised: %v", err)
	}
}
