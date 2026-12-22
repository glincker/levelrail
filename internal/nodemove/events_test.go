package nodemove

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
)

func TestMoveEvent_OnceEach(t *testing.T) {
	tests := []struct {
		name   string
		setup  func(*fakeExec)
		cancel bool
		want   []string
	}{
		{name: "finished", want: []string{eventtypes.MoveStarted, eventtypes.MoveFinished}},
		{name: "rolled back", setup: func(f *fakeExec) { f.readyAt["app/web"] = -1 }, want: []string{eventtypes.MoveStarted, eventtypes.MoveRolledBack}},
		{name: "canceled", cancel: true, want: []string{eventtypes.MoveStarted, eventtypes.MoveCanceled}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeExec()
			if tt.setup != nil {
				tt.setup(f)
			}
			s := openStore(t)
			c := &clock{t: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)}
			var got []string
			r := newRunner(s, f, c, WithNotify(func(e Event) { got = append(got, e.Type) }))
			m, err := r.Start(context.Background(), Request{Kind: "app", Resource: "web", FromNodeID: "a", ToNodeID: "b"})
			if err != nil {
				t.Fatal(err)
			}
			if tt.cancel {
				for range 2 {
					if _, err := r.Cancel(context.Background(), m.ID); err != nil {
						t.Fatal(err)
					}
				}
			}
			runUntilDone(t, r, s, m.ID, c)
			if _, err := r.Advance(context.Background(), m.ID); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("events = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMoveEvent_DrainOnceEach(t *testing.T) {
	s := openStore(t)
	f := newFakeExec()
	f.placement["app/web"] = "a"
	p := &fakePlanner{exec: f, cordoned: map[string]bool{}, resources: []Resource{{Kind: "app", Name: "web"}}}
	c := &clock{t: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)}
	got := map[string]int{}
	r := newRunner(s, f, c, WithDrainPlanner(p), WithNotify(func(e Event) { got[e.Type]++ }))
	if _, err := r.StartDrain(context.Background(), "a", ""); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		r.Tick(context.Background())
		c.t = c.t.Add(10 * time.Second)
	}
	want := map[string]int{eventtypes.DrainStarted: 1, eventtypes.MoveStarted: 1, eventtypes.MoveFinished: 1, eventtypes.DrainFinished: 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
}
