package maintenance

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

// windowSilenceLog keeps expired rows, as the real store does; memSilences hides them.
type windowSilenceLog struct{ memSilences }

func (m *windowSilenceLog) ListSilences(_ context.Context, now time.Time, includeExpired bool, _ int) ([]alerting.Silence, error) {
	var out []alerting.Silence
	for _, s := range m.list {
		if includeExpired || s.Status(now) != alerting.SilenceExpired {
			out = append(out, s)
		}
	}
	return out, nil
}

type fakeWindowStore struct {
	windows []store.MaintenanceWindow
	svcs    []store.DesiredService
	err     error
}

func (f *fakeWindowStore) ListMaintenanceWindows(_ context.Context, since time.Time) ([]store.MaintenanceWindow, error) {
	var out []store.MaintenanceWindow
	for _, w := range f.windows {
		if !w.EndsAt.Before(since) {
			out = append(out, w)
		}
	}
	return out, f.err
}

func (f *fakeWindowStore) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return f.svcs, f.err
}

func TestWindowMatcher_KindsPerScope(t *testing.T) {
	alwaysFire := []alerting.Kind{alerting.KindBackupFailed, alerting.KindNodeDiskSpace, alerting.KindAuditChainBroken,
		alerting.KindSecretRefFailing, alerting.KindSecretExpiring, alerting.KindAdvisoryMatch, alerting.KindVulnNewCritical}
	perApp := []alerting.Kind{alerting.KindAppUnhealthy, alerting.KindDomainHealth, alerting.KindThreshold, alerting.KindCrashloop}
	shared := []alerting.Kind{alerting.KindMonitorDown, alerting.KindCertExpiry, alerting.KindDatabaseDown}
	tests := []struct {
		name        string
		scope       string
		apps        []string
		quiet, loud []alerting.Kind
	}{
		{"all", store.MaintenanceScopeAll, nil, slices.Concat(perApp, shared), alwaysFire},
		{"project", store.MaintenanceScopeProject, []string{"api", "web"}, perApp, slices.Concat(shared, alwaysFire)},
		{"app", store.MaintenanceScopeApp, []string{"web"}, perApp, slices.Concat(shared, alwaysFire)},
		{"project without apps", store.MaintenanceScopeProject, nil, perApp, alwaysFire},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := WindowMatcher(tt.scope, tt.apps)
			for _, k := range tt.quiet {
				if !slices.Contains(m.Kinds, string(k)) {
					t.Errorf("kind %s is not muted", k)
				}
			}
			for _, k := range tt.loud {
				if slices.Contains(m.Kinds, string(k)) {
					t.Errorf("kind %s is muted", k)
				}
			}
			if len(m.Kinds) == 0 || len(m.Metrics) == 0 {
				t.Fatalf("matcher widens to every alert: %+v", m)
			}
			if tt.scope != store.MaintenanceScopeAll && len(m.Apps) == 0 {
				t.Fatalf("matcher covers every app: %+v", m)
			}
		})
	}
}

func TestWindowSilencer_Tick(t *testing.T) {
	ctx := context.Background()
	window := store.MaintenanceWindow{ID: "mw_1", Title: "Upgrade", Scope: store.MaintenanceScopeProject, Target: "p1",
		StartsAt: sT0, EndsAt: sT0.Add(time.Hour)}
	setup := func(t *testing.T) (*WindowSilencer, *windowSilenceLog, *fakeWindowStore, *time.Time) {
		t.Helper()
		now := sT0
		log := &windowSilenceLog{}
		st := &fakeWindowStore{svcs: []store.DesiredService{{Name: "web", ProjectID: "p1"}, {Name: "other", ProjectID: "p2"}}}
		s := &WindowSilencer{Silences: log, Windows: st, Now: func() time.Time { return now }}
		if err := s.Open(ctx, window, now); err != nil {
			t.Fatal(err)
		}
		return s, log, st, &now
	}
	live := func(log *windowSilenceLog, now time.Time) []alerting.Silence {
		out, _ := log.ListSilences(ctx, now, false, 0)
		return out
	}

	t.Run("window never saved", func(t *testing.T) {
		s, log, _, now := setup(t)
		if err := s.Tick(ctx); err != nil || len(live(log, *now)) != 1 {
			t.Fatalf("a window still being saved lost its silence: %v", err)
		}
		*now = now.Add(orphanGrace)
		if err := s.Tick(ctx); err != nil || len(live(log, *now)) != 0 {
			t.Fatalf("orphan silence kept: %v", err)
		}
	})
	t.Run("unreadable windows change nothing", func(t *testing.T) {
		s, log, st, now := setup(t)
		*now = now.Add(orphanGrace)
		st.err = errors.New("locked")
		if err := s.Tick(ctx); err == nil || len(live(log, *now)) != 1 {
			t.Fatalf("silence dropped on a failed read, err = %v", err)
		}
	})
	t.Run("new end and new app", func(t *testing.T) {
		s, log, st, now := setup(t)
		w := window
		w.EndsAt = sT0.Add(3 * time.Hour)
		st.windows = []store.MaintenanceWindow{w}
		st.svcs = append(st.svcs, store.DesiredService{Name: "api", ProjectID: "p1"})
		// The old silence has already run out: a lost write must still heal.
		*now = sT0.Add(90 * time.Minute)
		if err := s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		got := live(log, *now)
		if len(got) != 1 || !got[0].EndsAt.Equal(w.EndsAt) || !slices.Equal(got[0].Matchers.Apps, []string{"api", "web"}) {
			t.Fatalf("silences = %+v", got)
		}
		if err := s.Tick(ctx); err != nil || len(log.list) != 2 {
			t.Fatalf("a settled tick wrote again: %d rows, %v", len(log.list), err)
		}
	})
	t.Run("lifted by hand stays loud", func(t *testing.T) {
		s, log, st, now := setup(t)
		st.windows = []store.MaintenanceWindow{window}
		if _, err := log.ExpireSilence(ctx, log.list[0].ID, *now); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(time.Minute)
		if err := s.Tick(ctx); err != nil || len(live(log, *now)) != 0 {
			t.Fatalf("silence came back: %v", err)
		}
	})
	t.Run("ended early", func(t *testing.T) {
		s, log, st, now := setup(t)
		*now = now.Add(10 * time.Minute)
		w := window
		w.EndsAt = *now
		st.windows = []store.MaintenanceWindow{w}
		if err := s.Tick(ctx); err != nil || len(live(log, *now)) != 0 {
			t.Fatalf("silence outlived its window: %v", err)
		}
	})
}

func TestChange_Apply(t *testing.T) {
	w := store.MaintenanceWindow{Title: "Upgrade", Scope: store.MaintenanceScopeAll, StartsAt: sT0, EndsAt: sT0.Add(time.Hour)}
	at := func(d time.Duration) Change {
		end := sT0.Add(d)
		return Change{EndsAt: &end}
	}
	now := sT0.Add(30 * time.Minute)
	tests := []struct {
		name string
		c    Change
		now  time.Time
		ok   bool
	}{
		{"extend", at(2 * time.Hour), now, true},
		{"longest counts from the start", at(MaxDuration), now, true},
		{"too long", at(MaxDuration + time.Minute), now, false},
		{"end in the past", at(20 * time.Minute), now, false},
		{"nothing to change", Change{}, now, false},
		{"already over", at(2 * time.Hour), sT0.Add(time.Hour), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.c.Apply(w, tt.now); (err == nil) != tt.ok {
				t.Fatalf("err = %v, want ok %v", err, tt.ok)
			}
		})
	}
}
