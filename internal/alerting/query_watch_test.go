package alerting

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeQueryWatchSource struct {
	mu       sync.Mutex
	breaches []QueryWatchBreach
}

func (f *fakeQueryWatchSource) QueryWatchBreaches(context.Context, time.Time) ([]QueryWatchBreach, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]QueryWatchBreach(nil), f.breaches...), nil
}

func (f *fakeQueryWatchSource) set(b ...QueryWatchBreach) {
	f.mu.Lock()
	f.breaches = b
	f.mu.Unlock()
}

func TestEngine_Tick_QueryWatchAnnouncesSecondWatchWhileFirstFires(t *testing.T) {
	r := Rule{ID: "qw", Kind: KindQueryWatch, Enabled: true}
	rules := newFakeRuleStore(r)
	spy := &spyNotifier{}
	engine := newTestEngine(rules, nil, nil, nil, spy)
	src := &fakeQueryWatchSource{}
	engine.SetQueryWatches(src)
	ctx := context.Background()

	src.set(QueryWatchBreach{WatchID: "qw_1", Condition: "above", Threshold: 5})
	if err := engine.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := engine.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(spy.calls()); n != 1 {
		t.Fatalf("notifications while one watch fires = %d, want 1", n)
	}
	first := spy.calls()[0]
	if !strings.Contains(first.BackupMissingNotice, "qw_1") {
		t.Fatalf("custom rule notice = %q, want the watch id attached", first.BackupMissingNotice)
	}

	src.set(QueryWatchBreach{WatchID: "qw_1", Condition: "above", Threshold: 5}, QueryWatchBreach{WatchID: "qw_2", Condition: "changes"})
	if err := engine.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	calls := spy.calls()
	if len(calls) != 2 || !strings.Contains(calls[1].BackupMissingNotice, "qw_2") {
		t.Fatalf("calls = %d, want a second notice naming qw_2", len(calls))
	}
}
