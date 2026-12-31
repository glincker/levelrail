package termrec_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/termrec"
)

type testKeys struct{}

func (testKeys) NewDataKey(save func([]byte) error) ([]byte, error) {
	return bytes.Repeat([]byte{7}, 32), save([]byte("wrapped"))
}

func (testKeys) OpenDataKey([]byte) ([]byte, error) { return bytes.Repeat([]byte{7}, 32), nil }

type testSettings termrec.Limits

func (s testSettings) Limits(context.Context) termrec.Limits { return termrec.Limits(s) }

var usualLimits = termrec.Limits{Enabled: true, MaxSessionBytes: 1 << 20, QueueChunks: 16}

type memStore struct {
	termrec.Store
	hold chan struct{}

	mu     sync.Mutex
	row    store.TerminalRecording
	chunks []store.TerminalRecordingChunk
	state  string
}

func (m *memStore) CreateTerminalRecording(_ context.Context, r store.TerminalRecording) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.row = r
	return nil
}

func (m *memStore) AddTerminalRecordingChunk(_ context.Context, _ string, c store.TerminalRecordingChunk) error {
	if m.hold != nil {
		<-m.hold
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.chunks = append(m.chunks, c)
	m.row.ChunkCount++
	return nil
}

func (m *memStore) FinishTerminalRecording(_ context.Context, _, state string, _, _ int, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = state
	return nil
}

func (m *memStore) ListTerminalRecordingChunks(_ context.Context, _ string, after, limit int) ([]store.TerminalRecordingChunk, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []store.TerminalRecordingChunk
	for _, c := range m.chunks {
		if c.Seq > after && len(out) < limit {
			out = append(out, c)
		}
	}
	return out, nil
}

type scriptedSession struct {
	docker.ExecSession
	out [][]byte
}

func (s *scriptedSession) Read(p []byte) (int, error) {
	if len(s.out) == 0 {
		return 0, io.EOF
	}
	n := copy(p, s.out[0])
	// What did not fit stays for the next read, as a real stream would.
	if s.out[0] = s.out[0][n:]; len(s.out[0]) == 0 {
		s.out = s.out[1:]
	}
	return n, nil
}

func (s *scriptedSession) Write(p []byte) (int, error) { return len(p), nil }
func (s *scriptedSession) Close() error                { return nil }

func start(t *testing.T, st *memStore, reg *secretmask.Registry, limits termrec.Limits) (*termrec.Recorder, *termrec.Session) {
	t.Helper()
	rec := termrec.New(st, testKeys{}, testSettings(limits), reg, nil)
	s, err := rec.Start(context.Background(), termrec.Meta{AppName: "web"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	return rec, s
}

func wait(t *testing.T, rec *termrec.Recorder) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rec.Wait(ctx)
}

func TestRecordingNeverStoresSecretsOrKeystrokes(t *testing.T) {
	const secret = "hunter2-supersecret-value"
	reg := secretmask.New()
	reg.Add(secret)
	st := &memStore{}
	rec, s := start(t, st, reg, usualLimits)
	sess := termrec.Tee(&scriptedSession{out: [][]byte{
		[]byte("split: hunter2-super"),
		[]byte("secret-value\r\n"),
		[]byte("ansi: hunter2-\x1b[31msupersecret\x1b[0m-value\r\n"),
		bytes.Repeat([]byte("fill up a chunk\r\n"), 1200),
		bytes.Repeat([]byte("fill up a chunk\r\n"), 1200),
		[]byte("done\r\n"),
	}}, s)

	if _, err := sess.Write([]byte("typed-password\r")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if _, err := io.Copy(io.Discard, sess); err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := sess.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	wait(t, rec)

	page, err := rec.Replay(context.Background(), st.row, -1, 100)
	if err != nil || page.Damaged {
		t.Fatalf("Replay() = %+v, %v", page, err)
	}
	var all strings.Builder
	for _, c := range page.Chunks {
		all.WriteString(c.Data)
	}
	plain := regexp.MustCompile("\x1b\\[[0-9;]*m").ReplaceAllString(all.String(), "")
	for _, leaked := range []string{secret, "typed-password"} {
		if strings.Contains(plain, leaked) {
			t.Errorf("replay contains %q: %q", leaked, plain)
		}
	}
	if !strings.Contains(plain, "done") {
		t.Errorf("replay lost ordinary output: %q", plain)
	}
	for _, c := range st.chunks {
		if bytes.Contains(c.Sealed, []byte("done")) {
			t.Error("chunk is stored in plaintext")
		}
	}

	if len(st.chunks) < 2 {
		t.Fatalf("want at least 2 chunks, got %d", len(st.chunks))
	}
	st.chunks = slices.Clone(st.chunks)
	st.chunks[0].Sealed, st.chunks[1].Sealed = st.chunks[1].Sealed, st.chunks[0].Sealed
	swapped, err := rec.Replay(context.Background(), st.row, -1, 100)
	if err != nil || !swapped.Damaged {
		t.Errorf("swapped chunks: damaged = %v, err = %v", swapped.Damaged, err)
	}
}

// fullChunk is enough output to be stored at once.
var fullChunk = append(bytes.Repeat([]byte("x "), 20<<10), '\n')

func TestSlowStoreTruncatesWithoutBlocking(t *testing.T) {
	st := &memStore{hold: make(chan struct{})}
	rec, s := start(t, st, secretmask.New(), termrec.Limits{Enabled: true, QueueChunks: 1})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 5 {
			s.Output(fullChunk)
		}
		s.End(true, 0)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Output blocked on a slow store")
	}
	close(st.hold)
	wait(t, rec)
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.state != store.TerminalRecordingTruncated {
		t.Errorf("state = %q, want truncated", st.state)
	}
}

// record stores each piece as one read of output and returns the replayed text.
func record(t *testing.T, st *memStore, limits termrec.Limits, pieces ...string) string {
	t.Helper()
	rec, s := start(t, st, secretmask.New(), limits)
	for _, p := range pieces {
		s.Output([]byte(p))
	}
	s.End(true, 0)
	wait(t, rec)
	page, err := rec.Replay(context.Background(), st.row, -1, 1000)
	if err != nil || page.Damaged {
		t.Fatalf("Replay() = %+v, %v", page, err)
	}
	var all strings.Builder
	for _, c := range page.Chunks {
		all.WriteString(c.Data)
	}
	return all.String()
}

func TestPrivateKeyIsMaskedAcrossLinesAndReads(t *testing.T) {
	const begin, end = "-----BEGIN PRIVATE " + "KEY-----", "-----END PRIVATE " + "KEY-----"
	const body = "bm90LWEtcmVhbC1rZXktanVzdC10ZXN0LWZpbGxlci10ZXh0LWhlcmUtMDEyMzQ1"
	got := record(t, &memStore{}, usualLimits,
		"$ cat key\r\n"+begin+"\r\n"+body+"\r\n",
		body[:20], body[20:]+"\r\nc2hvcnQ=\r\n",
		end+"\r\nafter the key\r\n",
		begin+"\r\nplain words end a lone header\r\n",
	)
	for _, leaked := range []string{body[:20], body[20:], "c2hvcnQ="} {
		if strings.Contains(got, leaked) {
			t.Errorf("replay contains key data %q: %q", leaked, got)
		}
	}
	for _, kept := range []string{"$ cat key", "after the key", "plain words end a lone header"} {
		if !strings.Contains(got, kept) {
			t.Errorf("replay lost %q: %q", kept, got)
		}
	}
}

func TestSmallLinesShareChunks(t *testing.T) {
	st := &memStore{}
	pieces := slices.Repeat([]string{"y\n"}, 2000)
	limits := usualLimits
	limits.QueueChunks = len(pieces)
	if got := record(t, st, limits, pieces...); got != strings.Join(pieces, "") {
		t.Errorf("replay has %d bytes, want %d", len(got), 2*len(pieces))
	}
	if len(st.chunks) > len(pieces)/20 {
		t.Errorf("%d lines used %d chunks", len(pieces), len(st.chunks))
	}
}

func TestSessionLimitsCountStoredChunksAndBytes(t *testing.T) {
	for name, tc := range map[string]struct {
		limits termrec.Limits
		want   int
	}{
		"chunks": {termrec.Limits{Enabled: true, QueueChunks: 16, MaxChunks: 2}, 2},
		// The plaintext fits exactly, the sealed form does not.
		"sealed bytes": {termrec.Limits{Enabled: true, QueueChunks: 16, MaxSessionBytes: int64(len(fullChunk))}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			st := &memStore{}
			record(t, st, tc.limits, slices.Repeat([]string{string(fullChunk)}, 4)...)
			if len(st.chunks) != tc.want || st.state != store.TerminalRecordingTruncated {
				t.Errorf("chunks = %d, state = %q, want %d and truncated", len(st.chunks), st.state, tc.want)
			}
		})
	}
}

// openShell prints one full chunk and then sits idle until it is closed.
type openShell struct {
	docker.ExecSession
	printed bool
	closed  chan struct{}
}

func (s *openShell) Read(p []byte) (int, error) {
	if !s.printed {
		s.printed = true
		return copy(p, fullChunk), nil
	}
	<-s.closed
	return 0, io.EOF
}

func (s *openShell) Write(p []byte) (int, error) { return len(p), nil }

func (s *openShell) Close() error {
	close(s.closed)
	return nil
}

func TestRequiredRecordingClosesShellWhenItStops(t *testing.T) {
	st := &memStore{}
	// Required alone must also turn recording on.
	rec, s := start(t, st, secretmask.New(), termrec.Limits{Required: true, MaxSessionBytes: 1, QueueChunks: 16})
	if !rec.Limits(context.Background()).Enabled {
		t.Error("required without enabled does not record")
	}
	shell := &openShell{closed: make(chan struct{})}
	sess := termrec.Tee(shell, s)
	if _, err := sess.Read(make([]byte, len(fullChunk))); err != nil && !errors.Is(err, termrec.ErrRecordingLost) {
		t.Fatalf("first Read() error = %v", err)
	}
	select {
	case <-shell.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the shell stayed open after its required recording stopped")
	}
	if _, err := sess.Read(make([]byte, 16)); !errors.Is(err, termrec.ErrRecordingLost) {
		t.Errorf("Read() error = %v, want ErrRecordingLost", err)
	}
	if _, err := sess.Write([]byte("id\r")); !errors.Is(err, termrec.ErrRecordingLost) {
		t.Errorf("Write() error = %v, want ErrRecordingLost", err)
	}
	if err := sess.Close(); err != nil {
		t.Errorf("Close() error = %v", err)
	}
	wait(t, rec)
	if st.state != store.TerminalRecordingTruncated {
		t.Errorf("state = %q, want truncated", st.state)
	}
}

func TestReplayFlagsMissingEnd(t *testing.T) {
	st := &memStore{}
	record(t, st, usualLimits, string(fullChunk), string(fullChunk), "last\n")
	st.chunks = st.chunks[:len(st.chunks)-1]
	rec := termrec.New(st, testKeys{}, testSettings(usualLimits), secretmask.New(), nil)
	page, err := rec.Replay(context.Background(), st.row, -1, 100)
	if err != nil || !page.Damaged {
		t.Errorf("damaged = %v, err = %v, want a missing last chunk to be flagged", page.Damaged, err)
	}
	if page, err = rec.Replay(context.Background(), st.row, -1, 1); err != nil || page.Damaged || !page.More {
		t.Errorf("first page = %+v, %v, want more and not damaged", page, err)
	}
}

func openDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestUnreadablePolicyRequiresRecording(t *testing.T) {
	db := openDB(t)
	set := termrec.ServiceSettings{Svc: runtimesettings.New(db, func(string) (string, bool) { return "", false })}
	if l := set.Limits(context.Background()); l.Enabled || l.Required {
		t.Errorf("default limits = %+v, want recording off", l)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	set.Svc = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	if l := set.Limits(context.Background()); !l.Enabled || !l.Required {
		t.Errorf("limits with unreadable settings = %+v, want recording required", l)
	}
}

func TestInvalidPolicyRequiresRecording(t *testing.T) {
	ctx := context.Background()
	for key, env := range map[string]string{
		runtimesettings.KeyTerminalRecordingEnabled:  "APP_TERMINAL_RECORDING_ENABLED",
		runtimesettings.KeyTerminalRecordingRequired: "APP_TERMINAL_RECORDING_REQUIRED",
	} {
		svc := runtimesettings.New(openDB(t), func(name string) (string, bool) { return "maybe", name == env })
		if v, err := svc.ValueChecked(ctx, key); err == nil {
			t.Errorf("%s = %q, want an error for an invalid value", key, v)
		}
		if l := (termrec.ServiceSettings{Svc: svc}).Limits(ctx); !l.Enabled || !l.Required {
			t.Errorf("limits with invalid %s = %+v, want recording required", key, l)
		}
	}
}

func TestRecordingSurvivesMasterKeyRotation(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	const secret = "command-secret-value"
	reg := secretmask.New()
	reg.Add(secret)
	keys := secrets.NewManager(db, mk)
	rec := termrec.New(db, keys, testSettings(usualLimits), reg, nil)
	s, err := rec.Start(ctx, termrec.Meta{AppName: "web", Command: "login " + secret})
	if err != nil {
		t.Fatal(err)
	}
	s.Output([]byte("kept output\n"))
	s.End(true, 0)
	wait(t, rec)

	next, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keys.RotateMasterKey(ctx, next.String()); err != nil {
		t.Fatal(err)
	}
	row, err := db.GetTerminalRecording(ctx, s.ID())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(row.Command, "login ") || strings.Contains(row.Command, secret) {
		t.Errorf("stored command = %q, want it masked", row.Command)
	}
	page, err := rec.Replay(ctx, row, -1, 10)
	if err != nil || page.Damaged || len(page.Chunks) != 1 || page.Chunks[0].Data != "kept output\n" {
		t.Errorf("replay after rotation = %+v, %v", page, err)
	}
}
