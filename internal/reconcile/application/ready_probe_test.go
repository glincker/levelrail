package application

import (
	"testing"
	"time"
)

func TestReadinessDelay_ShortThenNormal(t *testing.T) {
	const normal = 2 * time.Second
	c := &Controller{serviceName: "web", pendingReady: NewPendingReadiness(), readinessRequeue: normal}
	for _, tc := range []struct {
		name     string
		first    string
		age      time.Duration
		min, max time.Duration
	}{
		{"just started", "", 0, defaultReadinessFirstRequeue, defaultReadinessFirstRequeue},
		{"grows with age", "", time.Second, time.Second, normal - time.Millisecond},
		{"settles at normal", "", time.Minute, normal, normal},
		{"env sets the first delay", "50ms", 0, 50 * time.Millisecond, 50 * time.Millisecond},
		{"first at or above normal is fixed", "1h", 0, normal, normal},
		{"invalid env uses the default", "soon", 0, defaultReadinessFirstRequeue, defaultReadinessFirstRequeue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvReadinessFirstRequeue, tc.first)
			c.pendingReady.put("web", "web-a", pendingCandidate{firstSeen: time.Now().Add(-tc.age)})
			if got := c.readinessDelay("web-a"); got < tc.min || got > tc.max {
				t.Fatalf("delay = %s, want between %s and %s", got, tc.min, tc.max)
			}
		})
	}
	if got := c.readinessDelay("web-unknown"); got != normal {
		t.Fatalf("untracked target delay = %s, want %s", got, normal)
	}
}

// Probing sooner must not change when a never-ready release is failed.
func TestReadinessDelay_NeverReadyKeepsBudget(t *testing.T) {
	const budget = 300 * time.Millisecond
	t.Setenv(EnvReadinessFirstRequeue, "10ms")
	srv := healthyAfter(time.Hour)
	defer srv.Close()
	rt := newFakeRuntime(serverPort(t, srv))
	rt.seed(replicaContainerName("web", "img:v1", "", 0), true)
	st := &fakeStore{svc: requeueDesired("img:v2", budget)}
	tr := NewPendingReadiness()

	began := time.Now()
	for {
		res, err := New("web", st, rt, WithReadinessRequeue(tr, 2*time.Second)).Reconcile(t.Context())
		if conditionOf(t, res).Reason != reasonReadinessPending {
			if err == nil || time.Since(began) < budget {
				t.Fatalf("settled after %s with %v, want a failure once the %s budget ran out", time.Since(began), err, budget)
			}
			return
		}
		if res.RequeueAfter >= 2*time.Second {
			t.Fatalf("requeue = %s, want a short first delay", res.RequeueAfter)
		}
		if time.Since(began) > 10*budget {
			t.Fatal("candidate still pending far past its budget")
		}
		time.Sleep(res.RequeueAfter)
	}
}
