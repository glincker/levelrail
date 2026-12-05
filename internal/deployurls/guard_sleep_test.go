package deployurls

import (
	"context"
	"testing"
	"time"
)

type sleepGuardStore struct{ sleeping bool }

func (s *sleepGuardStore) DeployURLApp(context.Context, string) (string, bool, error) {
	return "web", true, nil
}

func (s *sleepGuardStore) UpdateServiceSuspended(context.Context, string, bool) error { return nil }

func (s *sleepGuardStore) SetAppSleeping(_ context.Context, _ string, sleeping bool, _ time.Time) error {
	s.sleeping = sleeping
	return nil
}

func TestGuardStopClearsSleepMark(t *testing.T) {
	st := &sleepGuardStore{sleeping: true}
	g := &Guard{Store: st, Max: 1}
	if _, stopped, err := g.NoteUnready(context.Background(), "web-abc"); err != nil || !stopped {
		t.Fatal(stopped, err)
	}
	if st.sleeping {
		t.Fatal("sleep mark left set")
	}
}
