// Package webhookrelay holds webhooks received on an unguessable URL until the owner's
// machine fetches them. Everything is in memory and nothing here logs.
package webhookrelay

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"math"
	"net/http"
	"slices"
	"sync"
	"time"
)

var (
	// ErrNotFound covers unknown, closed, expired and foreign hooks alike.
	ErrNotFound = errors.New("no such webhook URL")
	// ErrTooLarge means the body or headers are over the limit.
	ErrTooLarge = errors.New("the webhook request is over the size limit")
	// ErrBusy means too many requests are being received at once.
	ErrBusy = errors.New("too many webhook requests at once, try again")
	// ErrFull means the relay holds as much as it is allowed to.
	ErrFull = errors.New("the webhook relay is full")
	// ErrTooManyHooks means no more URLs can be opened.
	ErrTooManyHooks = errors.New("too many webhook URLs are open, close one first")
	// ErrBody means the body could not be read whole.
	ErrBody = errors.New("the webhook request body could not be read")
)

// StatusCode maps an error of this package to the HTTP status a route answers with.
func StatusCode(err error) int {
	// ref: 2d369c73362f
	switch {
	case err == nil:
		return http.StatusAccepted
	case errors.Is(err, ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, ErrTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, ErrBusy), errors.Is(err, ErrTooManyHooks):
		return http.StatusTooManyRequests
	case errors.Is(err, ErrFull):
		return http.StatusServiceUnavailable
	case errors.Is(err, ErrBody):
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// Hook describes one open URL. The token is returned once by Open and never kept.
type Hook struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Entry is one captured request, already stripped of credential headers.
type Entry struct {
	Seq        uint64      `json:"seq"`
	ReceivedAt time.Time   `json:"received_at"`
	Method     string      `json:"method"`
	Path       string      `json:"path"` // escaped, relative to the hook URL
	Query      string      `json:"query,omitempty"`
	Header     http.Header `json:"header"`
	Body       []byte      `json:"body,omitempty"`
	// Withheld names the headers and query parameters that were not stored.
	Withheld []string `json:"withheld,omitempty"`
}

func (e *Entry) clone() Entry {
	c := *e
	c.Header = e.Header.Clone()
	c.Body = slices.Clone(e.Body)
	c.Withheld = slices.Clone(e.Withheld)
	return c
}

type held struct {
	Entry
	size int64
}

type hook struct {
	Hook
	owner   string
	key     [sha256.Size]byte
	seq     uint64
	entries []*held
	changed chan struct{} // closed and replaced on every new entry, closed on removal
}

// Relay is the bounded in-memory buffer. It is safe for concurrent use.
type Relay struct {
	limits Limits
	now    func() time.Time
	slots  chan struct{}

	mu    sync.Mutex
	byKey map[[sha256.Size]byte]*hook
	byID  map[string]*hook
	total int64
}

// New returns an empty relay. Start from DefaultLimits or LimitsFromEnv.
func New(limits Limits) *Relay {
	return &Relay{
		limits: limits,
		now:    time.Now,
		slots:  make(chan struct{}, max(limits.MaxConcurrent, 1)),
		byKey:  map[[sha256.Size]byte]*hook{},
		byID:   map[string]*hook{},
	}
}

// Open creates a URL for owner and returns its secret token. A ttl that is zero or
// over the limit gets the limit.
func (r *Relay) Open(owner string, ttl time.Duration) (Hook, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	owned := 0
	for _, h := range r.byID {
		if h.owner == owner {
			owned++
		}
	}
	if len(r.byID) >= r.limits.MaxHooks || owned >= r.limits.MaxOwnerHooks {
		return Hook{}, "", ErrTooManyHooks
	}
	if ttl <= 0 || ttl > r.limits.HookTTL {
		ttl = r.limits.HookTTL
	}
	token, now := rand.Text(), r.now()
	h := &hook{
		Hook:    Hook{ID: rand.Text(), CreatedAt: now, ExpiresAt: now.Add(ttl)},
		owner:   owner,
		key:     sha256.Sum256([]byte(token)),
		changed: make(chan struct{}),
	}
	r.byID[h.ID], r.byKey[h.key] = h, h
	return h.Hook, token, nil
}

// Close removes owner's URL and everything held for it.
func (r *Relay) Close(owner, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, err := r.ownedLocked(owner, id)
	if err != nil {
		return err
	}
	r.removeLocked(h)
	return nil
}

// Accept captures one public request. path is the escaped remainder after the token.
// The caller sets a read deadline so a slow sender cannot hold an intake slot.
func (r *Relay) Accept(token, path string, req *http.Request) (uint64, error) {
	key := sha256.Sum256([]byte(token))
	if !r.known(key) {
		return 0, ErrNotFound
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	default:
		return 0, ErrBusy
	}
	e, size, err := r.capture(path, req)
	if err != nil {
		return 0, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	h, ok := r.byKey[key]
	if !ok {
		return 0, ErrNotFound
	}
	var freed int64
	drop := max(len(h.entries)-r.limits.MaxEntries+1, 0)
	for _, old := range h.entries[:drop] {
		freed += old.size
	}
	if r.total-freed+size > r.limits.MaxTotalBytes {
		return 0, ErrFull
	}
	h.entries = slices.Delete(h.entries, 0, drop)
	h.seq++
	e.Seq, e.ReceivedAt = h.seq, r.now()
	h.entries = append(h.entries, &held{Entry: e, size: size})
	r.total += size - freed
	close(h.changed)
	h.changed = make(chan struct{})
	return e.Seq, nil
}

func (r *Relay) capture(path string, req *http.Request) (Entry, int64, error) {
	e := Entry{Method: req.Method, Path: path}
	var queryWithheld, headerWithheld []string
	e.Query, queryWithheld = safeQuery(req.URL.RawQuery)
	meta := int64(len(e.Method) + len(path) + len(req.URL.RawQuery))
	for name, values := range req.Header {
		for _, v := range values {
			meta += int64(len(name) + len(v))
		}
	}
	if meta > r.limits.MaxHeaderBytes || req.ContentLength > r.limits.MaxBodyBytes {
		return Entry{}, 0, ErrTooLarge
	}
	if req.Body != nil {
		// One byte past the limit tells a full body from a cut one.
		body, err := io.ReadAll(io.LimitReader(req.Body, min(r.limits.MaxBodyBytes, math.MaxInt64-1)+1))
		if err != nil {
			return Entry{}, 0, ErrBody
		}
		if int64(len(body)) > r.limits.MaxBodyBytes {
			return Entry{}, 0, ErrTooLarge
		}
		e.Body = body
	}
	e.Header, headerWithheld = safeHeader(req.Header)
	e.Withheld = append(headerWithheld, queryWithheld...)
	return e, meta + int64(len(e.Body)), nil
}

// Next returns owner's requests newer than after, waiting up to wait for one to arrive.
// With wait zero it only lists. An empty result is not an error.
func (r *Relay) Next(ctx context.Context, owner, id string, after uint64, wait time.Duration) ([]Entry, error) {
	var timeout <-chan time.Time
	if wait = min(wait, r.limits.MaxPollWait); wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		timeout = t.C
	}
	for {
		out, changed, err := r.since(owner, id, after)
		if err != nil || len(out) > 0 || timeout == nil {
			return out, err
		}
		select {
		case <-changed:
		case <-timeout:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// Sweep drops expired URLs and old requests; run it on a timer so idle data does not linger.
func (r *Relay) Sweep() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
}

func (r *Relay) since(owner, id string, after uint64) ([]Entry, <-chan struct{}, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	h, err := r.ownedLocked(owner, id)
	if err != nil {
		return nil, nil, err
	}
	var out []Entry
	for _, e := range h.entries {
		if e.Seq > after {
			out = append(out, e.clone())
		}
	}
	return out, h.changed, nil
}

func (r *Relay) known(key [sha256.Size]byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.byKey[key]
	return ok && r.now().Before(h.ExpiresAt)
}

func (r *Relay) ownedLocked(owner, id string) (*hook, error) {
	h, ok := r.byID[id]
	if !ok || h.owner != owner || !r.now().Before(h.ExpiresAt) {
		return nil, ErrNotFound
	}
	return h, nil
}

func (r *Relay) sweepLocked() {
	now := r.now()
	for _, h := range r.byID {
		if !now.Before(h.ExpiresAt) {
			r.removeLocked(h)
			continue
		}
		old := 0
		for old < len(h.entries) && now.Sub(h.entries[old].ReceivedAt) >= r.limits.Retention {
			r.total -= h.entries[old].size
			old++
		}
		h.entries = slices.Delete(h.entries, 0, old)
	}
}

func (r *Relay) removeLocked(h *hook) {
	for _, e := range h.entries {
		r.total -= e.size
	}
	delete(r.byID, h.ID)
	delete(r.byKey, h.key)
	close(h.changed)
}
