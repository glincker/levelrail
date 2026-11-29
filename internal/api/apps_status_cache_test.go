package api

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func statusCacheRouter(t *testing.T, ttlSeconds string) (*Router, *store.DB, *atomic.Int32) {
	t.Helper()
	rt, db := newTestRouter(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	if ttlSeconds != "" {
		if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyStatusBucketCacheSeconds, json.RawMessage(ttlSeconds), "test"); err != nil {
			t.Fatal(err)
		}
	}
	var scans atomic.Int32
	rt.statusBuckets.scan = func(_ context.Context, svcs []store.DesiredService) (map[string]string, error) {
		scans.Add(1)
		time.Sleep(20 * time.Millisecond)
		out := map[string]string{}
		for _, s := range svcs {
			out[s.Name] = appBucketRunning
		}
		return out, nil
	}
	return rt, db, &scans
}

func svcNames(names ...string) []store.DesiredService {
	out := make([]store.DesiredService, len(names))
	for i, n := range names {
		out[i] = store.DesiredService{Name: n}
	}
	return out
}

func TestStatusBucketCache_ConcurrentCallsShareOneScan(t *testing.T) {
	t.Parallel()
	rt, _, scans := statusCacheRouter(t, "")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := rt.cachedAppStatusBuckets(context.Background(), svcNames("a", "b")); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := scans.Load(); n != 1 {
		t.Fatalf("scans = %d, want 1", n)
	}
}

func TestStatusBucketCache_DifferentVisibleSetNeverSharesBuckets(t *testing.T) {
	t.Parallel()
	rt, _, scans := statusCacheRouter(t, "")
	ctx := context.Background()
	full, err := rt.cachedAppStatusBuckets(ctx, svcNames("a", "b", "secret"))
	if err != nil || len(full) != 3 {
		t.Fatalf("full = %v %v", full, err)
	}
	limited, err := rt.cachedAppStatusBuckets(ctx, svcNames("b", "a"))
	if err != nil {
		t.Fatal(err)
	}
	if _, leaked := limited["secret"]; leaked || len(limited) != 2 {
		t.Fatalf("denied app leaked into another caller's result: %v", limited)
	}
	if scans.Load() != 2 {
		t.Fatalf("scans = %d, want one per visible set", scans.Load())
	}
	// Same set in another order is the same caller view and hits the cache.
	if _, err := rt.cachedAppStatusBuckets(ctx, svcNames("a", "b")); err != nil || scans.Load() != 2 {
		t.Fatalf("reordered set rescanned: %d %v", scans.Load(), err)
	}
}

func TestStatusBucketCache_ZeroTTLDisablesCaching(t *testing.T) {
	t.Parallel()
	rt, db, _ := statusCacheRouter(t, "0")
	seedSearchApps(t, db, "z")
	setAppCondition(t, db, "z", reconcile.ConditionTrue)
	svcs := svcNames("z")
	rt.statusBuckets.scan = nil
	ctx := context.Background()
	b, err := rt.cachedAppStatusBuckets(ctx, svcs)
	if err != nil || b["z"] != appBucketRunning {
		t.Fatalf("first = %v %v", b, err)
	}
	setAppCondition(t, db, "z", reconcile.ConditionFalse)
	if b, _ = rt.cachedAppStatusBuckets(ctx, svcs); b["z"] != appBucketFailing {
		t.Fatalf("ttl 0 served a stale result: %v", b)
	}
}

func TestStatusBucketCache_StaleEntryExpires(t *testing.T) {
	t.Parallel()
	rt, _, scans := statusCacheRouter(t, "5")
	now := time.Unix(1000, 0)
	rt.statusBuckets.now = func() time.Time { return now }
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := rt.cachedAppStatusBuckets(ctx, svcNames("a")); err != nil {
			t.Fatal(err)
		}
	}
	if scans.Load() != 1 {
		t.Fatalf("within ttl scans = %d, want 1", scans.Load())
	}
	now = now.Add(6 * time.Second)
	if _, err := rt.cachedAppStatusBuckets(ctx, svcNames("a")); err != nil || scans.Load() != 2 {
		t.Fatalf("expired entry not rescanned: %d %v", scans.Load(), err)
	}
}

func TestStatusBucketCache_HandlersShareOneScan(t *testing.T) {
	t.Parallel()
	rt, db, scans := statusCacheRouter(t, "")
	seedSearchApps(t, db, "h1", "h2")
	root := seedMatrixToken(t, db, "root", []string{AbilityRoot})
	rt.statusBuckets.scan = func(ctx context.Context, svcs []store.DesiredService) (map[string]string, error) {
		scans.Add(1)
		return rt.appStatusBuckets(ctx, svcs)
	}
	getAppsSummary(t, rt, root, "")
	getAppsSummary(t, rt, root, "")
	listAppNames(t, rt, root, "status=failing&limit=8")
	if n := scans.Load(); n != 1 {
		t.Fatalf("handlers scanned %d times, want 1 shared scan", n)
	}
	rt.statusBuckets.invalidate()
	getAppsSummary(t, rt, root, "")
	if n := scans.Load(); n != 2 {
		t.Fatalf("scans after invalidate = %d, want 2", n)
	}
}

func TestStatusBucketCache_ErrorIsNotCached(t *testing.T) {
	t.Parallel()
	rt, _, _ := statusCacheRouter(t, "")
	var calls atomic.Int32
	rt.statusBuckets.scan = func(context.Context, []store.DesiredService) (map[string]string, error) {
		if calls.Add(1) == 1 {
			return nil, context.DeadlineExceeded
		}
		return map[string]string{"a": appBucketRunning}, nil
	}
	if _, err := rt.cachedAppStatusBuckets(context.Background(), svcNames("a")); err == nil {
		t.Fatal("want first scan error")
	}
	if b, err := rt.cachedAppStatusBuckets(context.Background(), svcNames("a")); err != nil || b["a"] != appBucketRunning {
		t.Fatalf("error was cached: %v %v", b, err)
	}
}

func TestStatusBucketKey_IncludesNodeID(t *testing.T) {
	t.Parallel()
	a := []store.DesiredService{{Name: "a", NodeID: "n1"}}
	b := []store.DesiredService{{Name: "a", NodeID: "n2"}}
	if statusBucketKey(a) == statusBucketKey(b) {
		t.Fatal("node id must change the key")
	}
}

func TestStatusBucketCache_CancelledCallerReturnsEarly(t *testing.T) {
	t.Parallel()
	rt, _, _ := statusCacheRouter(t, "")
	release := make(chan struct{})
	defer close(release)
	rt.statusBuckets.scan = func(context.Context, []store.DesiredService) (map[string]string, error) {
		<-release
		return map[string]string{}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := rt.cachedAppStatusBuckets(ctx, svcNames("a"))
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("want ctx error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled caller kept waiting on the shared scan")
	}
}
