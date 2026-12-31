package main

import (
	"context"
	"testing"
)

func TestCheckLastEngineSkips(t *testing.T) {
	dir := t.TempDir()
	// None of these may reach the engine: there is no docker command here.
	c := &devContainer{host: "unix:///a.sock"}
	if err := c.checkLastEngine(context.Background(), dir); err != nil {
		t.Fatalf("no record: %v", err)
	}
	rememberEngine(dir, "unix:///a.sock", "v")
	if err := c.checkLastEngine(context.Background(), dir); err != nil {
		t.Fatalf("same engine: %v", err)
	}
	c = &devContainer{host: "unix:///b.sock", freshEngine: true}
	if err := c.checkLastEngine(context.Background(), dir); err != nil {
		t.Fatalf("fresh: %v", err)
	}
}
