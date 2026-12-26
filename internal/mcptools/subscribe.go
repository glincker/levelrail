package mcptools

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Env vars tuning how subscribed resources are watched.
const (
	EnvSubscribeInterval = "APP_MCP_SUBSCRIBE_INTERVAL"
	EnvSubscribeMax      = "APP_MCP_SUBSCRIBE_MAX"
)

const (
	defaultSubscribeInterval = 15 * time.Second
	minSubscribeInterval     = time.Second
	defaultSubscribeMax      = 20
)

var errSubscribeFull = errors.New("too many subscribed resources, unsubscribe from one first")

var blockMarkerRe = regexp.MustCompile(`id=[0-9a-f]{16}`)

type watched struct {
	sessions map[*mcp.ServerSession]bool
	sum      [sha256.Size]byte
}

// resourceWatcher polls subscribed resources and reports the ones that changed.
type resourceWatcher struct {
	client   *apiclient.Client
	server   *mcp.Server
	interval time.Duration
	max      int

	mu     sync.Mutex
	uris   map[string]*watched
	cancel context.CancelFunc
}

func newResourceWatcher(client *apiclient.Client) *resourceWatcher {
	// ref: 4fcef1ec4c08
	w := &resourceWatcher{client: client, interval: defaultSubscribeInterval, max: defaultSubscribeMax, uris: map[string]*watched{}}
	if d, err := time.ParseDuration(os.Getenv(EnvSubscribeInterval)); err == nil && d >= minSubscribeInterval {
		w.interval = d
	}
	if n, err := strconv.Atoi(os.Getenv(EnvSubscribeMax)); err == nil && n > 0 {
		w.max = n
	}
	return w
}

// snapshot reads the resource with the server's own token, so abilities apply as on a read.
func (w *resourceWatcher) snapshot(ctx context.Context, uri string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != resourceScheme {
		return sum, mcp.ResourceNotFoundError(uri)
	}
	seg := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(seg) == 1 && seg[0] == "" {
		seg = nil
	}
	_, body, err := readResource(ctx, w.client, u, seg)
	if errors.Is(err, errResourceNotFound) {
		return sum, mcp.ResourceNotFoundError(uri)
	}
	if err != nil {
		return sum, errors.New("read resource " + uri + " failed")
	}
	// The untrusted data wrapper carries a random marker per read, so hash the content inside it.
	return sha256.Sum256([]byte(blockMarkerRe.ReplaceAllString(body, ""))), nil
}

func (w *resourceWatcher) subscribe(ctx context.Context, req *mcp.SubscribeRequest) error {
	uri := req.Params.URI
	sum, err := w.snapshot(ctx, uri)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	e := w.uris[uri]
	if e == nil {
		if len(w.uris) >= w.max {
			return errSubscribeFull
		}
		e = &watched{sessions: map[*mcp.ServerSession]bool{}, sum: sum}
		w.uris[uri] = e
	}
	e.sessions[req.Session] = true
	if w.cancel == nil {
		loopCtx, cancel := context.WithCancel(context.Background())
		w.cancel = cancel
		go w.run(loopCtx)
	}
	return nil
}

func (w *resourceWatcher) unsubscribe(_ context.Context, req *mcp.UnsubscribeRequest) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if e := w.uris[req.Params.URI]; e != nil {
		delete(e.sessions, req.Session)
		if len(e.sessions) == 0 {
			delete(w.uris, req.Params.URI)
		}
	}
	w.stopIfIdle()
	return nil
}

// stopIfIdle ends the poll loop. The caller holds mu.
func (w *resourceWatcher) stopIfIdle() {
	if len(w.uris) == 0 && w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
}

// prune drops sessions that disconnected without unsubscribing and returns what is left to read.
func (w *resourceWatcher) prune() []string {
	live := map[*mcp.ServerSession]bool{}
	for s := range w.server.Sessions() {
		live[s] = true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for uri, e := range w.uris {
		for s := range e.sessions {
			if !live[s] {
				delete(e.sessions, s)
			}
		}
		if len(e.sessions) == 0 {
			delete(w.uris, uri)
			continue
		}
		out = append(out, uri)
	}
	w.stopIfIdle()
	return out
}

func (w *resourceWatcher) poll(ctx context.Context) {
	for _, uri := range w.prune() {
		sum, err := w.snapshot(ctx, uri)
		if err != nil {
			continue
		}
		w.mu.Lock()
		e := w.uris[uri]
		changed := e != nil && e.sum != sum
		if changed {
			e.sum = sum
		}
		w.mu.Unlock()
		if changed {
			_ = w.server.ResourceUpdated(ctx, &mcp.ResourceUpdatedNotificationParams{URI: uri})
		}
	}
}

func (w *resourceWatcher) run(ctx context.Context) {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.poll(ctx)
		}
	}
}
