package eventhook

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dataexport"
	"github.com/glincker/levelrail/internal/store"
)

func TestHangingReceiverDoesNotBlockOthersOrIntake(t *testing.T) {
	t.Setenv(dataexport.AllowPrivateEnv, "true")
	release := make(chan struct{})
	var mu sync.Mutex
	var slowCalls int
	var got []string
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		mu.Lock()
		slowCalls++
		mu.Unlock()
		<-release
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		got = append(got, r.Header.Get("X-Acme-Event"))
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer fast.Close()

	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "lanes.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := NewService(Deps{Store: db, Secrets: &memSecrets{m: map[string]string{}}, Config: DefaultConfig(), Brand: "acme"})
	slowHook, _, err := svc.Create(ctx, Input{Name: "slow", URL: slow.URL, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Create(ctx, Input{Name: "fast", URL: fast.URL, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	fastGot := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
	waitFor := func(n int) {
		t.Helper()
		for range 200 {
			if len(fastGot()) >= n {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("healthy receiver got %v, want %d events", fastGot(), n)
	}

	svc.fanOut(ctx, Event{Type: "apps.one"})
	svc.dispatch(ctx)
	waitFor(1)
	// The slow lane is still busy: a second pass must not send its row again.
	svc.fanOut(ctx, Event{Type: "apps.two"})
	for range 200 {
		svc.dispatch(ctx)
		if len(fastGot()) >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	waitFor(2)
	if want := []string{"apps.one", "apps.two"}; !slices.Equal(fastGot(), want) {
		t.Errorf("order = %v, want %v", fastGot(), want)
	}
	mu.Lock()
	calls := slowCalls
	mu.Unlock()
	if calls > 1 {
		t.Errorf("hanging receiver called %d times while its lane was busy", calls)
	}
	close(release)
	svc.lanes.wg.Wait()
	ds, err := db.ListEventDeliveries(ctx, slowHook.ID, 10)
	if err != nil || len(ds) != 2 {
		t.Fatalf("slow deliveries = %+v, %v", ds, err)
	}
}

func TestShutdownQueuesBufferedEvents(t *testing.T) {
	t.Setenv(dataexport.AllowPrivateEnv, "true")
	svc, db := newTestService(t, nil)
	ctx := context.Background()
	hook, _, err := svc.Create(ctx, Input{Name: "a", URL: "http://127.0.0.1:1", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	svc.Emit(Event{Type: "apps.one"})
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	svc.Run(stopped)
	if ds, err := db.ListEventDeliveries(ctx, hook.ID, 10); err != nil || len(ds) != 1 {
		t.Fatalf("deliveries = %+v, %v", ds, err)
	}
}
