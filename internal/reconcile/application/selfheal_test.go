package application

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

const healRef = "nginx:latest@sha256:new"

func healEvents(st *eventFakeStore, reason string) int {
	n := 0
	for _, e := range st.events {
		if e.Kind == store.AppEventSelfHeal && len(e.Detail) >= len(reason) && e.Detail[:len(reason)] == reason {
			n++
		}
	}
	return n
}

func healSetup(t *testing.T, off bool) (*digestRuntime, *eventFakeStore, *provenRecorder, string) {
	t.Helper()
	rt := newDigestRuntime(map[string]string{healRef: "sha256:cfgnew"})
	desired := &store.DesiredService{Name: "web", Image: healRef, Port: 80}
	if off {
		desired.Health = &store.ServiceHealth{SelfHealOff: true}
	}
	st := &eventFakeStore{fakeStore: fakeStore{svc: desired}}
	rec := &provenRecorder{proven: staticFingerprint("sha256:cfgnew", desired) + "/resolved"}
	return rt, st, rec, ContainerName("web", NameImage(*desired), "")
}

func TestSelfHeal_ImageDriftRecreatedOnceThenStable(t *testing.T) {
	rt, st, rec, target := healSetup(t, false)
	rt.seedRunning(target, "sha256:cfgold", time.Now())
	c := New("web", st, rt, WithGateRecorder(rec))

	for pass := 0; pass < 2; pass++ {
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("pass %d: %v", pass, err)
		}
	}
	if got := healEvents(st, healImageDrift); got != 1 {
		t.Fatalf("image_drift events = %d, want 1 (%+v)", got, st.events)
	}
	if got := rt.containers[target].ImageID; got != "sha256:cfgnew" {
		t.Fatalf("container runs %s, want the deployed image", got)
	}
}

func TestSelfHeal_MovedTagDoesNotLoop(t *testing.T) {
	rt, st, rec, target := healSetup(t, false)
	rt.stuckID = "sha256:cfgold"
	rt.seedRunning(target, "sha256:cfgold", time.Now())
	c := New("web", st, rt, WithGateRecorder(rec))

	var last reconcile.Result
	for pass := 0; pass < 3; pass++ {
		last, _ = c.Reconcile(context.Background())
	}
	if got := healEvents(st, healImageDrift); got != 1 {
		t.Fatalf("image_drift events = %d, want 1: a moved tag must not recreate every pass", got)
	}
	if cond := conditionOf(t, last); cond.Reason != "ImageDigestMismatch" {
		t.Fatalf("condition = %+v, want the mismatch kept", cond)
	}
}

func TestSelfHeal_UnpinnedTagIsLeftAlone(t *testing.T) {
	rt := newDigestRuntime(map[string]string{"nginx:latest": "sha256:moved"})
	desired := &store.DesiredService{Name: "web", Image: "nginx:latest", Port: 80}
	st := &eventFakeStore{fakeStore: fakeStore{svc: desired}}
	rt.seedRunning(ContainerName("web", NameImage(*desired), ""), "sha256:old", time.Now())
	if _, err := New("web", st, rt).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.events) != 0 {
		t.Fatalf("events = %+v, want none for an unverifiable tag", st.events)
	}
}

func TestSelfHeal_MissingAndStoppedContainersWriteEvents(t *testing.T) {
	rt, st, rec, target := healSetup(t, false)
	c := New("web", st, rt, WithGateRecorder(rec))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := healEvents(st, healContainerMissing); got != 1 {
		t.Fatalf("container_missing events = %d, want 1 (%+v)", got, st.events)
	}

	rt2, st2, rec2, target2 := healSetup(t, false)
	rt2.seedRunning(target2, "sha256:cfgnew", time.Now())
	rt2.mu.Lock()
	rt2.containers[target2].Running = false
	rt2.mu.Unlock()
	if _, err := New("web", st2, rt2, WithGateRecorder(rec2)).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := healEvents(st2, healContainerStopped); got != 1 {
		t.Fatalf("container_stopped events = %d, want 1 (%+v)", got, st2.events)
	}
	_ = target
}

func TestSelfHeal_FirstDeployWritesNoEvent(t *testing.T) {
	rt, st, _, _ := healSetup(t, false)
	if _, err := New("web", st, rt, WithGateRecorder(&provenRecorder{})).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.events) != 0 {
		t.Fatalf("events = %+v, want none on a first deploy", st.events)
	}
}

func TestSelfHeal_OptOutLeavesContainersAloneWithOneEvent(t *testing.T) {
	rt, st, rec, target := healSetup(t, true)
	rt.seedRunning(target, "sha256:cfgnew", time.Now())
	rt.mu.Lock()
	rt.containers[target].Running = false
	rt.mu.Unlock()
	c := New("web", st, rt, WithGateRecorder(rec))

	var last reconcile.Result
	for pass := 0; pass < 3; pass++ {
		last, _ = c.Reconcile(context.Background())
	}
	if cond := conditionOf(t, last); cond.Reason != reasonDriftRepairDisabled {
		t.Fatalf("condition = %+v, want %s", cond, reasonDriftRepairDisabled)
	}
	rt.mu.Lock()
	running := rt.containers[target].Running
	rt.mu.Unlock()
	if running {
		t.Fatal("the stopped container was restarted although self-heal is off")
	}
	if len(st.events) != 1 {
		t.Fatalf("events = %+v, want exactly one on the transition", st.events)
	}
}

func TestSelfHeal_OptOutKeepsDriftedImage(t *testing.T) {
	rt, st, rec, target := healSetup(t, true)
	rt.seedRunning(target, "sha256:cfgold", time.Now())
	result, _ := New("web", st, rt, WithGateRecorder(rec)).Reconcile(context.Background())
	if cond := conditionOf(t, result); cond.Reason != reasonDriftRepairDisabled {
		t.Fatalf("condition = %+v, want %s", cond, reasonDriftRepairDisabled)
	}
	if got := rt.containers[target].ImageID; got != "sha256:cfgold" {
		t.Fatalf("container was recreated onto %s although self-heal is off", got)
	}
}
