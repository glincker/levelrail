package application

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestCheckUnsettled_UnresolvedTargetWaitsForTheBudget(t *testing.T) {
	for _, tc := range []struct {
		name string
		age  time.Duration
		want string
	}{
		{name: "inside the budget", want: "has not passed its readiness check yet"},
		{name: "past the budget", age: time.Hour, want: "readiness probe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// No published port, so the probe target cannot be resolved.
			rt := newFakeRuntime(0)
			target := replicaContainerName("web", "img:v2", "", 0)
			rt.seed(target, true)
			state := rt.containers[target]
			state.Created = time.Now().Add(-tc.age)
			st := &recordStore{
				historyStore: &historyStore{fakeStore: fakeStore{svc: requeueDesired("img:v2", time.Minute)}},
				records:      []store.ReleasedContainer{{ContainerID: "old", ServiceName: "web"}},
			}
			c := New("web", st, rt, WithReadinessRequeue(NewPendingReadiness(), requeueDelay))

			out, done, err := c.checkUnsettled(context.Background(), target, state, st.svc)
			if !done || out.pending || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("done=%v pending=%v err=%v, want %q", done, out.pending, err, tc.want)
			}
		})
	}
}
