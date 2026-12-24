package main

import (
	"testing"
	"time"
)

func TestLateLoopStopIsBounded(t *testing.T) {
	release := make(chan struct{})
	start, stopped := lateLoop(func() { <-release })
	if !stopped(time.Hour) {
		t.Fatal("a loop that never started was waited for")
	}
	start()
	if stopped(time.Millisecond) {
		t.Fatal("a running loop was reported as stopped")
	}
	close(release)
	if !stopped(time.Minute) {
		t.Fatal("a finished loop was not noticed")
	}
}
