package build

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func waitRouter(nodes func(int32) []NodeInfo, wait func(context.Context) time.Duration) (*Router, *atomic.Int32, *atomic.Int32) {
	var calls, demands atomic.Int32
	r := &Router{
		remote: &stubNodeBuilder{}, logger: slog.New(slog.DiscardHandler), waitPoll: time.Millisecond, platformWait: wait,
		policy: func(context.Context) Policy { return Policy{Strategy: StrategyLeastLoaded} },
		query:  func(context.Context, string) Query { return Query{TargetArch: "linux/arm64"} },
		nodes: func(context.Context) ([]NodeInfo, error) {
			return nodes(calls.Add(1)), nil
		},
	}
	r.SetDemandHook(func(Demand) { demands.Add(1) })
	return r, &calls, &demands
}

func amd64Node() NodeInfo {
	return NodeInfo{ID: "n1", Name: "n1", Online: true, AcceptsBuildWorkloads: true, Arch: "linux/amd64"}
}

func TestRouter_PlatformWait(t *testing.T) {
	arm := NodeInfo{ID: "arm", Name: "arm", Online: true, AcceptsBuildWorkloads: true, Arch: "linux/arm64", Elastic: true}
	secs := func(n int) func(context.Context) time.Duration {
		return func(context.Context) time.Duration { return time.Duration(n) * time.Second }
	}
	for name, tc := range map[string]struct {
		wait      func(context.Context) time.Duration
		nodes     func(int32) []NodeInfo
		wantNode  string
		wantKind  FallbackKind
		minLookup int32
	}{
		"module off, nil wait": {nil, func(int32) []NodeInfo { return []NodeInfo{amd64Node()} }, "", FallbackPlatformMissing, 1},
		"wait zero":            {secs(0), func(int32) []NodeInfo { return []NodeInfo{amd64Node()} }, "", FallbackPlatformMissing, 1},
		"runner appears in wait": {secs(30), func(n int32) []NodeInfo {
			if n >= 3 {
				return []NodeInfo{amd64Node(), arm}
			}
			return []NodeInfo{amd64Node()}
		}, "arm", FallbackNone, 3},
	} {
		t.Run(name, func(t *testing.T) {
			r, calls, demands := waitRouter(tc.nodes, tc.wait)
			d := r.Decide(context.Background(), "web")
			if d.Node != tc.wantNode || d.Kind != tc.wantKind || calls.Load() < tc.minLookup {
				t.Fatalf("decision %+v lookups %d", d, calls.Load())
			}
			if tc.wait == nil || tc.wait(context.Background()) == 0 {
				if calls.Load() != 1 || demands.Load() != 0 {
					t.Fatalf("the off path must be a single lookup with no demand, got %d and %d", calls.Load(), demands.Load())
				}
			} else if demands.Load() != 1 {
				t.Fatalf("a waiting build must record its demand once, got %d", demands.Load())
			}
		})
	}
}

func TestRouter_PlatformWaitEndsAtMaxWait(t *testing.T) {
	r, _, _ := waitRouter(func(int32) []NodeInfo { return []NodeInfo{amd64Node()} }, func(context.Context) time.Duration { return 20 * time.Millisecond })
	start := time.Now()
	d := r.Decide(context.Background(), "web")
	if d.Kind != FallbackPlatformMissing || time.Since(start) < 20*time.Millisecond {
		t.Fatalf("decision %+v after %s, want the fallback after the full wait", d, time.Since(start))
	}
}

func TestRouter_PlatformWaitHonorsCancel(t *testing.T) {
	r, _, _ := waitRouter(func(int32) []NodeInfo { return []NodeInfo{amd64Node()} }, func(context.Context) time.Duration { return time.Hour })
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(10*time.Millisecond, cancel)
	done := make(chan Decision, 1)
	go func() { done <- r.Decide(ctx, "web") }()
	select {
	case d := <-done:
		if d.Kind != FallbackPlatformMissing {
			t.Fatalf("decision %+v", d)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the wait ignored the cancelled context")
	}
}

func TestRouter_NoWaitWithoutAnApp(t *testing.T) {
	r, calls, _ := waitRouter(func(int32) []NodeInfo { return []NodeInfo{amd64Node()} }, func(context.Context) time.Duration { return time.Hour })
	if d := r.Decide(context.Background(), ""); d.Kind != FallbackPlatformMissing || calls.Load() != 1 {
		t.Fatalf("a display lookup must never wait: %+v after %d lookups", d, calls.Load())
	}
}

func TestDispatchElasticNodeAlwaysUsesTar(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	nodes := &capNodes{capable: map[string]bool{"el": true, "plain": true}}
	r := &Router{remote: nodes, logger: slog.New(slog.DiscardHandler),
		nodes: func(context.Context) ([]NodeInfo, error) {
			return []NodeInfo{{ID: "el", Elastic: true}, {ID: "plain"}}, nil
		},
		load: func(_ context.Context, rd io.Reader, _ string, _ func(ProgressEvent)) error {
			_, err := io.Copy(io.Discard, rd)
			return err
		},
		transfer: func(context.Context) TransferConfig {
			return TransferConfig{Mode: TransferRegistry, TokenAuth: true, RegistryHost: "reg.example", TokenTTL: time.Minute,
				Issuer: testIssuer(t, &now), Verifier: okVerifier{},
				Pull: func(context.Context, string, string, string) error { return nil }}
		}}
	req := RemoteRequest{Tag: "levelrail/app:b1", Cache: CacheConfig{RegistryRef: "reg.example/cache/app:c"}}
	for _, id := range []string{"el", "plain"} {
		if _, err := r.dispatchWith(context.Background(), id, req, nil); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	if len(nodes.pushed) != 2 || nodes.pushed[0] || !nodes.pushed[1] {
		t.Fatalf("elastic must use tar and a plain capable node registry, got %v", nodes.pushed)
	}
	if !strings.Contains(req.Cache.RegistryRef, "reg.example") {
		t.Fatal("the caller's request must not be mutated")
	}
}

func TestLimiterHoldsNoSlotWhileWaitingForPlatform(t *testing.T) {
	r, calls, _ := waitRouter(func(int32) []NodeInfo { return []NodeInfo{amd64Node()} }, func(context.Context) time.Duration { return time.Hour })
	b := fakeBuilder{fn: func(context.Context, func(ProgressEvent)) (*Result, error) { return &Result{}, nil }}
	l := NewLimiter(b, fixed(Limits{MaxConcurrent: 1, Timeout: time.Minute}), WithDecider(r.Decide))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _, _ = l.Build(ctx, Request{Tag: "reg/web:abc"}, nil); close(done) }()
	for calls.Load() < 3 {
		time.Sleep(time.Millisecond)
	}
	for _, ld := range l.Load() {
		if ld.Running > 0 {
			t.Fatalf("a waiting build holds a slot: %+v", ld)
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the build did not stop after cancel")
	}
}
