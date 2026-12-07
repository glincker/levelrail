package api

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	leakFakeOwn    = "obviously-fake-own-secret-0001"
	leakFakeOthers = "obviously-fake-other-team-secret-0002"
)

type leakFakeLogs []string

func (f leakFakeLogs) Logs(context.Context, string, bool, time.Time) (<-chan docker.LogLine, <-chan error) {
	lines := make(chan docker.LogLine, len(f))
	for i, m := range f {
		lines <- docker.LogLine{Stream: "stdout", Timestamp: time.Now().Add(time.Duration(i) * time.Millisecond), Message: m}
	}
	close(lines)
	return lines, nil
}

type leakFixture struct {
	db        *store.DB
	alerts    *alerting.DB
	telemetry *telemetry.DB
	collect   func(lines ...string)
	dir       string
}

func newLeakFixture(t *testing.T, cfg telemetry.LeakConfig) *leakFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	adb, err := alerting.Open(ctx, filepath.Join(dir, "alerts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adb.Close() })
	tel, err := telemetry.Open(ctx, filepath.Join(dir, "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Close() })
	for _, name := range []string{"web", "other"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "example/fake:1"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range [][3]string{{"web", "API_KEY", leakFakeOwn}, {"other", "THEIR_KEY", leakFakeOthers}} {
		if err := db.SaveServiceDEK(ctx, s[0], []byte("fake-wrapped-key")); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveSecretValue(ctx, s[0], s[1], []byte("fake-ciphertext")); err != nil {
			t.Fatal(err)
		}
		secretmask.AddNamed(s[0], s[1], s[2])
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	rec := NewSecretLeakRecorder(db, adb, func(context.Context) time.Duration { return time.Hour }, quiet)
	detector := telemetry.NewLeakDetector(rec, func(context.Context) telemetry.LeakConfig { return cfg }, quiet)
	f := &leakFixture{db: db, alerts: adb, telemetry: tel, dir: dir}
	n := 0
	f.collect = func(lines ...string) {
		n++
		c := telemetry.NewLogCollector(leakFakeLogs(lines), tel, nil, quiet)
		c.SetLeakDetector(detector)
		if err := c.StreamOne(ctx, telemetry.LogTarget{ResourceID: "service:web", ContainerID: strings.Repeat("c", n)}); err != nil {
			t.Fatal(err)
		}
		// Run is the only production flusher and is not started here; flush by hand.
		detector.Flush(ctx)
	}
	return f
}

func (f *leakFixture) inbox(t *testing.T) []alerting.InboxItem {
	t.Helper()
	items, err := f.alerts.ListInbox(context.Background(), "user:fake", alerting.InboxFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return items
}

var leakDefaultCfg = telemetry.LeakConfig{Alerts: true, Shapes: true, ScanBytes: 4096, MaxPending: 100}

func TestLeakRowsNeverContainValue(t *testing.T) {
	ctx := context.Background()
	f := newLeakFixture(t, leakDefaultCfg)
	shaped := "AKIA" + strings.Repeat("F", 16)
	f.collect("boot key="+leakFakeOwn, "again "+leakFakeOwn, "stray "+leakFakeOthers)
	f.collect("later " + leakFakeOwn)
	rows, err := f.db.ListSecretLeaks(ctx, "web", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "API_KEY" || rows[0].Count != 3 {
		t.Fatalf("want one API_KEY row counted 3, got %d rows", len(rows))
	}
	if got := f.inbox(t); len(got) != 1 || got[0].App != "web" || got[0].ChannelID != "" {
		t.Fatalf("want one inbox only alert in the window, got %d", len(got))
	}
	f.collect("cloud " + shaped)
	if rows, _ = f.db.ListSecretLeaks(ctx, "web", true); len(rows) != 2 {
		t.Fatalf("want a shape row too, got %d rows", len(rows))
	}
	if other, _ := f.db.ListSecretLeaks(ctx, "other", true); len(other) != 0 {
		t.Fatalf("another app got %d rows", len(other))
	}
	for _, db := range []*sql.DB{f.db.DB, f.alerts.DB} {
		if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			t.Fatal(err)
		}
	}
	files, err := filepath.Glob(filepath.Join(f.dir, "*.db*"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no database files: %v", err)
	}
	for _, path := range files {
		raw, err := os.ReadFile(path) //nolint:gosec // test temp dir
		if err != nil {
			t.Fatal(err)
		}
		// The telemetry database keeps the raw shaped line as before: shapes only detect.
		banned := []string{leakFakeOwn, leakFakeOthers}
		if !strings.Contains(filepath.Base(path), "telemetry") {
			banned = append(banned, shaped)
		}
		for i, v := range banned {
			if strings.Contains(string(raw), v) {
				t.Fatalf("fake value %d found in %s", i, filepath.Base(path))
			}
		}
	}
	for _, it := range f.inbox(t) {
		if strings.Contains(it.Detail, leakFakeOwn) || strings.Contains(it.Detail, shaped) {
			t.Fatal("alert detail holds a value")
		}
	}
}

func TestLeakDismissStaysQuietInsideWindow(t *testing.T) {
	ctx := context.Background()
	f := newLeakFixture(t, leakDefaultCfg)
	f.collect("key " + leakFakeOwn)
	rows, err := f.db.ListSecretLeaks(ctx, "web", false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %d, %v", len(rows), err)
	}
	if err := f.db.DismissSecretLeak(ctx, "other", rows[0].ID, time.Now()); err == nil {
		t.Fatal("another app dismissed the record")
	}
	if err := f.db.DismissSecretLeak(ctx, "web", rows[0].ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	f.collect("key " + leakFakeOwn)
	if open, _ := f.db.ListSecretLeaks(ctx, "web", false); len(open) != 0 || len(f.inbox(t)) != 1 {
		t.Fatalf("dismissed record came back inside the window")
	}
}

func TestLeakAlertsOffRecordsNothing(t *testing.T) {
	f := newLeakFixture(t, telemetry.LeakConfig{Shapes: true, ScanBytes: 4096, MaxPending: 100})
	f.collect("key " + leakFakeOwn)
	if rows, _ := f.db.ListSecretLeaks(context.Background(), "web", true); len(rows) != 0 || len(f.inbox(t)) != 0 {
		t.Fatal("detection ran while off")
	}
}
