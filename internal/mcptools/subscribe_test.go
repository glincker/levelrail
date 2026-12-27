package mcptools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSubscribedResourceReportsAChange(t *testing.T) {
	var image atomic.Value
	image.Store("nginx:1")
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]apiclient.AppResource{{Name: "web", Image: image.Load().(string)}})
	}))
	defer api.Close()

	w := newResourceWatcher(apiclient.NewClient(api.URL, "t"))
	w.interval = time.Hour
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"},
		&mcp.ServerOptions{SubscribeHandler: w.subscribe, UnsubscribeHandler: w.unsubscribe})
	w.server = server
	registerResources(server, w.client)

	updated := make(chan string, 4)
	client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, &mcp.ClientOptions{
		ResourceUpdatedHandler: func(_ context.Context, r *mcp.ResourceUpdatedNotificationRequest) { updated <- r.Params.URI },
	})
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()

	uri := resourceURI("apps")
	if err := session.Subscribe(ctx, &mcp.SubscribeParams{URI: uri}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	// The SDK subscribes and unsubscribes on its own goroutine, so wait for the handler to run.
	waitFor(t, "the watcher to register", func() bool { return len(w.prune()) == 1 })
	deadline := time.After(5 * time.Second)
	for tag, notified := 2, false; !notified; tag++ {
		image.Store(fmt.Sprintf("nginx:%d", tag))
		w.poll(ctx)
		select {
		case got := <-updated:
			if got != uri {
				t.Fatalf("updated %q", got)
			}
			notified = true
		case <-time.After(50 * time.Millisecond):
		case <-deadline:
			t.Fatal("no update notification")
		}
	}
	if err := session.Unsubscribe(ctx, &mcp.UnsubscribeParams{URI: uri}); err != nil {
		t.Fatalf("unsubscribe: %v", err)
	}
	waitFor(t, "the watcher to drop the resource", func() bool { return len(w.prune()) == 0 })
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out waiting for " + what)
		}
	}
}
