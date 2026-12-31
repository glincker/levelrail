package appkeys

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type memUsage struct {
	rows   []store.DomainAPIKeyUsage
	onList func()
}

func (m *memUsage) RecordDomainAPIKeyUsage(_ context.Context, u []store.DomainAPIKeyUsage, _ map[string]time.Time) error {
	m.rows = append(m.rows, u...)
	return nil
}

func (m *memUsage) ListDomainAPIKeyUsageForDay(_ context.Context, day string) ([]store.DomainAPIKeyUsage, error) {
	if m.onList != nil {
		m.onList()
	}
	var out []store.DomainAPIKeyUsage
	for _, r := range m.rows {
		if r.Day == day {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memUsage) PruneDomainAPIKeyUsage(context.Context, string) error { return nil }

func TestMeter_LimitsSurviveRestart(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	st := &memUsage{}
	key := store.DomainAPIKey{ID: "k1", RPM: 2, DailyQuota: 3}
	m := NewMeter()
	for i, want := range []bool{true, true, false} {
		if _, ok := m.Admit(key, now); ok != want {
			t.Fatalf("request %d admitted = %v, want %v", i, ok, want)
		}
	}
	if err := m.Flush(ctx, st); err != nil {
		t.Fatal(err)
	}
	restarted := NewMeter()
	if err := restarted.Load(ctx, st, now); err != nil {
		t.Fatal(err)
	}
	if _, ok := restarted.Admit(key, now); !ok {
		t.Fatal("third request of the day refused")
	}
	if wait, ok := restarted.Admit(key, now.Add(time.Hour)); ok || wait != 11*time.Hour {
		t.Fatalf("over quota: ok=%v wait=%v", ok, wait)
	}
}

func TestMeter_DayChange(t *testing.T) {
	noon := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	late := time.Date(2026, 5, 1, 23, 59, 59, 0, time.UTC)
	next := late.Add(2 * time.Second)
	st, m := &memUsage{}, NewMeter()
	st.onList = func() {
		if !m.mu.TryLock() {
			t.Error("the store is read with the meter locked")
			return
		}
		m.mu.Unlock()
	}
	admit := func(k store.DomainAPIKey, at time.Time, want bool) {
		t.Helper()
		if err := m.Load(t.Context(), st, at); err != nil {
			t.Fatal(err)
		}
		if _, ok := m.Admit(k, at); ok != want {
			t.Errorf("%s at %s admitted = %v, want %v", k.ID, at.Format(time.TimeOnly), ok, want)
		}
	}
	quota := store.DomainAPIKey{ID: "quota", DailyQuota: 2}
	burst := store.DomainAPIKey{ID: "burst", RPM: 1}
	admit(store.DomainAPIKey{ID: "idle", RPM: 1}, noon, true)
	admit(burst, late, true)
	admit(quota, next, true)
	// A request from before midnight that arrives late must not reset the new day.
	admit(quota, late, true)
	admit(quota, next, false)
	admit(burst, next, false)
	if _, ok := m.states["idle"]; ok {
		t.Error("an idle key's state outlived its day")
	}
}

func TestHeaderName(t *testing.T) {
	for _, bad := range []string{"Host", "cookie", "Authorization", "X-Forwarded-For", "X_API_Key", "X-Levelrail-Key-Id", "x-gate-secret", "a b"} {
		if _, err := HeaderName(bad); err == nil {
			t.Errorf("HeaderName(%q) accepted", bad)
		}
	}
	if got, err := HeaderName("x-my-key"); err != nil || got != "X-My-Key" {
		t.Errorf("HeaderName = %q, %v", got, err)
	}
}
