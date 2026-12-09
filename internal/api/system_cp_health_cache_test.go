package api

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCPHealthCacheComputesOnceForConcurrentCalls(t *testing.T) {
	var c cpHealthCache
	var calls atomic.Int32
	compute := func() (cpHealthResource, bool) {
		calls.Add(1)
		time.Sleep(50 * time.Millisecond)
		return cpHealthResource{Status: "ok"}, true
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.get(time.Minute, compute)
		}()
	}
	wg.Wait()
	c.get(time.Minute, compute)
	if n := calls.Load(); n != 1 {
		t.Fatalf("computed %d times, want 1", n)
	}
	c.get(0, compute)
	if n := calls.Load(); n != 2 {
		t.Fatalf("ttl 0 must bypass the cache, computed %d times", n)
	}
}
