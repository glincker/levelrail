package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// The client wait and the server ceiling are one number; this stops them drifting.
func TestShellLiveClientWaitMatchesWeb(t *testing.T) {
	src, err := os.ReadFile("../../web/src/lib/shellLive.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`DEFAULT_TIMEOUT_MS = (\d+)`).FindSubmatch(src)
	if m == nil {
		t.Fatal("DEFAULT_TIMEOUT_MS not found")
	}
	ms, _ := strconv.Atoi(string(m[1]))
	if time.Duration(ms)*time.Millisecond != runtimesettings.ShellLiveClientWait {
		t.Fatalf("web waits %dms, server assumes %s", ms, runtimesettings.ShellLiveClientWait)
	}
	if runtimesettings.ShellLiveSectionTimeoutMax >= runtimesettings.ShellLiveClientWait {
		t.Fatal("entry ceiling must stay under the client wait")
	}
}

func TestShellLiveSkipsTimedOutPath(t *testing.T) {
	var hits atomic.Int32
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() == "/api/v1/domains" {
			hits.Add(1)
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	now := time.Unix(1000, 0)
	s := &shellLive{
		inner:    inner,
		timeout:  func(*http.Request) time.Duration { return 30 * time.Millisecond },
		slowSkip: func(*http.Request) time.Duration { return time.Minute },
		now:      func() time.Time { return now },
	}
	call := func() {
		s.handle(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/shell/live", nil))
	}
	call()
	call()
	if hits.Load() != 1 {
		t.Fatalf("slow path ran %d times, want 1 inside the skip window", hits.Load())
	}
	now = now.Add(2 * time.Minute)
	call()
	if hits.Load() != 2 {
		t.Fatalf("slow path ran %d times after the window, want 2", hits.Load())
	}
}

func TestShellLiveBoundsConcurrentReplays(t *testing.T) {
	var cur, peak atomic.Int32
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := cur.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		cur.Add(-1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	})
	paths := make([]string, 40)
	for i := range paths {
		paths[i] = fmt.Sprintf("/api/v1/p%d", i)
	}
	s := &shellLive{
		inner:         inner,
		paths:         func(*http.Request) []string { return paths },
		bundleReplays: func(*http.Request) int { return 4 },
		totalReplays:  func(*http.Request) int { return 6 },
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			s.handle(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/home/bundle", nil))
		})
	}
	wg.Wait()
	if peak.Load() > 6 {
		t.Fatalf("peak replays %d, want at most the total cap 6", peak.Load())
	}
}

func TestShellLiveOversizedBodyIsNotBuffered(t *testing.T) {
	var wrote atomic.Int64
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		chunk := make([]byte, 1024)
		for range 64 {
			n, _ := w.Write(chunk)
			wrote.Add(int64(n))
		}
	})
	rec := &shellSectionWriter{header: http.Header{}, max: 4096}
	inner.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if !rec.over || rec.body.Len() > 4096 {
		t.Fatalf("over=%v buffered=%d, want over and nothing past the cap", rec.over, rec.body.Len())
	}
	s := &shellLive{
		inner:    inner,
		maxBytes: func(*http.Request) int { return 4096 },
		paths:    func(*http.Request) []string { return []string{"/api/v1/big"} },
	}
	w := httptest.NewRecorder()
	s.handle(w, httptest.NewRequest(http.MethodGet, "/api/v1/shell/live", nil))
	if got := strings.TrimSpace(w.Body.String()); got != `{"entries":{}}` {
		t.Fatalf("oversized entry kept: %s", got)
	}
}

func TestShellLiveSlowMapStaysBounded(t *testing.T) {
	now := time.Unix(1000, 0)
	s := &shellLive{now: func() time.Time { return now }}
	for i := range maxSlowEntries + 50 {
		s.markSlow(fmt.Sprintf("/p%d", i), time.Minute)
	}
	if len(s.slowUntil) > maxSlowEntries {
		t.Fatalf("slowUntil grew to %d", len(s.slowUntil))
	}
	now = now.Add(2 * time.Minute)
	s.markSlow("/fresh", time.Minute)
	if len(s.slowUntil) != 1 {
		t.Fatalf("expired keys not pruned: %d left", len(s.slowUntil))
	}
}
