package catalog

import (
	"runtime"
	"sync"
)

// forEachParallel runs fn(i) for every i in [0,n) on a bounded worker pool.
// Callers write results into index-addressed slots, so output order stays
// deterministic; it exists to keep the embedded catalog decode off the
// critical path of process start.
func forEachParallel(n int, fn func(i int)) {
	workers := runtime.GOMAXPROCS(0)
	if workers > n {
		workers = n
	}
	if workers <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	var next int
	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				i := next
				next++
				mu.Unlock()
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}
