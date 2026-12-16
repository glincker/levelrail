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

func (m *memProbeStore) ListProbeResults(context.Context) ([]store.ProbeResult, error) {
	return m.rows, nil
}

func TestProbeHistoryPersistsOnChangeAndReloads(t *testing.T) {
	mem := &memProbeStore{}
	tr := NewLivenessTracker()
	if err := tr.SetProbeStore(context.Background(), mem); err != nil {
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
	if err := next.SetProbeStore(context.Background(), mem); err != nil {
		t.Fatal(err)
	}
	if got := next.ProbeHistory("web", 50); len(got) != 3 {
		t.Fatalf("reloaded = %+v", got)
	}
}

func TestController_Startup_SelfHealOffSkipsRestart(t *testing.T) {
	backend := newLivenessBackend(t)
	backend.setStatus(http.StatusServiceUnavailable)
	rt := newFakeRuntime(backend.port(t))
	desired := startupService(2)
	desired.Health.SelfHealOverride = store.SelfHealOff
	rt.seed(ContainerName("web", desired.Image, ""), true)

	c := New("web", &fakeStore{svc: desired}, rt)
	for range 5 {
		_, _ = c.Reconcile(context.Background())
		settle()
	}
	if rt.stopCalls != 0 {
		t.Fatalf("stopCalls = %d, want 0 while self-heal is off", rt.stopCalls)
	}
	history := c.liveness.ProbeHistory("web", 50)
	if len(history) == 0 || !history[len(history)-1].RestartSkipped {
		t.Fatalf("history = %+v, want the skipped restart marked", history)
	}
}
