package application

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/startorder"
	"github.com/glincker/levelrail/internal/store"
)

type fakeStartAfter struct {
	refs    []startorder.Ref
	pending []string
}

func (f *fakeStartAfter) Refs(context.Context, string) ([]startorder.Ref, error) {
	return f.refs, nil
}

func (f *fakeStartAfter) Pending(context.Context, []startorder.Ref) ([]string, error) {
	return f.pending, nil
}

func TestController_StartAfter_HoldsColdStartUntilReadyOrLimit(t *testing.T) {
	for name, release := range map[string]func(*fakeStartAfter, *time.Time){
		"dependency ready": func(f *fakeStartAfter, _ *time.Time) { f.pending = nil },
		"limit passed":     func(_ *fakeStartAfter, now *time.Time) { *now = now.Add(2 * time.Minute) },
	} {
		t.Run(name, func(t *testing.T) {
			backend := alwaysHealthy()
			defer backend.Close()
			rt := newFakeRuntime(serverPort(t, backend))
			dep := &fakeStartAfter{refs: []startorder.Ref{startorder.Database("main")}, pending: []string{"database:main (missing)"}}
			now := time.Unix(1000, 0)
			c := New("web", &fakeStore{svc: &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}}, rt,
				WithStartAfter(dep, func(context.Context) time.Duration { return time.Minute }))
			c.now = func() time.Time { return now }

			res, err := c.Reconcile(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if cond := conditionOf(t, res); cond.Reason != reasonWaitingForStartAfter || rt.createCalls != 0 {
				t.Fatalf("condition = %+v, creates = %d, want a held start", cond, rt.createCalls)
			}
			release(dep, &now)
			res, err = c.Reconcile(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if cond := conditionOf(t, res); cond.Status != reconcile.ConditionTrue {
				t.Fatalf("condition = %+v, want Ready", cond)
			}
			// A running app is never held again, whatever its dependency does.
			dep.pending = []string{"database:main (stopped)"}
			res, err = c.Reconcile(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if cond := conditionOf(t, res); cond.Status != reconcile.ConditionTrue {
				t.Errorf("condition = %+v, want a running app left alone", cond)
			}
		})
	}
}

func TestController_StartAfter_RestartPolicy(t *testing.T) {
	dep := &fakeStartAfter{}
	c := New("web", &fakeStore{}, newFakeRuntime(0),
		WithRestartPolicy(func(context.Context) string { return "unless-stopped" }),
		WithStartAfter(dep, func(context.Context) time.Duration { return time.Minute }))
	desired := &store.DesiredService{Name: "web"}
	if got := c.restartPolicyFor(context.Background(), desired); got != "unless-stopped" {
		t.Errorf("without start-after = %q", got)
	}
	dep.refs = []startorder.Ref{startorder.App("api")}
	if got := c.restartPolicyFor(context.Background(), desired); got != "no" {
		t.Errorf("with start-after = %q, want no", got)
	}
}

type resolverStore struct {
	services []store.DesiredService
	db       *store.DesiredDatabase
}

func (s resolverStore) GetStartAfter(context.Context, string) ([]startorder.Ref, error) {
	return nil, nil
}

func (s resolverStore) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return s.services, nil
}

func (s resolverStore) GetDesiredDatabase(_ context.Context, name string) (*store.DesiredDatabase, error) {
	if s.db != nil && s.db.Name == name {
		return s.db, nil
	}
	return nil, store.ErrDatabaseNotFound
}

type readyConditions map[string]bool

func (r readyConditions) GetConditions(_ context.Context, name string) ([]reconcile.Condition, error) {
	if !r[name] {
		return nil, nil
	}
	return []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue}}, nil
}

func TestStartAfterResolver_Pending(t *testing.T) {
	rt := newFakeRuntime(0)
	rt.seed("db-main", true)
	rt.seed(replicaContainerName("api", "img", "", 0), false)
	r := StartAfterResolver{
		Store: resolverStore{
			services: []store.DesiredService{{Name: "api"}, {Name: "off", Suspended: true}},
			db:       &store.DesiredDatabase{Name: "main"},
		},
		Conditions:         readyConditions{"database/main": true, ControllerName("api"): true},
		Runtime:            func(string) (docker.Runtime, error) { return rt, nil },
		DatabaseController: func(n string) string { return "database/" + n },
		DatabaseContainer:  func(n string) string { return "db-" + n },
		Expand:             store.ExpandStartRefs,
	}
	got, err := r.Pending(context.Background(), []startorder.Ref{
		startorder.Database("main"), startorder.App("api"), startorder.App("off"), startorder.App("gone"),
	})
	if err != nil {
		t.Fatal(err)
	}
	// api has a stale stored Ready but its container is stopped, as after a reboot.
	want := []string{"app:api (not running)", "app:off (stopped)", "app:gone (missing)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Pending = %v, want %v", got, want)
	}
}
