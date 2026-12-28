package models

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

type exitRuntime struct {
	*fakeRuntime
	exit docker.ExitState
}

func (r *exitRuntime) InspectExitState(context.Context, string) (*docker.ExitState, error) {
	cp := r.exit
	return &cp, nil
}

func TestController_Reconcile_CrashingEngineShowsError(t *testing.T) {
	st := &fakeStore{model: testModel()}
	rt := &exitRuntime{fakeRuntime: newFakeRuntime()}
	exits := NewEngineExits()
	reconcileOnce := func(phase Phase) string {
		t.Helper()
		c := New("chat", st, fakeNodes{info: goodNode}, rt, fakeProber{Status{Phase: phase}}, WithEngineExits(exits))
		res, err := c.Reconcile(context.Background())
		if err != nil {
			t.Fatalf("Reconcile: %v", err)
		}
		return reason(t, res).Reason
	}
	crash := func(at int64) {
		for _, c := range rt.containers {
			c.Running = false
		}
		rt.exit = docker.ExitState{ExitCode: 137, OOMKilled: true, FinishedAt: time.Unix(at, 0)}
	}

	reconcileOnce(PhaseLoading)
	crash(1)
	if got := reconcileOnce(PhaseLoading); got != "Starting" {
		t.Errorf("after one exit reason = %q, want Starting", got)
	}
	crash(2)
	if got := reconcileOnce(PhaseLoading); got != reasonEngineCrashing {
		t.Errorf("after two exits reason = %q, want %s", got, reasonEngineCrashing)
	}
	if got := reconcileOnce(PhaseLoading); got != reasonEngineCrashing {
		t.Errorf("while reloading reason = %q, want %s", got, reasonEngineCrashing)
	}
	if got := reconcileOnce(PhaseReady); got != "ModelLoaded" {
		t.Errorf("ready reason = %q, want ModelLoaded", got)
	}
	if got := reconcileOnce(PhaseLoading); got != "Loading" {
		t.Errorf("after recovery reason = %q, want Loading", got)
	}
}

func TestHTTPProber_OllamaPullHTTPErrorIsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/pull" {
			http.Error(w, "no space left", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"models":[]}`))
	}))
	defer srv.Close()

	p := NewHTTPProber()
	dial := strings.TrimPrefix(srv.URL, "http://")
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := p.Probe(context.Background(), EngineOllama, dial, "llama3.1:8b")
		if got.Phase == PhaseFailed {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("status = %+v, want failed", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
