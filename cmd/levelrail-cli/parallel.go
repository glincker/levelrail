package main

import (
	"os"
	"sync"
)

const (
	// parallelReadsEnv caps how many read requests one command keeps in flight.
	parallelReadsEnv     = "LEVELRAIL_CLI_PARALLEL"
	parallelReadsDefault = 6
)

// parallelMap calls fn for every item with bounded concurrency and returns the
// results in item order. fn must only read.
func parallelMap[T, R any](items []T, fn func(T) R) []R {
	out := make([]R, len(items))
	sem := make(chan struct{}, envIntDefault(os.LookupEnv, parallelReadsEnv, parallelReadsDefault))
	var wg sync.WaitGroup
	for i, item := range items {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() {
				<-sem
				wg.Done()
			}()
			out[i] = fn(item)
		}()
	}
	wg.Wait()
	return out
}
