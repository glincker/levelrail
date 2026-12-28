package outage

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type memStore struct {
	Store
	state   store.OutageState
	seen    bool
	outages []store.Outage
}

func (m *memStore) GetOutageState(context.Context) (store.OutageState, bool, error) {
	return m.state, m.seen, nil
}
func (m *memStore) SaveOutageState(_ context.Context, s store.OutageState) error {
	m.state, m.seen = s, true
	return nil
}
func (m *memStore) SaveOutage(_ context.Context, o store.Outage, _ int) error {
	m.outages = append(m.outages, o)
	return nil
}

func TestBeatRecordsRebootAndUplinkOutages(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := &memStore{seen: true, state: store.OutageState{HeartbeatAt: start.Format(time.RFC3339), BootTime: 1, Running: `["web"]`}}
	online := true
	w := &Watcher{Store: m, BootTime: func() int64 { return 2 }, Dial: func(context.Context, string) bool { return online }}
	cfg := Config{Targets: []string{"a:1"}, MinGap: time.Minute}
	beat := func(at time.Duration) {
		t.Helper()
		if err := w.Beat(context.Background(), start.Add(at), cfg, []string{"web"}); err != nil {
			t.Fatal(err)
		}
	}
	beat(time.Hour)
	online = false
	beat(time.Hour + time.Minute)
	online = true
	beat(time.Hour + 5*time.Minute)
	if len(m.outages) != 2 || m.outages[0].Kind != KindReboot || m.outages[1].Kind != KindUplink || m.outages[0].RunningBefore != `["web"]` {
		t.Fatalf("outages = %+v", m.outages)
	}
}

func TestDue(t *testing.T) {
	from := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	if _, due := Due("0 3 * * *", from, from.Add(time.Hour)); due {
		t.Error("03:00 is not inside 01:00 to 02:00")
	}
	if _, due := Due("0 3 * * *", from, from.Add(3*time.Hour)); !due {
		t.Error("03:00 is inside 01:00 to 04:00")
	}
}
