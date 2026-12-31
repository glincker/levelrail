package termrec

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const (
	storeTimeout = 10 * time.Second
	// Output is stored in pieces of about flushBytes, or every flushEvery when less arrives.
	flushBytes = 32 << 10
	flushEvery = 500 * time.Millisecond
	// maxSessionChunks bounds the rows a slow, endless trickle of output can add.
	maxSessionChunks = 100_000
)

// ErrRecordingLost ends a session that must be recorded once its recording stops.
var ErrRecordingLost = errors.New("this session must be recorded and the recording stopped, so it was closed")

// Store is what recording and replay persist to; *store.DB satisfies it.
type Store interface {
	CreateTerminalRecording(ctx context.Context, r store.TerminalRecording) error
	AddTerminalRecordingChunk(ctx context.Context, id string, c store.TerminalRecordingChunk) error
	FinishTerminalRecording(ctx context.Context, id, state string, exitCode, masked int, endedAt time.Time) error
	GetTerminalRecording(ctx context.Context, id string) (store.TerminalRecording, error)
	ListAppTerminalRecordings(ctx context.Context, app, incarnation string, limit int) ([]store.TerminalRecording, error)
	ListTerminalRecordingApps(ctx context.Context) ([]string, error)
	ListTerminalRecordings(ctx context.Context, apps []string, limit int) ([]store.TerminalRecording, error)
	ListTerminalRecordingChunks(ctx context.Context, id string, after, limit int) ([]store.TerminalRecordingChunk, error)
	DeleteTerminalRecording(ctx context.Context, id string) error
}

// Limits is the recording policy read when a session starts. MaxSessionBytes counts stored bytes;
// zero means no limit there and for MaxChunks.
type Limits struct {
	Enabled         bool
	Required        bool
	MaxSessionBytes int64
	QueueChunks     int
	MaxChunks       int
}

// Settings supplies the live policy.
type Settings interface {
	Limits(ctx context.Context) Limits
}

// Meta identifies the session being recorded.
type Meta struct {
	AppName     string
	Incarnation string
	ContainerID string
	Actor       string
	// Command is the requested command, empty for the default shell. It is masked before it is stored.
	Command string
}

// Recorder starts recordings and replays them.
type Recorder struct {
	store    Store
	keys     Keys
	settings Settings
	registry *secretmask.Registry
	logger   *slog.Logger
	wg       sync.WaitGroup
}

// New builds a Recorder. A nil registry means the process-wide one.
func New(st Store, keys Keys, settings Settings, registry *secretmask.Registry, logger *slog.Logger) *Recorder {
	if registry == nil {
		registry = secretmask.Default()
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Recorder{store: st, keys: keys, settings: settings, registry: registry, logger: logger}
}

// Limits returns the current policy. Required turns recording on by itself.
func (r *Recorder) Limits(ctx context.Context) Limits {
	l := r.settings.Limits(ctx)
	l.Enabled = l.Enabled || l.Required
	return l
}

// Start creates the recording row and its writer. The caller must End the session.
func (r *Recorder) Start(ctx context.Context, meta Meta) (*Session, error) {
	if r.keys == nil {
		return nil, ErrNoKey
	}
	limits := r.Limits(ctx)
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, fmt.Errorf("termrec: new id: %w", err)
	}
	started := time.Now().UTC()
	row := store.TerminalRecording{
		ID: "rec_" + hex.EncodeToString(raw[:]), AppName: meta.AppName, Incarnation: meta.Incarnation,
		ContainerID: meta.ContainerID, Actor: meta.Actor, StartedAt: started,
		Command: r.registry.Mask(secretmask.RedactText(meta.Command)),
	}
	createCtx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	key, err := r.keys.NewDataKey(func(wrapped []byte) error {
		row.WrappedKey = wrapped
		return r.store.CreateTerminalRecording(createCtx, row)
	})
	if err != nil {
		return nil, fmt.Errorf("termrec: start: %w", err)
	}
	s := &Session{
		rec: r, row: row, key: key, started: started, limits: limits,
		queue: make(chan piece, max(1, limits.QueueChunks)),
	}
	r.wg.Add(1)
	go s.run(context.WithoutCancel(ctx))
	return s, nil
}

// Wait blocks until every ended session is stored or ctx ends. Call it on shutdown.
func (r *Recorder) Wait(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

type piece struct {
	data     []byte
	offsetMS int64
}

// Session is one recording in progress. Output and End never block on the store.
type Session struct {
	rec     *Recorder
	row     store.TerminalRecording
	key     []byte
	started time.Time
	limits  Limits
	queue   chan piece
	// onLost closes the terminal when a required recording stops. Tee sets it before any output.
	onLost func()

	mu        sync.Mutex
	ended     bool
	truncated atomic.Bool
	clean     bool
	exitCode  int
}

// ID is the recording id.
func (s *Session) ID() string { return s.row.ID }

// lost reports whether the session must be recorded but no longer is.
func (s *Session) lost() bool { return s.limits.Required && s.truncated.Load() }

// truncate stops the recording for good.
func (s *Session) truncate() {
	if s.truncated.Swap(true) || !s.limits.Required || s.onLost == nil {
		return
	}
	go s.onLost()
}

// Output queues a copy of terminal output. Once a piece is dropped nothing more is
// accepted, since masking cannot span a gap.
func (s *Session) Output(p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended || s.truncated.Load() || len(p) == 0 {
		return
	}
	item := piece{data: append([]byte(nil), p...), offsetMS: time.Since(s.started).Milliseconds()}
	select {
	case s.queue <- item:
	default:
		s.truncate()
	}
}

// End finishes the recording. clean means the shell exited by itself.
func (s *Session) End(clean bool, exitCode int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	s.ended, s.clean, s.exitCode = true, clean, exitCode
	close(s.queue)
}

func (s *Session) run(base context.Context) {
	defer s.rec.wg.Done()
	m := newMasker(s.rec.registry)
	var (
		seq               int
		total             int64
		last, bufOffsetMS int64
		buf               strings.Builder
		flushDue          <-chan time.Time
		failed            bool
	)
	flush := func() {
		flushDue = nil
		if buf.Len() == 0 || failed {
			return
		}
		n, err := s.store(base, seq, bufOffsetMS, buf.String(), total)
		if err != nil {
			s.rec.logger.Warn("termrec: recording stopped", slog.String("recording", s.row.ID), slog.String("error", err.Error()))
			failed = true
			s.truncate()
			return
		}
		buf.Reset()
		seq++
		total += n
	}
	add := func(text string) {
		if text == "" || failed {
			return
		}
		if buf.Len() == 0 {
			bufOffsetMS, flushDue = last, time.After(flushEvery)
		}
		buf.WriteString(text)
		if buf.Len() >= flushBytes {
			flush()
		}
	}
	for open := true; open; {
		select {
		case item, ok := <-s.queue:
			if !ok {
				open = false
			} else if !failed {
				last = item.offsetMS
				add(m.write(item.data))
			}
		case <-flushDue:
			flush()
		}
	}

	// close(queue) happens after clean and exitCode are set, so reading them here is safe.
	add(m.finish(s.clean && !s.truncated.Load()))
	flush()
	state := store.TerminalRecordingComplete
	switch {
	case s.truncated.Load():
		state = store.TerminalRecordingTruncated
	case !s.clean:
		state = store.TerminalRecordingInterrupted
	}
	ctx, cancel := context.WithTimeout(base, storeTimeout)
	defer cancel()
	if err := s.rec.store.FinishTerminalRecording(ctx, s.row.ID, state, s.exitCode, m.masked, time.Now()); err != nil {
		s.rec.logger.Warn("termrec: finish failed", slog.String("recording", s.row.ID), slog.String("error", err.Error()))
	}
}

// store seals and saves one chunk unless it would pass a limit, and returns its stored size.
func (s *Session) store(base context.Context, seq int, offsetMS int64, text string, total int64) (int64, error) {
	if s.limits.MaxChunks > 0 && seq >= s.limits.MaxChunks {
		return 0, errors.New("chunk limit reached")
	}
	sealed, err := seal(s.key, s.row.ID, seq, text)
	if err != nil {
		return 0, err
	}
	n := int64(len(sealed))
	if s.limits.MaxSessionBytes > 0 && total+n > s.limits.MaxSessionBytes {
		return 0, errors.New("size limit reached")
	}
	ctx, cancel := context.WithTimeout(base, storeTimeout)
	defer cancel()
	return n, s.rec.store.AddTerminalRecordingChunk(ctx, s.row.ID, store.TerminalRecordingChunk{Seq: seq, OffsetMS: offsetMS, Sealed: sealed})
}

// Tee records what is read from sess. Writes are not recorded themselves, but input the shell
// echoes back is output like any other. When a required recording stops, sess is closed.
func Tee(sess docker.ExecSession, rec *Session) docker.ExecSession {
	t := &teeSession{ExecSession: sess, rec: rec}
	t.closeShell = sync.OnceValue(sess.Close)
	rec.onLost = func() { _ = t.closeShell() }
	return t
}

type teeSession struct {
	docker.ExecSession
	rec        *Session
	closeShell func() error

	mu    sync.Mutex
	clean bool
	code  int
}

func (t *teeSession) Read(p []byte) (int, error) {
	n, err := t.ExecSession.Read(p)
	if n > 0 {
		t.rec.Output(p[:n])
	}
	if t.rec.lost() {
		return 0, ErrRecordingLost
	}
	if err != nil {
		var exit *docker.ExecExitError
		t.mu.Lock()
		switch {
		case errors.Is(err, io.EOF):
			t.clean = true
		case errors.As(err, &exit):
			t.clean, t.code = true, exit.ExitCode
		}
		t.mu.Unlock()
	}
	return n, err
}

func (t *teeSession) Write(p []byte) (int, error) {
	if t.rec.lost() {
		return 0, ErrRecordingLost
	}
	return t.ExecSession.Write(p)
}

func (t *teeSession) Close() error {
	t.mu.Lock()
	clean, code := t.clean, t.code
	t.mu.Unlock()
	t.rec.End(clean, code)
	return t.closeShell()
}

// Chunk is one decrypted piece of a replay.
type Chunk struct {
	Seq      int
	OffsetMS int64
	Data     string
}

// Page is a slice of a replay. Damaged means a chunk is missing or does not decrypt.
type Page struct {
	Chunks  []Chunk
	Next    int
	More    bool
	Damaged bool
}

// Replay opens up to limit chunks of rec after seq `after` (-1 for the start).
func (r *Recorder) Replay(ctx context.Context, rec store.TerminalRecording, after, limit int) (Page, error) {
	if r.keys == nil {
		return Page{}, ErrNoKey
	}
	key, err := r.keys.OpenDataKey(rec.WrappedKey)
	if err != nil {
		return Page{}, fmt.Errorf("termrec: open recording key: %w", err)
	}
	rows, err := r.store.ListTerminalRecordingChunks(ctx, rec.ID, after, limit+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Chunks: []Chunk{}, Next: after}
	if len(rows) > limit {
		rows, page.More = rows[:limit], true
	}
	for _, row := range rows {
		if row.Seq != page.Next+1 {
			page.Damaged = true
		}
		page.Next = row.Seq
		data, err := open(key, rec.ID, row.Seq, row.Sealed)
		if err != nil {
			page.Damaged = true
			continue
		}
		page.Chunks = append(page.Chunks, Chunk{Seq: row.Seq, OffsetMS: row.OffsetMS, Data: data})
	}
	// rec was read before its chunks, so fewer chunks than it counted means the end is gone.
	if !page.More && page.Next < rec.ChunkCount-1 {
		page.Damaged = true
	}
	return page, nil
}

// Store returns the recordings store, for listing and deleting.
func (r *Recorder) Store() Store { return r.store }
