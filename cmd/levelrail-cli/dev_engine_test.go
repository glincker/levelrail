package main

import (
	"context"
	"testing"
)

func TestWaitForEngineNeverForAnEngineNotSeen(t *testing.T) {
	s := &devSupervisor{sock: "unix:///no/such.sock"}
	if s.waitForEngine(context.Background()) {
		t.Fatal("restarted")
	}
}
