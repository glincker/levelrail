package application

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type memProbeStore struct{ rows []store.ProbeResult }

func (m *memProbeStore) SaveProbeResult(_ context.Context, p store.ProbeResult, _ int) error {
	m.rows = append(m.rows, p)
	return nil
}

func (m *memProbeStore) DeleteProbeResults(context.Context, string) error {
	m.rows = nil
	return nil
}

func (m *memProbeStore) ListProbeResults(context.Context, int) ([]store.ProbeResult, error) {
	return m.rows, nil
}

func TestProbeHistoryPersistsOnChangeAndReloads(t *testing.T) {
	mem := &memProbeStore{}
	tr := NewLivenessTracker()
	if err := tr.SetProbeStore(context.Background(), mem, 50); err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1000, 0)
	for i, outcome := range []string{ProbePass, ProbePass, ProbeFail} {
		s := ProbeSample{At: base.Add(time.Duration(i) * time.Second), Kind: ProbeKindLiveness, Target: "web-1", Outcome: outcome}
		tr.RecordProbe("web", s, 50)
		if tr.persistDue("web", s, time.Minute) {
			tr.persist(context.Background(), "web", s, 50)
		}
	}
	if s, ok := tr.markRestartSkipped("web", "web-1", ProbeKindLiveness); ok {
		tr.persist(context.Background(), "web", s, 50)
	}
	if _, ok := tr.markRestartSkipped("web", "web-1", ProbeKindLiveness); ok {
		t.Fatal("an already stored skip must not be written again")
	}
	if len(mem.rows) != 3 || !mem.rows[2].RestartSkipped {
		t.Fatalf("writes = %+v", mem.rows)
	}
	next := NewLivenessTracker()
	if err := next.SetProbeStore(context.Background(), mem, 50); err != nil {
		t.Fatal(err)
	}
	if got := next.ProbeHistory("web", 50); len(got) != 3 {
		t.Fatalf("reloaded = %+v", got)
	}
	next.retain("web", nil)
	if len(mem.rows) != 0 {
		t.Fatalf("rows left after the app lost its containers: %+v", mem.rows)
	}
}

func TestController_Startup_SelfHealOffSkipsRestart(t *testing.T) {
	backend := newLivenessBackend(t)
	backend.setStatus(http.StatusServiceUnavailable)
	rt := newFakeRuntime(backend.port(t))
	desired := startupService(2)
	desired.Health.SelfHealOverride = store.SelfHealOff
	rt.seed(ContainerName("web", desired.Image, ""), true)

	tracker := NewLivenessTracker()
	var unhealthy []bool
	tracker.SetObserver(func(_, _ string, bad bool, _ int, _ time.Time) { unhealthy = append(unhealthy, bad) })
	st := &eventStore{fakeStore: &fakeStore{svc: desired}}
	// A fresh controller per pass, as the dynamic source builds them.
	pass := func() string {
		res, _ := New("web", st, rt, WithLivenessTracker(tracker)).Reconcile(context.Background())
		return res.Conditions[0].Reason
	}
	for range 5 {
		pass()
		settle()
	}
	if got := pass(); got != "StartupFailedSelfHealOff" {
		t.Fatalf("reason = %q", got)
	}
	if rt.stopCalls != 0 || st.events != 1 || len(unhealthy) == 0 || !unhealthy[0] {
		t.Fatalf("stopCalls = %d, events = %d, unhealthy = %v", rt.stopCalls, st.events, unhealthy)
	}
	history := tracker.ProbeHistory("web", 50)
	if len(history) == 0 || !history[len(history)-1].RestartSkipped {
		t.Fatalf("history = %+v, want the skipped restart marked", history)
	}
	backend.setStatus(http.StatusOK)
	for range 3 {
		settle()
		pass()
	}
	if unhealthy[len(unhealthy)-1] {
		t.Fatal("a startup probe that passes must clear the alert")
	}
}

type eventStore struct {
	*fakeStore
	events int
}

func (s *eventStore) AddAppEvent(context.Context, store.AppEvent) error {
	s.events++
	return nil
}
