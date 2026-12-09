package dbgrowth

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/store"
)

type blockingLister struct{ entered, release chan struct{} }

func (b blockingLister) RunningDatabases(context.Context) ([]Source, error) {
	close(b.entered)
	<-b.release
	return nil, nil
}

type nopSaver struct {
	pruned int
	newest time.Time
}

func (n *nopSaver) SaveGrowthPass(context.Context, string, time.Time, []store.GrowthSample) error {
	return nil
}
func (n *nopSaver) PruneGrowth(context.Context, time.Time) (int64, error) { n.pruned++; return 0, nil }
func (n *nopSaver) NewestGrowthAt(context.Context) (time.Time, bool, error) {
	return n.newest, !n.newest.IsZero(), nil
}

func TestPassSkipsWhenBusy(t *testing.T) {
	l := blockingLister{entered: make(chan struct{}), release: make(chan struct{})}
	out := &nopSaver{}
	s := New(l, out, func() Config { return Config{Retention: time.Hour} }, nil)
	done := make(chan bool)
	go func() { done <- s.Pass(t.Context()) }()
	<-l.entered
	if s.Pass(t.Context()) {
		t.Fatal("a second pass must not start while one runs")
	}
	close(l.release)
	if !<-done || out.pruned != 1 {
		t.Fatalf("first pass ok=false or pruned=%d", out.pruned)
	}
}

func TestQueriesAreBounded(t *testing.T) {
	if q := postgresSQL(7); !strings.HasSuffix(q, "LIMIT 7") || !strings.HasPrefix(q, "SELECT") {
		t.Fatalf("postgres sql = %q", q)
	}
	if q := mysqlTablesSQL(9); !strings.HasSuffix(q, "LIMIT 9") {
		t.Fatalf("mysql sql = %q", q)
	}
	if _, err := Collect(t.Context(), dbviewer.Target{Dialect: dbviewer.DialectPostgres}, 0); err == nil {
		t.Fatal("zero cap must be refused")
	}
	if _, err := Collect(t.Context(), dbviewer.Target{Dialect: dbviewer.DialectClickHouse}, 5); err == nil {
		t.Fatal("unsupported dialect must be refused")
	}
}

func TestToInt(t *testing.T) {
	for in, want := range map[string]int64{"123": 123, "1.5e3": 1500, "x": 0, "": 0} {
		if got := toInt(in); got != want {
			t.Errorf("toInt(%q) = %d, want %d", in, got, want)
		}
	}
}

type fixedLister []Source

func (f fixedLister) RunningDatabases(context.Context) ([]Source, error) { return f, nil }

func TestCapRotatesThroughDatabases(t *testing.T) {
	// A Postgres target with no exec fails fast, which still counts as an attempt.
	var srcs fixedLister
	for _, n := range []string{"a", "b", "c"} {
		srcs = append(srcs, Source{Name: n, Target: dbviewer.Target{Dialect: dbviewer.DialectClickHouse}})
	}
	s := New(srcs, &nopSaver{}, func() Config { return Config{MaxDatabases: 2, MaxObjects: 5, Timeout: time.Second} }, nil)
	s.Pass(t.Context())
	s.Pass(t.Context())
	for _, n := range []string{"a", "b", "c"} {
		if s.last[n].IsZero() {
			t.Fatalf("database %s was never attempted after two capped passes", n)
		}
	}
}

func TestFirstWait(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	out := &nopSaver{}
	s := New(nil, out, func() Config { return Config{Interval: time.Hour} }, nil)
	s.now = func() time.Time { return now }
	if w := s.firstWait(t.Context()); w != minWait {
		t.Fatalf("no samples wait = %v", w)
	}
	out.newest = now.Add(-40 * time.Minute)
	if w := s.firstWait(t.Context()); w != 20*time.Minute {
		t.Fatalf("recent sample wait = %v", w)
	}
	out.newest = now.Add(-5 * time.Hour)
	if w := s.firstWait(t.Context()); w != minWait {
		t.Fatalf("overdue wait = %v", w)
	}
}
