package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestSettingExpectationMet(t *testing.T) {
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	cur := runtimesettings.Setting{Value: json.RawMessage(`["a","b"]`), UpdatedAt: &at}
	cases := []struct {
		name string
		at   string
		val  string
		want bool
	}{
		{"none", "", "", true},
		{"same time", at.Format(time.RFC3339Nano), "", true},
		{"other time", at.Add(time.Second).Format(time.RFC3339Nano), "", false},
		{"same value", "", `["a", "b"]`, true},
		{"other value", "", `["a"]`, false},
		{"bad time", "nope", "", false},
	}
	for _, c := range cases {
		if got := settingExpectationMet(cur, c.at, json.RawMessage(c.val)); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	if settingExpectationMet(runtimesettings.Setting{Value: json.RawMessage(`1`)}, at.Format(time.RFC3339Nano), nil) {
		t.Error("a never-set setting must not match a time")
	}
}

func TestAnnotateMirrors(t *testing.T) {
	rows := []mirrorHealth{{Entry: "t-a", OK: false}, {Entry: "t-b", OK: true}, {Entry: "t-c", OK: true}}
	annotateMirrors(rows)
	annotateMirrors(rows)
	want := []string{"failed", "active", "standby"}
	for i, w := range want {
		if rows[i].FailoverState != w {
			t.Errorf("row %d state %q want %q", i, rows[i].FailoverState, w)
		}
	}
	if rows[0].ConsecutiveFailures != 2 || rows[1].ConsecutiveFailures != 0 || rows[1].LastServedAt == "" || rows[0].LastServedAt != "" {
		t.Errorf("history wrong: %+v", rows)
	}
}

type fakePromoteStore struct {
	fence uint64
	state string
	msg   string
}

func (f *fakePromoteStore) GetDatabaseFence(context.Context, string) (*store.DatabaseFence, error) {
	return &store.DatabaseFence{Epoch: f.fence}, nil
}
func (f *fakePromoteStore) OpenDatabasePromotion(context.Context, string) (*store.DatabasePromotion, error) {
	return nil, nil
}
func (f *fakePromoteStore) LatestDatabasePromotion(context.Context, string) (*store.DatabasePromotion, error) {
	return nil, nil
}
func (f *fakePromoteStore) MoveDatabasePromotion(_ context.Context, _, from, to, msg string) error {
	if f.state != from {
		return store.ErrDatabasePromotionState
	}
	f.state, f.msg = to, msg
	return nil
}

type fakePromoteDriver struct{ err error }

func (d fakePromoteDriver) PromoteReplica(context.Context, store.DatabasePromotion) error {
	return d.err
}

func TestRunDatabasePromotionStates(t *testing.T) {
	p := &store.DatabasePromotion{ID: "p1", Database: "orders", FenceEpoch: 3}
	rt := &Router{}
	ctx := context.Background()

	ok := &fakePromoteStore{fence: 3, state: store.DatabasePromotionRequested}
	rt.WithReplicaPromoteDriver(fakePromoteDriver{})
	if err := rt.runDatabasePromotion(ctx, ok, p); err != nil || ok.state != store.DatabasePromotionDone {
		t.Fatalf("done path: %v state %s", err, ok.state)
	}
	moved := &fakePromoteStore{fence: 4, state: store.DatabasePromotionRequested}
	if err := rt.runDatabasePromotion(ctx, moved, p); err == nil || moved.state != store.DatabasePromotionFailed {
		t.Fatalf("fence moved: %v state %s", err, moved.state)
	}
	failing := &fakePromoteStore{fence: 3, state: store.DatabasePromotionRequested}
	rt.WithReplicaPromoteDriver(nil)
	if err := rt.runDatabasePromotion(ctx, failing, p); !errors.Is(err, ErrReplicaPromoteNotImplemented) || failing.state != store.DatabasePromotionFailed || failing.msg == "" {
		t.Fatalf("not implemented: %v state %s", err, failing.state)
	}
}
