package instantundo

import (
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbschema"
)

var (
	now = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cfg = Config{Enabled: true, Window: time.Hour, MinAvailableBytes: 100, SwapReserveBytes: 50}
	mem = Memory{Total: 10000, Available: 1000, SwapActive: true, SwapFree: 1000}
)

func parked() Release {
	return Release{ID: "old", ParkedAt: now.Add(-time.Minute), Replicas: 1, Wanted: 1, Paused: true,
		Drained: true, Fingerprint: "f", Footprint: 400, Resident: 100}
}

func codes(rs []Refusal) []Code {
	var out []Code
	for _, r := range rs {
		out = append(out, r.Code)
	}
	return out
}

func TestCheckParkAndSwap(t *testing.T) {
	type in struct {
		c Config
		a App
		d Data
		r Release
		w Rollback
		m Memory
	}
	tests := []struct {
		name       string
		edit       func(*in)
		park, swap []Code
	}{
		{"ok", func(*in) {}, nil, nil},
		{"off", func(i *in) { i.c.Enabled = false }, []Code{CodeDisabled}, []Code{CodeDisabled}},
		{"volumes", func(i *in) { i.a.WritableVolumes = 1 }, []Code{CodeVolumes}, []Code{CodeVolumes}},
		{"worker", func(i *in) { i.a.Routed = false }, []Code{CodeWorker}, []Code{CodeWorker}},
		{"breaking", func(i *in) { i.d.SchemaVerdict = dbschema.VerdictBreaking }, []Code{CodeSchemaBreaking}, []Code{CodeSchemaBreaking}},
		{"unknown schema", func(i *in) { i.d.SchemaVerdict = "" }, nil, []Code{CodeSchemaUnknown}},
		{"unchecked migration", func(i *in) { i.d.PreDeployHook, i.d.SchemaChecked = true, false }, nil, []Code{CodeMigration}},
		{"no swap", func(i *in) { i.m.SwapActive = false }, []Code{CodeNoSwap}, nil},
		{"swap full", func(i *in) { i.m.SwapFree = 120 }, []Code{CodeSwapFull}, nil},
		{"thaw does not fit", func(i *in) { i.m.Available = 350 }, nil, []Code{CodeLowMemory}},
		{"config changed", func(i *in) { i.w.Fingerprint = "g" }, nil, []Code{CodeConfigChanged}},
		{"expired", func(i *in) { i.r.ParkedAt = now.Add(-time.Hour) }, nil, []Code{CodeExpired}},
		{"not drained", func(i *in) { i.r.Drained = false }, []Code{CodeNotDrained}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			i := in{cfg, App{CanPause: true, Routed: true}, Data{SchemaVerdict: dbschema.VerdictNone, SchemaChecked: true},
				parked(), Rollback{"old", "f"}, mem}
			tt.edit(&i)
			if got := codes(CheckPark(i.c, i.a, i.d, &i.r, i.m)); !slices.Equal(got, tt.park) {
				t.Errorf("park = %v, want %v", got, tt.park)
			}
			if got := codes(CheckSwap(i.c, i.a, i.d, &i.r, i.w, i.m, now)); !slices.Equal(got, tt.swap) {
				t.Errorf("swap = %v, want %v", got, tt.swap)
			}
		})
	}
}

func TestPreviousKeepsOnlyTheLastRetired(t *testing.T) {
	keep, drop := Previous("new", []Release{
		{ID: "a", RetiredAt: now.Add(-2 * time.Hour)}, {ID: "new"}, {ID: "b", RetiredAt: now},
	})
	if keep == nil || keep.ID != "b" || len(drop) != 1 || drop[0].ID != "a" {
		t.Fatalf("keep = %v, drop = %v", keep, drop)
	}
}

func TestCheckKeep(t *testing.T) {
	if got := CheckKeep(cfg, parked(), mem, false, now); got != nil {
		t.Fatalf("keep = %v", got)
	}
	low := mem
	low.Available = 1
	want := []Code{CodeSuperseded, CodeExpired, CodeLowMemory}
	if got := codes(CheckKeep(cfg, parked(), low, true, now.Add(time.Hour))); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestConfigOffByDefault(t *testing.T) {
	c := ConfigFromEnv(func(string) (string, bool) { return "", false })
	if c.Enabled || c.Window != DefaultWindow || c.MinAvailablePercent != DefaultMinAvailablePercent {
		t.Fatalf("config = %+v", c)
	}
}

func TestMeasure(t *testing.T) {
	probes := []Probe{{now, "new", true}, {now.Add(time.Second), "old", false}, {now.Add(2 * time.Second), "old", true}}
	got, ok := Measure(now, parked(), probes)
	if !ok || got.Seconds != 2 {
		t.Fatalf("timing = %+v, %v", got, ok)
	}
	if _, ok := Measure(now, parked(), probes[:2]); ok {
		t.Fatal("measured without a good response")
	}
}
