package mqttpub

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestPublishSendsRetainedMessagesAfterConnack(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		head := make([]byte, 2)
		if _, err := io.ReadFull(c, head); err != nil {
			return
		}
		if _, err := io.ReadFull(c, make([]byte, head[1])); err != nil {
			return
		}
		_, _ = c.Write([]byte{packetConnack, 2, 0, 0})
		rest, _ := io.ReadAll(c)
		got <- string(rest)
	}()
	msgs := Messages(Options{Discovery: "homeassistant", Prefix: "lr", Device: "Box", ExpireAfter: time.Minute},
		[]Entity{{Kind: KindApp, ID: "web", Name: "web", State: "running"}})
	cfg := Config{Addr: ln.Addr().String(), Username: "u", Password: "p", ClientID: "c", Timeout: 5 * time.Second}
	if err := Publish(context.Background(), cfg, msgs); err != nil {
		t.Fatal(err)
	}
	sent := <-got
	for _, want := range []string{"homeassistant/sensor/box/app_web/config", "lr/app/web/staterunning"} {
		if !strings.Contains(sent, want) {
			t.Fatalf("missing %q in %q", want, sent)
		}
	}
}
