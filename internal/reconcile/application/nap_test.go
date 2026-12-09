package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type napFakeStore struct {
	*fakeStore
	state string
}

func (s *napFakeStore) GetNapState(context.Context, string) (string, error) { return s.state, nil }

func (s *napFakeStore) SwapNapState(_ context.Context, _, from, to string) (bool, error) {
	if s.state != from {
		return false, nil
	}
	s.state = to
	return true, nil
}

type napFakeRuntime struct {
	*fakeRuntime
	pauses, unpauses int
	pauseErr         error
}

func (r *napFakeRuntime) CanPause(context.Context) bool { return true }

func (r *napFakeRuntime) PauseContainer(_ context.Context, id string) error {
	if r.pauseErr != nil {
		return r.pauseErr
	}
	r.pauses++
	return r.set(id, true)
}

func (r *napFakeRuntime) UnpauseContainer(_ context.Context, id string) error {
	r.unpauses++
	return r.set(id, false)
}

func (r *napFakeRuntime) set(id string, paused bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.containers {
		if c.ID == id {
			c.Paused, c.Running = paused, !paused
			return nil
		}
	}
	return errors.New("no such container")
}

// nappingApp deploys web once, then arms a nap the way the sleep scheduler does.
func nappingApp(t *testing.T) (*napFakeStore, *napFakeRuntime, *Controller) {
	t.Helper()
	st := &napFakeStore{fakeStore: &fakeStore{svc: &store.DesiredService{Name: "web", Image: "nginx:1"}}}
	rt := &napFakeRuntime{fakeRuntime: newFakeRuntime(0)}
	c := New("web", st, rt)
	reconcileOK(t, c)
	st.svc.Suspended, st.state = true, store.NapArmed
	return st, rt, c
}

func reconcileOK(t *testing.T, c *Controller) {
	t.Helper()
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
}

func onlyContainer(t *testing.T, rt *napFakeRuntime) docker.ContainerState {
	t.Helper()
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.containers) != 1 {
		t.Fatalf("containers = %d, want 1", len(rt.containers))
	}
	for _, c := range rt.containers {
		return *c
	}
	return docker.ContainerState{}
}

func TestNapPausesAndWakeUnpauses(t *testing.T) {
	st, rt, c := nappingApp(t)
	before := onlyContainer(t, rt)
	var reclaimed []string
	WithNapReclaim(func(_ context.Context, _ string, ids []string) { reclaimed = append(reclaimed, ids...) })(c)
	reconcileOK(t, c)
	reconcileOK(t, c)
	if len(reclaimed) != 1 || reclaimed[0] != before.ID {
		t.Fatalf("reclaimed = %v, want %s once", reclaimed, before.ID)
	}
	if got := onlyContainer(t, rt); !got.Paused || got.ID != before.ID || rt.pauses != 1 {
		t.Fatalf("napping container = %+v, pauses = %d", got, rt.pauses)
	}
	if !strings.HasPrefix(st.state, store.NapNappedPrefix) {
		t.Fatalf("state = %q", st.state)
	}
	st.svc.Suspended = false
	reconcileOK(t, c)
	if got := onlyContainer(t, rt); got.Paused || !got.Running || got.ID != before.ID || st.state != "" {
		t.Fatalf("woken container = %+v, state = %q", got, st.state)
	}
}

func TestNapFinishesAfterHalfPause(t *testing.T) {
	st, rt, c := nappingApp(t)
	reconcileOK(t, c)
	// The pause landed but the state write did not.
	st.state = store.NapPausingPrefix + strings.TrimPrefix(st.state, store.NapNappedPrefix)
	reconcileOK(t, c)
	if got := onlyContainer(t, rt); !got.Paused || rt.pauses != 1 || !strings.HasPrefix(st.state, store.NapNappedPrefix) {
		t.Fatalf("container = %+v, pauses = %d, state = %q", got, rt.pauses, st.state)
	}
}

func TestNapEndsInDeepSleep(t *testing.T) {
	for name, change := range map[string]func(*napFakeStore, *napFakeRuntime){
		"operator stop":  func(st *napFakeStore, _ *napFakeRuntime) { st.state = store.NapDrop },
		"config changed": func(st *napFakeStore, _ *napFakeRuntime) { st.svc.Image = "nginx:2" },
		"restarted host": func(_ *napFakeStore, rt *napFakeRuntime) {
			for _, c := range rt.containers {
				c.Paused, c.Running = false, true
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, rt, c := nappingApp(t)
			reconcileOK(t, c)
			change(st, rt)
			reconcileOK(t, c)
			if len(rt.containers) != 0 || st.state != "" {
				t.Fatalf("containers = %d, state = %q", len(rt.containers), st.state)
			}
		})
	}
}

func TestNapKeptWhenBlockersUnknown(t *testing.T) {
	st, rt, c := nappingApp(t)
	reconcileOK(t, c)
	st.streamsErr = errors.New("db busy")
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("want the blocker error")
	}
	if got := onlyContainer(t, rt); !got.Paused || !strings.HasPrefix(st.state, store.NapNappedPrefix) {
		t.Fatalf("container = %+v, state = %q", got, st.state)
	}
}

func TestNapFailedPauseFallsBack(t *testing.T) {
	st, rt, c := nappingApp(t)
	rt.pauseErr = errors.New("denied")
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("want the pause error")
	}
	reconcileOK(t, c)
	if len(rt.containers) != 0 || st.state != "" {
		t.Fatalf("containers = %d, state = %q", len(rt.containers), st.state)
	}
}

func TestNapKeepsFixedPortAppsDeep(t *testing.T) {
	st, rt, c := nappingApp(t)
	port := 8080
	st.svc.HostPort = &port
	reconcileOK(t, c)
	if rt.pauses != 0 || len(rt.containers) != 0 {
		t.Fatalf("pauses = %d, containers = %d", rt.pauses, len(rt.containers))
	}
}
