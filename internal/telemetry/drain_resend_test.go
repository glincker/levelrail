package telemetry

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type resendSink struct {
	mu     sync.Mutex
	got    []string
	failAt int
	sends  int
}

func (s *resendSink) Send(_ context.Context, entries []LogEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sends++
	if s.sends == s.failAt {
		return errors.New("returned status 503 https://logs.example.com/?token=sekret")
	}
	for _, e := range entries {
		s.got = append(s.got, e.Message)
	}
	return nil
}

type resendFixture struct {
	resender *DrainResender
	fwd      *DrainForwarder
	sink     *resendSink
	mu       sync.Mutex
	cfg      DrainConfig
	span     LogSpan
	lines    []LogEntry
}

func newResendFixture(t *testing.T, lines int) *resendFixture {
	t.Helper()
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &resendFixture{
		sink: &resendSink{},
		cfg:  DrainConfig{ResourceID: "service:web", Incarnation: "one", Type: DrainSinkHTTP, Target: "https://user:pw@logs.example.com/in?token=sekret", Enabled: true}, //nolint:gosec // G101: a made-up URL the redaction is tested with
	}
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	for i := range lines {
		// Every line shares one time, the case that paging by time alone gets wrong.
		f.lines = append(f.lines, LogEntry{ResourceID: "service:web", ContainerID: "c", Stream: "stdout", Timestamp: at, Message: "line " + string(rune('A'+i%26)) + time.Duration(i).String()})
	}
	if err := db.WriteLogBatch(context.Background(), f.lines); err != nil {
		t.Fatal(err)
	}
	f.span = LogSpan{From: at, To: at}
	f.fwd = NewDrainForwarder(NewLogBroadcaster(), nil, nil, "test")
	f.fwd.buildSink = func(DrainConfig) (DrainSink, error) { return f.sink, nil }
	f.resender = NewDrainResender(context.Background(), f.fwd, db, func(context.Context, string) (DrainConfig, bool, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.cfg, f.cfg.Enabled, nil
	})
	return f
}

func (f *resendFixture) plan(t *testing.T, spans ...LogSpan) string {
	t.Helper()
	ctx := context.Background()
	dest, err := f.resender.Destination(ctx, "web")
	if err != nil || dest.Host != "logs.example.com" || !dest.Web {
		t.Fatalf("destination = %+v %v", dest, err)
	}
	var lines int64
	for _, s := range spans {
		n, _, _, err := f.resender.Count(ctx, "web", s)
		if err != nil {
			t.Fatal(err)
		}
		lines += n
	}
	id := f.resender.PlanID(dest, spans, lines)
	if strings.Contains(id, "sekret") {
		t.Fatalf("plan id = %q", id)
	}
	return id
}

func (f *resendFixture) run(t *testing.T, allowed func(context.Context) error) ResendStatus {
	t.Helper()
	return f.runSpans(t, 1000, allowed, f.span)
}

func (f *resendFixture) runSpans(t *testing.T, maxLines int, allowed func(context.Context) error, spans ...LogSpan) ResendStatus {
	t.Helper()
	if allowed == nil {
		allowed = func(context.Context) error { return nil }
	}
	done := make(chan ResendStatus, 1)
	req := ResendRequest{App: "web", PlanID: f.plan(t, spans...), MaxLines: maxLines, Allowed: allowed, Done: func(s ResendStatus) { done <- s }}
	if _, err := f.resender.Start(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-done:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("resend did not end")
		return ResendStatus{}
	}
}

func TestDrainResend_PagesEqualTimesOnce(t *testing.T) {
	f := newResendFixture(t, 120)
	s := f.run(t, nil)
	if s.State != ResendDone || s.Sent != 120 || s.Total != 120 {
		t.Fatalf("status = %+v", s)
	}
	unique := slices.Clone(f.sink.got)
	slices.Sort(unique)
	if len(slices.Compact(unique)) != 120 || len(f.sink.got) != 120 {
		t.Fatalf("sent %d lines, want 120 distinct", len(f.sink.got))
	}
}

func TestDrainResend_Stops(t *testing.T) {
	t.Run("receiver fails", func(t *testing.T) {
		f := newResendFixture(t, 120)
		f.sink.failAt = 2
		s := f.run(t, nil)
		if s.State != ResendFailed || s.Sent != 50 || s.ResumeSince.IsZero() || strings.Contains(s.Error, "sekret") {
			t.Fatalf("status = %+v", s)
		}
	})
	t.Run("caller lost the right", func(t *testing.T) {
		f := newResendFixture(t, 120)
		calls := 0
		s := f.run(t, func(context.Context) error {
			if calls++; calls > 1 {
				return errors.New("no longer allowed")
			}
			return nil
		})
		if s.State != ResendFailed || !s.Revoked || len(f.sink.got) != 50 {
			t.Fatalf("status = %+v, sent %d", s, len(f.sink.got))
		}
	})
	t.Run("target changed", func(t *testing.T) {
		f := newResendFixture(t, 120)
		s := f.run(t, func(context.Context) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.cfg.Target = "https://elsewhere.example.com"
			return nil
		})
		// The first page was already cleared to go; nothing follows the change.
		if s.State != ResendFailed || len(f.sink.got) != 50 {
			t.Fatalf("status = %+v, sent %d", s, len(f.sink.got))
		}
	})
	t.Run("stale plan", func(t *testing.T) {
		f := newResendFixture(t, 1)
		old := f.plan(t, f.span)
		f.cfg.Incarnation = "two"
		for _, id := range []string{"old", old} {
			_, err := f.resender.Start(context.Background(), ResendRequest{App: "web", PlanID: id})
			if !errors.Is(err, ErrResendChanged) || len(f.sink.got) != 0 {
				t.Fatalf("err = %v", err)
			}
		}
	})
}

func gapLines(at time.Time, secs ...int) []LogEntry {
	var out []LogEntry
	for _, s := range secs {
		out = append(out, LogEntry{Timestamp: at.Add(time.Duration(s) * time.Second)})
	}
	return out
}

func TestDrainGaps(t *testing.T) {
	f := NewDrainForwarder(NewLogBroadcaster(), nil, nil, "test")
	at := time.Unix(1000, 0)
	f.recordGap("a", "one", gapLines(at, 1, 2))
	f.recordGap("a", "one", gapLines(at, 3))
	f.closeGap("a")
	f.recordGap("a", "one", gapLines(at, 10))
	// A restarted drain closes the hole, so time while it was off is not part of one.
	f.newState("a")
	f.recordGap("a", "one", gapLines(at, 100))
	got := f.Gaps("a", "one", time.Time{})
	if len(got) != 3 || got[0].Lines != 3 || !got[0].To.Equal(at.Add(3*time.Second)) || !got[1].To.Equal(at.Add(10*time.Second)) {
		t.Fatalf("gaps = %+v", got)
	}
	f.trimGaps("a", "one", at, at.Add(5*time.Second), 3)
	if got = f.Gaps("a", "one", time.Time{}); len(got) != 2 || got[0].Lines != 1 {
		t.Fatalf("after trim = %+v", got)
	}
	if got = f.Gaps("a", "two", time.Time{}); len(got) != 0 {
		t.Fatalf("another app of the name sees %+v", got)
	}
	if got = f.Gaps("a", "one", time.Time{}); len(got) != 0 {
		t.Fatalf("holes of the earlier app kept: %+v", got)
	}
}

func TestDrainGaps_StartBeforeRetentionClears(t *testing.T) {
	f := NewDrainForwarder(NewLogBroadcaster(), nil, nil, "test")
	at := time.Unix(1000, 0)
	cutoff := at.Add(5 * time.Second)
	f.recordGap("a", "one", gapLines(at, 1, 10))
	got := f.Gaps("a", "one", cutoff)
	if len(got) != 1 || !got[0].From.Equal(cutoff) || !got[0].Expired {
		t.Fatalf("gaps = %+v", got)
	}
	f.trimGaps("a", "one", cutoff, got[0].To.Add(1), 2)
	if got = f.Gaps("a", "one", cutoff); len(got) != 0 {
		t.Fatalf("hole never clears: %+v", got)
	}
}

func TestDrainResend_LineLimitMovesOn(t *testing.T) {
	f := newResendFixture(t, 0)
	at := f.span.From
	var lines []LogEntry
	for i := range 120 {
		lines = append(lines, LogEntry{ResourceID: "service:web", ContainerID: "c", Stream: "stdout", Timestamp: at.Add(time.Duration(i) * time.Millisecond), Message: time.Duration(i).String()})
	}
	if err := f.resender.db.WriteLogBatch(context.Background(), lines); err != nil {
		t.Fatal(err)
	}
	f.fwd.recordGap("service:web", "one", lines)
	for runs := 0; runs < 3; runs++ {
		gaps := f.resender.Gaps("web", "one", time.Time{})
		if len(gaps) != 1 {
			t.Fatalf("run %d gaps = %+v", runs, gaps)
		}
		f.runSpans(t, 50, nil, LogSpan{From: gaps[0].From, To: gaps[0].To})
	}
	if len(f.sink.got) != 120 || len(f.resender.Gaps("web", "one", time.Time{})) != 0 {
		t.Fatalf("sent %d, gaps %+v", len(f.sink.got), f.resender.Gaps("web", "one", time.Time{}))
	}
}

func TestDropWatch(t *testing.T) {
	at := time.Unix(1000, 0)
	var holes []LogSpan
	record := func(from, to time.Time, _ int64) { holes = append(holes, LogSpan{From: from, To: to}) }
	dropped := int64(7)
	take := func() int64 { n := dropped; dropped = 0; return n }
	var d dropWatch
	// Two lines are still queued when the skip is noticed, so the third one after closes the hole.
	for i, queued := range []int{2, 1, 0, 0} {
		d.received(at.Add(time.Duration(i)*time.Second), queued, take, record)
	}
	if len(holes) != 1 || !holes[0].From.Equal(at) || !holes[0].To.Equal(at.Add(3*time.Second)) {
		t.Fatalf("holes = %+v", holes)
	}
}

func TestDrainResend_FloorLaterThanThePlanStillClears(t *testing.T) {
	f := newResendFixture(t, 0)
	at := f.span.From
	var lines []LogEntry
	for i := range 10 {
		lines = append(lines, LogEntry{ResourceID: "service:web", ContainerID: "c", Stream: "stdout", Timestamp: at.Add(time.Duration(i) * time.Second), Message: time.Duration(i).String()})
	}
	if err := f.resender.db.WriteLogBatch(context.Background(), lines); err != nil {
		t.Fatal(err)
	}
	f.fwd.recordGap("service:web", "one", lines)
	gaps := f.resender.Gaps("web", "one", at.Add(2*time.Second))
	done := make(chan ResendStatus, 1)
	req := ResendRequest{
		App: "web", PlanID: f.plan(t, LogSpan{From: gaps[0].From, To: gaps[0].To}), Floor: at.Add(4 * time.Second), MaxLines: 1000,
		Allowed: func(context.Context) error { return nil }, Done: func(s ResendStatus) { done <- s },
	}
	if _, err := f.resender.Start(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("resend did not end")
	}
	if left := f.resender.Gaps("web", "one", time.Time{}); len(left) != 0 || len(f.sink.got) != 6 {
		t.Fatalf("sent %d, left %+v", len(f.sink.got), left)
	}
}
