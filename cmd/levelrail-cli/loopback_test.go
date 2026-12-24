package main

import (
	"context"
	"net"
	"testing"
)

func TestClosedLoopbackPortReadsAsFree(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr, port := ln.Addr().String(), ln.Addr().(*net.TCPAddr).Port
	if !loopbackAnswers(context.Background(), "tcp4", addr) {
		t.Fatal("a listener must answer")
	}
	_ = ln.Close()
	if loopbackAnswers(context.Background(), "tcp4", addr) || !vmPortFree(port) {
		t.Fatalf("closed port %d reads as in use", port)
	}
}
