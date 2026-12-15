package deploy

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestActiveNamedFreeze(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	once := store.DeployFreeze{ID: "a", Name: "launch", Kind: store.FreezeKindOnce, Enabled: true, Timezone: "UTC", Scope: store.FreezeScopeAll,
		StartsAt: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC), EndsAt: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}
	// Friday 22:00 Berlin for 8h crosses midnight into Saturday.
	weekly := store.DeployFreeze{ID: "b", Name: "weekend", Kind: store.FreezeKindWeekly, Enabled: true, Timezone: "Europe/Berlin", Scope: store.FreezeScopeApps,
		Apps: []string{"web"}, Weekdays: []int{5}, StartTime: "22:00", DurationMinutes: 480}
	env := store.DeployFreeze{ID: "c", Name: "prod hold", Kind: store.FreezeKindOnce, Enabled: true, Timezone: "UTC", Scope: store.FreezeScopeEnv,
		Environment: "production", StartsAt: once.StartsAt, EndsAt: once.EndsAt}
	off := once
	off.ID, off.Enabled = "d", false
	list := []store.DeployFreeze{once, weekly, env, off}
	fri := time.Date(2026, 3, 6, 0, 0, 0, 0, berlin)
	tests := []struct {
		name   string
		target FreezeTarget
		at     time.Time
		want   string
		end    time.Time
	}{
		{"before a one-off", FreezeTarget{App: "x"}, once.StartsAt.Add(-time.Second), "", time.Time{}},
		{"one-off start is inclusive", FreezeTarget{App: "x"}, once.StartsAt, "a", once.EndsAt},
		{"one-off end is exclusive", FreezeTarget{App: "x"}, once.EndsAt, "", time.Time{}},
		{"environment by name", FreezeTarget{App: "x", EnvName: "Production"}, once.StartsAt.Add(time.Minute), "a", once.EndsAt},
		{"app list matches", FreezeTarget{App: "web"}, fri.Add(22 * time.Hour), "b", fri.Add(30 * time.Hour)},
		{"app list skips others", FreezeTarget{App: "api"}, fri.Add(22 * time.Hour), "", time.Time{}},
		{"before weekly start", FreezeTarget{App: "web"}, fri.Add(22*time.Hour - time.Second), "", time.Time{}},
		{"after midnight, next weekday", FreezeTarget{App: "web"}, fri.Add(26 * time.Hour), "b", fri.Add(30 * time.Hour)},
		{"weekly end exclusive", FreezeTarget{App: "web"}, fri.Add(30 * time.Hour), "", time.Time{}},
		{"timezone: same instant in UTC", FreezeTarget{App: "web"}, fri.Add(22 * time.Hour).UTC(), "b", fri.Add(30 * time.Hour)},
		{"wrong weekday", FreezeTarget{App: "web"}, fri.Add(-2 * time.Hour), "", time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, end, ok := ActiveNamedFreeze(list, tt.target, tt.at)
			if (tt.want != "") != ok || f.ID != tt.want || !end.Equal(tt.end) {
				t.Fatalf("got %q ok=%v end=%v, want %q end=%v", f.ID, ok, end, tt.want, tt.end)
			}
		})
	}
}

func TestValidateNamedFreeze(t *testing.T) {
	ok := store.DeployFreeze{Name: "n", Kind: store.FreezeKindWeekly, Timezone: "UTC", Scope: store.FreezeScopeAll, Weekdays: []int{0}, StartTime: "09:30", DurationMinutes: 60}
	if err := ValidateNamedFreeze(ok); err != nil {
		t.Fatal(err)
	}
	for _, mut := range []func(*store.DeployFreeze){
		func(f *store.DeployFreeze) { f.Timezone = "Mars/Base" },
		func(f *store.DeployFreeze) { f.StartTime = "9am" },
		func(f *store.DeployFreeze) { f.Weekdays = []int{7} },
		func(f *store.DeployFreeze) { f.Scope = store.FreezeScopeApps },
		func(f *store.DeployFreeze) { f.Kind = store.FreezeKindOnce },
	} {
		bad := ok
		mut(&bad)
		if ValidateNamedFreeze(bad) == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

type namedFreezeFake struct {
	FreezeStore
	list []store.DeployFreeze
}

func (f namedFreezeFake) ListDeployFreezes(context.Context) ([]store.DeployFreeze, error) {
	return f.list, nil
}

func (f namedFreezeFake) AppEnvironment(context.Context, string) (string, string, error) {
	return "env1", "staging", nil
}

func (f namedFreezeFake) ListDeployFreezeWindows(context.Context, ...string) ([]store.DeployFreezeWindow, error) {
	return nil, nil
}

func TestCheckFreezeNamesTheWindow(t *testing.T) {
	now := time.Date(2026, 3, 1, 11, 0, 0, 0, time.UTC)
	fs := namedFreezeFake{list: []store.DeployFreeze{{ID: "a", Name: "launch", Kind: store.FreezeKindOnce, Enabled: true, Timezone: "UTC",
		Scope: store.FreezeScopeEnv, Environment: "staging", Reason: "demo day", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour)}}}
	st, err := CheckFreeze(context.Background(), fs, "web", now)
	if err != nil || !st.Frozen || !st.Named || st.WindowName != "launch" {
		t.Fatalf("status %+v err %v", st, err)
	}
	if msg := (&FrozenError{Status: st}).Error(); !strings.Contains(msg, `window "launch": demo day`) {
		t.Fatalf("message does not name the window: %s", msg)
	}
}

// A weekly window that spans the spring-forward change keeps its absolute length and
// the next week's start follows the new UTC offset.
func TestFreezeActiveAtAcrossDST(t *testing.T) {
	chi, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	// Saturday 22:00 for 8h; clocks jump 02:00 to 03:00 on Sunday 2026-03-08.
	f := store.DeployFreeze{ID: "dst", Name: "weekend", Kind: store.FreezeKindWeekly, Enabled: true, Timezone: "America/Chicago",
		Scope: store.FreezeScopeAll, Weekdays: []int{6}, StartTime: "22:00", DurationMinutes: 480}
	start := time.Date(2026, 3, 7, 22, 0, 0, 0, chi)
	end := start.Add(8 * time.Hour)
	tests := []struct {
		name string
		at   time.Time
		on   bool
	}{
		{"before start", start.Add(-time.Minute), false},
		{"at start", start, true},
		{"after the jump", time.Date(2026, 3, 8, 3, 30, 0, 0, chi), true},
		{"last minute", end.Add(-time.Minute), true},
		{"at end", end, false},
		{"next Saturday uses new offset", time.Date(2026, 3, 14, 22, 0, 0, 0, chi), true},
		{"next Saturday one hour early", time.Date(2026, 3, 14, 21, 59, 0, 0, chi), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			on, until := FreezeActiveAt(f, tt.at)
			if on != tt.on {
				t.Fatalf("active = %v at %v, want %v", on, tt.at, tt.on)
			}
			if tt.name == "at start" && !until.Equal(end) {
				t.Fatalf("end = %v, want %v", until, end)
			}
		})
	}
}
