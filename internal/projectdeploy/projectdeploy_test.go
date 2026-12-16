package projectdeploy

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/startorder"
)

type fakeExec struct {
	calls      []string
	failHealth string
}

func (f *fakeExec) Deploy(_ context.Context, n string) error {
	f.calls = append(f.calls, "deploy:"+n)
	return nil
}

func (f *fakeExec) Rollback(_ context.Context, n string) error {
	f.calls = append(f.calls, "rollback:"+n)
	return nil
}

func (f *fakeExec) WaitHealthy(_ context.Context, r startorder.Ref, _ time.Duration) error {
	if r.Name == f.failHealth {
		return errors.New("unhealthy")
	}
	return nil
}

func TestFailingMiddleServiceRollsBackFirstOnly(t *testing.T) {
	a, b, c := startorder.App("a"), startorder.App("b"), startorder.App("c")
	g := startorder.Graph{b: {a}, c: {b}}
	steps, err := Order([]startorder.Ref{c, a, b}, g, ActionDeploy)
	if err != nil {
		t.Fatal(err)
	}
	ex := &fakeExec{failHealth: "b"}
	res := Run(context.Background(), steps, ActionDeploy, ex, time.Second)
	want := []string{"deploy:a", "deploy:b", "rollback:a"}
	if !slices.Equal(ex.calls, want) {
		t.Fatalf("calls = %v, want %v", ex.calls, want)
	}
	if res.OK || res.Failed != "app:b" || !slices.Equal(res.RolledBack, []string{"app:a"}) {
		t.Fatalf("result = %+v", res)
	}
}

func TestOrderReportsCycle(t *testing.T) {
	a, b := startorder.App("a"), startorder.App("b")
	_, err := Order([]startorder.Ref{a, b}, startorder.Graph{a: {b}, b: {a}}, ActionDeploy)
	if !errors.Is(err, startorder.ErrCycle) {
		t.Fatalf("err = %v", err)
	}
}
