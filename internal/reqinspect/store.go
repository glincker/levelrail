// Package reqinspect holds the opt-in, memory-only record of requests hitting an app.
// Nothing here is written to disk or logged: records carry unmasked secrets so they can be replayed.
package reqinspect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/accesslog"
)

// Limits bounds captures and replays; every value is a runtime setting.
type Limits struct {
	DefaultDuration time.Duration
	MaxDuration     time.Duration
	MaxRequests     int
	MaxBodyBytes    int64
	MaxTotalBytes   int64
	ReplayTimeout   time.Duration
	ReplayMaxBytes  int64
	Retention       time.Duration
	// ReplayCredentials resends the visitor's Authorization and Cookie headers.
	ReplayCredentials bool
}

// DefaultLimits matches the defaults of the request_inspector runtime settings.
func DefaultLimits() Limits {
	// ref: 84a0214c48ef
	return Limits{
		DefaultDuration: 15 * time.Minute, MaxDuration: time.Hour, MaxRequests: 100,
		MaxBodyBytes: 64 << 10, MaxTotalBytes: 32 << 20, ReplayTimeout: 30 * time.Second, ReplayMaxBytes: 64 << 10,
		Retention: 15 * time.Minute,
	}
}

var liveLimits atomic.Pointer[func(context.Context) Limits]

// SetLiveLimits installs the settings-backed source so changes apply without a restart.
func SetLiveLimits(f func(context.Context) Limits) { liveLimits.Store(&f) }

// CurrentLimits returns the live limits, or the defaults before a source is installed.
func CurrentLimits(ctx context.Context) Limits {
	if f := liveLimits.Load(); f != nil {
		return (*f)(ctx)
	}
	return DefaultLimits()
}

var (
	// ErrNotFound means the capture holds no request with that id.
	ErrNotFound = errors.New("no captured request with that id")
	// ErrGone means the app was deleted while the capture was being started.
	ErrGone = errors.New("the app was deleted, nothing is captured")
	// ErrDuration means the requested capture time is outside the allowed range.
	ErrDuration = errors.New("capture duration out of range")
)

// recordOverhead approximates the fixed memory of one record for the byte cap.
const recordOverhead = 256

// Record is one captured request with its original values.
type Record struct {
	ID        string
	At        time.Time
	Method    string
	Host      string
	Path      string
	RawPath   string
	RawQuery  string
	Header    http.Header
	Body      []byte
	BodyBytes int64
	Truncated bool
	Upgrade   bool
	TLS       bool
	Replayed  bool
	Status    int
	Duration  time.Duration
	// Rejected means the ingress answered itself and the app never saw the request.
	Rejected bool

	routeKey string
	local    string
	size     int64
	seq      uint64
}

type session struct {
	started time.Time
	expires time.Time
	records []*Record
	bytes   int64
	dropped int64
}

// Status describes one app's capture.
type Status struct {
	Active    bool      `json:"active"`
	StartedAt time.Time `json:"started_at,omitzero"`
	ExpiresAt time.Time `json:"expires_at,omitzero"`
	Requests  int       `json:"requests"`
	Bytes     int64     `json:"bytes"`
	Dropped   int64     `json:"dropped"`
}

// Store keeps a bounded ring per app under one global byte cap.
type Store struct {
	mu       sync.Mutex
	sessions map[string]*session
	total    int64
	seq      uint64
	replays  map[string]string

	// inflight is the memory reserved by requests not yet stored; it shares the cap with total.
	inflight int64
	gens     map[string]uint64
	sweeper  *time.Timer

	// armedUntil, armed and replaying let the request path skip the lock.
	armedUntil atomic.Int64
	armed      atomic.Pointer[map[string]int64]
	replaying  atomic.Int32

	limits func(context.Context) Limits
	now    func() time.Time
}

// NewStore returns an empty store reading limits and time from the given sources.
func NewStore(limits func(context.Context) Limits, now func() time.Time) *Store {
	if limits == nil {
		limits = CurrentLimits
	}
	if now == nil {
		now = time.Now
	}
	return &Store{sessions: map[string]*session{}, replays: map[string]string{}, gens: map[string]uint64{}, limits: limits, now: now}
}

var defaultStore = NewStore(nil, nil)

// Default is the process-wide store shared by the ingress handler and the API.
func Default() *Store { return defaultStore }

// Armed is the lock-free check for whether any capture is still running at now.
func (s *Store) Armed(now time.Time) bool { return now.UnixNano() < s.armedUntil.Load() }

// Start opens or extends the capture for app; zero duration means the default.
func (s *Store) Start(ctx context.Context, app string, d time.Duration) (Status, error) {
	return s.StartIfCurrent(ctx, app, d, s.Generation(app))
}

// Generation changes every time app is deleted. Read it before checking that the app exists.
func (s *Store) Generation(app string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gens[app]
}

// Forget discards the capture of a deleted app, so a new app of that name starts empty.
func (s *Store) Forget(app string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gens[app]++
	s.stopLocked(app)
}

// StartIfCurrent is Start, refused when app was deleted since gen was read.
func (s *Store) StartIfCurrent(ctx context.Context, app string, d time.Duration, gen uint64) (Status, error) {
	lim := s.limits(ctx)
	if d == 0 {
		d = min(lim.DefaultDuration, lim.MaxDuration)
	}
	if d < time.Second || d > lim.MaxDuration {
		return Status{}, fmt.Errorf("%w: use between 1s and %s", ErrDuration, lim.MaxDuration)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gens[app] != gen {
		return Status{}, ErrGone
	}
	s.sweepLocked(lim)
	now := s.now()
	ses := s.sessions[app]
	if ses == nil {
		ses = &session{}
		s.sessions[app] = ses
	}
	if !now.Before(ses.expires) {
		ses.started = now
	}
	ses.expires = now.Add(d)
	s.rearmLocked()
	s.scheduleLocked(lim)
	return s.statusLocked(app), nil
}

// Stop ends the capture and discards everything it holds. It reports whether there was one.
func (s *Store) Stop(app string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopLocked(app)
}

func (s *Store) stopLocked(app string) bool {
	ses, ok := s.sessions[app]
	if !ok {
		return false
	}
	s.total -= ses.bytes
	delete(s.sessions, app)
	s.rearmLocked()
	return true
}

func (s *Store) rearmLocked() {
	var latest int64
	armed := make(map[string]int64, len(s.sessions))
	for app, ses := range s.sessions {
		armed[app] = ses.expires.UnixNano()
		latest = max(latest, armed[app])
	}
	s.armed.Store(&armed)
	s.armedUntil.Store(latest)
}

// Sweep drops the captures that ended more than the retention time ago.
func (s *Store) Sweep(ctx context.Context) {
	lim := s.limits(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(lim)
	s.scheduleLocked(lim)
}

func (s *Store) sweepLocked(lim Limits) {
	now := s.now()
	for app, ses := range s.sessions {
		if !now.Before(ses.expires.Add(lim.Retention)) {
			s.stopLocked(app)
		}
	}
}

// scheduleLocked arms one timer so records are freed even if nobody reads them.
func (s *Store) scheduleLocked(lim Limits) {
	if s.sweeper != nil {
		s.sweeper.Stop()
		s.sweeper = nil
	}
	var next time.Time
	for _, ses := range s.sessions {
		if due := ses.expires.Add(lim.Retention); next.IsZero() || due.Before(next) {
			next = due
		}
	}
	if next.IsZero() {
		return
	}
	s.sweeper = time.AfterFunc(max(next.Sub(s.now()), time.Second), func() { s.Sweep(context.Background()) })
}

// Status reports the capture for app.
func (s *Store) Status(ctx context.Context, app string) Status {
	lim := s.limits(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(lim)
	s.trimLocked(lim)
	return s.statusLocked(app)
}

func (s *Store) statusLocked(app string) Status {
	ses := s.sessions[app]
	if ses == nil {
		return Status{}
	}
	return Status{
		Active: s.now().Before(ses.expires), StartedAt: ses.started, ExpiresAt: ses.expires,
		Requests: len(ses.records), Bytes: ses.bytes, Dropped: ses.dropped,
	}
}

// Records returns app's captured requests, newest first.
func (s *Store) Records(ctx context.Context, app string) []*Record {
	lim := s.limits(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(lim)
	s.trimLocked(lim)
	ses := s.sessions[app]
	if ses == nil {
		return nil
	}
	out := slices.Clone(ses.records)
	slices.Reverse(out)
	return out
}

// Get returns one captured request of app.
func (s *Store) Get(ctx context.Context, app, id string) (*Record, error) {
	lim := s.limits(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(lim)
	if ses := s.sessions[app]; ses != nil {
		for _, r := range ses.records {
			if r.ID == id {
				return r, nil
			}
		}
	}
	return nil, ErrNotFound
}

// trimLocked applies the current caps, dropping the oldest records first.
func (s *Store) trimLocked(lim Limits) {
	for _, ses := range s.sessions {
		for len(ses.records) > max(lim.MaxRequests, 0) {
			s.dropOldestLocked(ses)
		}
	}
	s.makeRoomLocked(0, lim.MaxTotalBytes)
}

// makeRoomLocked evicts until extra more bytes fit, or nothing stored is left.
func (s *Store) makeRoomLocked(extra, limit int64) {
	for s.total+s.inflight+extra > limit {
		if !s.evictLocked() {
			return
		}
	}
}

// evictLocked drops the oldest record of any app, reporting false when none is left.
func (s *Store) evictLocked() bool {
	var oldest *session
	for _, ses := range s.sessions {
		if len(ses.records) > 0 && (oldest == nil || ses.records[0].seq < oldest.records[0].seq) {
			oldest = ses
		}
	}
	if oldest == nil {
		return false
	}
	s.dropOldestLocked(oldest)
	return true
}

// reserve takes n bytes of the cap for a request in flight, evicting stored records for it.
func (s *Store) reserve(n, limit int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inflight+n > limit {
		return false
	}
	s.makeRoomLocked(n, limit)
	s.inflight += n
	return true
}

func (s *Store) dropOldestLocked(ses *session) {
	r := ses.records[0]
	ses.records = slices.Delete(ses.records, 0, 1)
	ses.bytes -= r.size
	s.total -= r.size
	ses.dropped++
}

// Capture is one request being recorded. All methods accept a nil receiver.
type Capture struct {
	store   *Store
	app     string
	session *session
	record  *Record
	body    *teeBody
	lim     Limits
	base    int64
	done    bool
}

// Begin snapshots r when app has a running capture and returns nil otherwise.
// It never reads the body: bytes are copied as the upstream consumes them.
func (s *Store) Begin(app, routeKey string, r *http.Request, at time.Time) *Capture {
	// Apps with no running capture never touch the lock.
	if armed := s.armed.Load(); app == "" || armed == nil || at.UnixNano() >= (*armed)[app] {
		return nil
	}
	s.mu.Lock()
	ses := s.sessions[app]
	live := ses != nil && at.Before(ses.expires)
	s.mu.Unlock()
	if !live {
		return nil
	}
	c := &Capture{store: s, app: app, session: ses, lim: s.limits(r.Context())}
	rec := &Record{
		At: at, Method: r.Method, Host: r.Host, Path: accesslog.RedactSecretPath(r.URL.Path), RawPath: accesslog.RedactSecretPath(r.URL.RawPath), RawQuery: r.URL.RawQuery,
		Header: r.Header.Clone(), TLS: r.TLS != nil, routeKey: routeKey, Upgrade: isUpgrade(r),
		Replayed: r.Header.Get(ReplayHeader) != "",
	}
	if a, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		rec.local = a.String()
	}
	rec.Header.Del(ReplayHeader)
	c.record = rec
	rec.BodyBytes = max(r.ContentLength, 0)
	c.base = rec.headSize()
	if !s.reserve(c.base, c.lim.MaxTotalBytes) {
		s.mu.Lock()
		ses.dropped++
		s.mu.Unlock()
		return nil
	}
	if !rec.Upgrade && r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0 {
		c.body = &teeBody{ReadCloser: r.Body, store: s, limit: c.lim.MaxBodyBytes, total: c.lim.MaxTotalBytes, declared: r.ContentLength}
		r.Body = c.body
	}
	return c
}

// headSize is the memory of everything but the body.
func (r *Record) headSize() int64 {
	size := recordOverhead + int64(len(r.Host)+len(r.Path)+len(r.RawPath)+len(r.RawQuery))
	for k, vs := range r.Header {
		for _, v := range vs {
			size += int64(len(k) + len(v))
		}
	}
	return size
}

func isUpgrade(r *http.Request) bool {
	if r.Method == http.MethodConnect {
		return true
	}
	return r.Header.Get("Upgrade") != "" && strings.Contains(strings.ToLower(strings.Join(r.Header.Values("Connection"), ",")), "upgrade")
}

// MarkRejected records that the request never reached the app.
func (c *Capture) MarkRejected() {
	if c != nil && !c.done {
		c.record.Rejected = true
	}
}

// Finish stores the record with the response outcome, unless the capture was stopped meanwhile.
func (c *Capture) Finish(status int, d time.Duration) {
	if c == nil || c.done {
		return
	}
	rec := c.record
	rec.Status, rec.Duration = status, d
	if c.body != nil {
		var seen int64
		rec.Body, seen, rec.Truncated = c.body.seal()
		rec.BodyBytes = max(rec.BodyBytes, seen)
	}
	rec.size = c.base + int64(len(rec.Body))

	s := c.store
	s.mu.Lock()
	defer s.mu.Unlock()
	// Released and stored under one lock so the budget cannot be taken in between.
	c.releaseLocked()
	if s.sessions[c.app] != c.session {
		return
	}
	if rec.size+s.inflight > c.lim.MaxTotalBytes {
		c.session.dropped++
		return
	}
	s.seq++
	rec.seq, rec.ID = s.seq, strconv.FormatUint(s.seq, 10)
	c.session.records = append(c.session.records, rec)
	c.session.bytes += rec.size
	s.total += rec.size
	s.trimLocked(c.lim)
}

// Release returns the in-flight budget; safe to defer for a handler that panics.
func (c *Capture) Release() {
	if c == nil || c.done {
		return
	}
	if c.body != nil {
		c.body.seal()
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	c.releaseLocked()
}

// releaseLocked needs the body sealed first: Read takes the store lock under its own.
func (c *Capture) releaseLocked() {
	c.done = true
	c.store.inflight -= c.base
	if c.body != nil {
		c.store.inflight -= int64(len(c.body.buf))
	}
}

// teeBody copies what the upstream reads. The proxy may read from another goroutine.
type teeBody struct {
	io.ReadCloser
	store    *Store
	limit    int64
	total    int64
	declared int64

	mu     sync.Mutex
	buf    []byte
	seen   int64
	eof    bool
	cut    bool
	sealed bool
}

func (t *teeBody) Read(p []byte) (int, error) {
	n, err := t.ReadCloser.Read(p)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sealed {
		return n, err
	}
	t.seen += int64(n)
	if keep := min(int64(n), t.limit-int64(len(t.buf))); keep > 0 && !t.cut {
		if !t.store.reserve(keep, t.total) {
			t.cut = true
		} else {
			t.buf = append(t.buf, p[:keep]...)
		}
	}
	if errors.Is(err, io.EOF) {
		t.eof = true
	}
	return n, err //nolint:wrapcheck // io.EOF must reach the reader unchanged
}

func (t *teeBody) seal() (body []byte, seen int64, truncated bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sealed = true
	complete := t.eof || (t.declared >= 0 && t.seen >= t.declared)
	return t.buf, t.seen, !complete || t.seen > int64(len(t.buf))
}
