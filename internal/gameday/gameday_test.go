package gameday

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type memStore struct {
	mu   sync.Mutex
	rows []Row
}

func (m *memStore) SaveRun(_ context.Context, r Row) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows = append(m.rows, r)
	return nil
}

func (m *memStore) LatestRun(context.Context) (Row, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.rows) == 0 {
		return Row{}, ErrNotFound
	}
	return m.rows[len(m.rows)-1], nil
}

type clock struct{ t time.Time }

func (c *clock) Now() time.Time { return c.t }

func ptr(v int64) *int64 { return &v }

func TestRun_MeasuresTotalsAgainstTargets(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}
	step := func(d time.Duration, out Outcome) func(context.Context) (Outcome, error) {
		return func(context.Context) (Outcome, error) { c.t = c.t.Add(d); return out, nil }
	}
	ms := &memStore{}
	r := &Runner{
		Now: c.Now, Store: ms, Targets: Targets{RPOHours: 2, RTOMinutes: 10},
		Steps: []NamedStep{
			{Name: "preflight", Run: step(2*time.Second, Outcome{DataAgeSeconds: ptr(600)})},
			{Name: "restore_drill", Run: step(30*time.Second, Outcome{})},
			{Name: "rehydrate_plan", Run: step(time.Second, Outcome{EstimateSeconds: 120, DataAgeSeconds: ptr(3600)})},
		},
	}
	rep, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.State != StatePassed || len(rep.Steps) != 3 || rep.Steps[1].DurationMS != 30000 {
		t.Fatalf("report = %+v", rep)
	}
	if rep.MeasuredRTOSeconds != 33+120 || rep.MeasuredRPOSeconds == nil || *rep.MeasuredRPOSeconds != 3600 {
		t.Fatalf("totals rto=%d rpo=%v", rep.MeasuredRTOSeconds, rep.MeasuredRPOSeconds)
	}
	if rep.RTOMet == nil || !*rep.RTOMet || rep.RPOMet == nil || !*rep.RPOMet {
		t.Fatalf("targets = rto %v rpo %v", rep.RTOMet, rep.RPOMet)
	}
	got, found, err := Latest(context.Background(), ms)
	if err != nil || !found || got.ID != rep.ID || got.MeasuredRTOSeconds != rep.MeasuredRTOSeconds {
		t.Fatalf("latest = %+v found %v err %v", got, found, err)
	}
}

func TestRun_FailedStepFailsRunAndRTO(t *testing.T) {
	r := &Runner{
		Targets: Targets{RTOMinutes: 60},
		Steps: []NamedStep{
			{Name: "a", Run: func(context.Context) (Outcome, error) { return Outcome{}, errors.New("boom") }},
			{Name: "b", Run: func(context.Context) (Outcome, error) { return Outcome{Skip: true}, nil }},
		},
	}
	rep, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.State != StateFailed || rep.Failures != 1 || rep.Steps[0].Status != StatusFail || rep.Steps[1].Status != StatusSkipped {
		t.Fatalf("report = %+v", rep)
	}
	if rep.RTOMet == nil || *rep.RTOMet || rep.MeasuredRPOSeconds != nil || rep.RPOMet != nil {
		t.Fatalf("judgement = %+v", rep)
	}
}

func TestRun_RefusesConcurrentRun(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	r := &Runner{Steps: []NamedStep{{Name: "slow", Run: func(context.Context) (Outcome, error) {
		close(started)
		<-release
		return Outcome{}, nil
	}}}}
	done := make(chan struct{})
	go func() { _, _ = r.Run(context.Background()); close(done) }()
	<-started
	if _, err := r.Run(context.Background()); !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v", err)
	}
	close(release)
	<-done
}

func TestLatest_NoRunYet(t *testing.T) {
	if _, found, err := Latest(context.Background(), &memStore{}); err != nil || found {
		t.Fatalf("found %v err %v", found, err)
	}
}

func TestBegin_KeepsRunVisibleUntilItFinishes(t *testing.T) {
	ms := &memStore{}
	r := &Runner{Store: ms, Steps: []NamedStep{
		{Name: "a", Run: func(context.Context) (Outcome, error) {
			return Outcome{}, &StepError{Reason: ReasonNoBackup, Message: "nothing there"}
		}},
		{Name: "b", Run: func(context.Context) (Outcome, error) {
			return Outcome{Skip: true, Reason: ReasonUnsupported}, nil
		}},
	}}
	id, err := r.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ms.rows) != 1 || ms.rows[0].State != StateRunning || ms.rows[0].FinishedAt != "" {
		t.Fatalf("rows after begin = %+v", ms.rows)
	}
	rep, err := r.Run(context.Background())
	if err != nil || rep.ID != id || rep.State != StateFailed || rep.CurrentStep != "" {
		t.Fatalf("report = %+v err %v", rep, err)
	}
	if rep.Steps[0].Reason != ReasonNoBackup || rep.Steps[1].Status != StatusSkipped || rep.Steps[1].Reason != ReasonUnsupported {
		t.Fatalf("steps = %+v", rep.Steps)
	}
	for _, row := range ms.rows {
		if row.ID != id {
			t.Fatalf("a second run id appeared: %+v", ms.rows)
		}
	}
	if last := ms.rows[len(ms.rows)-1]; last.State != StateFailed || last.FinishedAt == "" {
		t.Fatalf("last row = %+v", last)
	}
}
