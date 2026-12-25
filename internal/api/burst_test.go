//go:build !windows

package api

// Burst harness: peak heap, goroutines and CPU while a seeded fleet takes a
// dashboard rush and a webhook storm. Opt in with LR_SCALE=1 (LR_BURST_N apps).

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"runtime/metrics"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type burstPeak struct {
	stop  chan struct{}
	done  chan struct{}
	heap  atomic.Uint64
	total atomic.Uint64
	gor   atomic.Int64
}

// startBurstPeak samples runtime/metrics, which does not stop the world, so the probe itself stays cheap.
func startBurstPeak() *burstPeak {
	p := &burstPeak{stop: make(chan struct{}), done: make(chan struct{})}
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/total:bytes"}}
	go func() {
		defer close(p.done)
		t := time.NewTicker(2 * time.Millisecond)
		defer t.Stop()
		for {
			metrics.Read(s)
			if v := s[0].Value.Uint64(); v > p.heap.Load() {
				p.heap.Store(v)
			}
			if v := s[1].Value.Uint64(); v > p.total.Load() {
				p.total.Store(v)
			}
			if g := int64(runtime.NumGoroutine()); g > p.gor.Load() {
				p.gor.Store(g)
			}
			select {
			case <-p.stop:
				return
			case <-t.C:
			}
		}
	}()
	return p
}

func (p *burstPeak) end() (heapMiB, totalMiB float64, goroutines int64) {
	close(p.stop)
	<-p.done
	return float64(p.heap.Load()) / 1048576, float64(p.total.Load()) / 1048576, p.gor.Load()
}

func burstCPU() time.Duration {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

func burstPhase(t *testing.T, name string, fn func() string) {
	t.Helper()
	runtime.GC()
	cpu0, wall0 := burstCPU(), time.Now()
	p := startBurstPeak()
	extra := fn()
	heap, total, gor := p.end()
	t.Logf("%-16s wall=%s cpu=%s peak_heap=%.1fMiB peak_total=%.1fMiB peak_goroutines=%d %s",
		name, time.Since(wall0).Round(time.Millisecond), (burstCPU() - cpu0).Round(time.Millisecond), heap, total, gor, extra)
}

func burstEnvInt(key string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(key)); err == nil && n > 0 {
		return n
	}
	return def
}

func TestBurst_ControlPlane(t *testing.T) {
	if testing.Short() || os.Getenv("LR_SCALE") == "" {
		t.Skip("burst harness, set LR_SCALE=1 (skipped under -short)")
	}
	n := burstEnvInt("LR_BURST_N", 500)
	sessions := burstEnvInt("LR_BURST_SESSIONS", 200)
	hooks := burstEnvInt("LR_BURST_HOOKS", 300)
	hookKiB := burstEnvInt("LR_BURST_HOOK_KIB", 512)

	rt, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	h := rt.Handler()
	scaleSeed(t, db, n)
	tok := seedMatrixToken(t, db, "root", []string{AbilityRoot})

	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	t.Logf("idle apps=%d deploys=%d heap_inuse=%.1fMiB sys=%.1fMiB goroutines=%d",
		n, n*3, float64(ms.HeapInuse)/1048576, float64(ms.Sys)/1048576, runtime.NumGoroutine())

	for _, ep := range scaleEndpoints() {
		scaleGet(h, tok, ep.path)
		runtime.ReadMemStats(&ms)
		before := ms.TotalAlloc
		const reqs = 20
		for range reqs {
			scaleGet(h, tok, ep.path)
		}
		runtime.ReadMemStats(&ms)
		t.Logf("alloc/request %-15s %.2fMiB", ep.name, float64(ms.TotalAlloc-before)/reqs/1048576)
	}

	burstPhase(t, "dashboard rush", func() string {
		var wg sync.WaitGroup
		var errs atomic.Int64
		for range sessions {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for _, ep := range scaleEndpoints() {
					if _, code := scaleGet(h, tok, ep.path); code != http.StatusOK {
						errs.Add(1)
					}
				}
			}()
		}
		wg.Wait()
		return fmt.Sprintf("sessions=%d non200=%d", sessions, errs.Load())
	})

	body := bytes.Repeat([]byte("a"), hookKiB<<10)
	burstPhase(t, "webhook storm", func() string {
		var wg sync.WaitGroup
		var mu sync.Mutex
		codes := map[int]int{}
		start := make(chan struct{})
		for i := range hooks {
			wg.Add(1)
			go func() {
				defer wg.Done()
				req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/webhooks/github/svc-%04d", i%n), bytes.NewReader(body))
				req.Header.Set("X-GitHub-Event", "push")
				req.Header.Set("X-Hub-Signature-256", "sha256=00")
				req.RemoteAddr = fmt.Sprintf("10.%d.%d.1:443", i/250, i%250)
				rec := httptest.NewRecorder()
				<-start
				h.ServeHTTP(rec, req)
				mu.Lock()
				codes[rec.Code]++
				mu.Unlock()
			}()
		}
		close(start)
		wg.Wait()
		return fmt.Sprintf("hooks=%d body=%dKiB codes=%v", hooks, hookKiB, codes)
	})

	runtime.GC()
	runtime.ReadMemStats(&ms)
	t.Logf("after heap_inuse=%.1fMiB goroutines=%d", float64(ms.HeapInuse)/1048576, runtime.NumGoroutine())
}
