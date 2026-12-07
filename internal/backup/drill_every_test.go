package backup

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// schedHist adds per-database cadence and trend trimming to the in-memory history.
type schedHist struct {
	*memHistory
	hours map[string]int
	keep  int
}

func (h *schedHist) GetDatabaseDrillSchedule(_ context.Context, name string) (store.DatabaseDrillSchedule, bool, error) {
	n, ok := h.hours[name]
	return store.DatabaseDrillSchedule{DatabaseName: name, EveryHours: n}, ok, nil
}

func (h *schedHist) TrimDatabaseDrills(_ context.Context, keep int) (int64, error) {
	h.keep = keep
	return 0, nil
}

func TestParseDrillEvery(t *testing.T) {
	for in, want := range map[string]int{"off": 0, "12h": 12, "7d": 168} {
		got, err := ParseDrillEvery(in)
		if err != nil || got != want {
			t.Fatalf("ParseDrillEvery(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "d", "0d", "5m", "9999d"} {
		if _, err := ParseDrillEvery(bad); err == nil {
			t.Fatalf("ParseDrillEvery(%q) should fail", bad)
		}
	}
	if FormatDrillEvery(168) != "7d" || FormatDrillEvery(0) != DrillEveryOff {
		t.Fatal("FormatDrillEvery round trip")
	}
}

func TestDatabaseDrillSchedule_DueRunsStoresFailsAndTrims(t *testing.T) {
	e := newVolTestEnv(t, Opts{})
	ctx := context.Background()
	_ = e.runner.RunVolumeBackup(ctx, "bkh_1", "web", "data", "app-web-data", "bkt_test", "")
	row := e.hist.rows["bkh_1"]
	row.ResourceKind, row.DatabaseName, row.ServiceName, row.VolumeName = store.BackupResourceKindDatabase, "main", "", ""
	e.hist.rows["bkh_1"] = row

	hist := &schedHist{memHistory: e.hist, hours: map[string]int{"main": 12}}
	now := time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC)
	dr := e.drill()
	dr.Store = hist
	dr.Now = func() time.Time { return now }
	s := &DrillScheduler{Store: hist, Secrets: newTestSecrets(), Runner: dr, Prober: e.objs, Downloader: e.objs, TrendKeepFn: func() int { return 26 }, Now: func() time.Time { return now }}

	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.hist.drills) != 1 || hist.keep != 26 {
		t.Fatalf("drills = %d keep = %d, want 1 and 26", len(e.hist.drills), hist.keep)
	}
	now = now.Add(11 * time.Hour)
	_ = s.Tick(ctx)
	if len(e.hist.drills) != 1 {
		t.Fatal("drilled again inside the database cadence")
	}

	// A damaged object makes the next due drill fail and stay recorded as failed.
	e.objs.flip(row.ObjectKey, len(e.objs.objects[row.ObjectKey])/2)
	now = now.Add(2 * time.Hour)
	_ = s.Tick(ctx)
	got, _ := hist.ListBackupDrills(ctx, "", "", "main", 1)
	if len(got) == 0 || got[0].Status != store.DrillStatusFailed {
		t.Fatalf("latest drill = %+v, want failed", got)
	}

	// Off wins over the global interval.
	hist.hours["main"] = 0
	s.Interval = time.Hour
	now = now.Add(48 * time.Hour)
	before := len(e.hist.drills)
	_ = s.Tick(ctx)
	if len(e.hist.drills) != before {
		t.Fatal("a database set to off was drilled")
	}
}
