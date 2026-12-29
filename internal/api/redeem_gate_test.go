package api

import (
	"testing"
	"time"
)

func TestAwaitRedeemsWaitsForHeldRedeem(t *testing.T) {
	t.Parallel()
	rt := &Router{}
	release := rt.holdRedeem()
	done := make(chan struct{})
	go func() {
		rt.awaitRedeems()
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("returned while a redemption was in flight")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("did not return after the redemption ended")
	}
}
