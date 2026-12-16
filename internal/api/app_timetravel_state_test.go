package api

import (
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/configrev"
	"github.com/glincker/levelrail/internal/store"
)

func ttTestRev(t *testing.T, n int, at time.Time, svc store.DesiredService) store.AppConfigRevision {
	t.Helper()
	snap, err := configrev.Marshal(configrev.Capture(svc))
	if err != nil {
		t.Fatal(err)
	}
	return store.AppConfigRevision{App: "web", N: n, At: at, Actor: "owner", Snapshot: snap}
}

func TestTimeTravelAtBetweenRevisionsAndDiff(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	v1 := store.DesiredService{Name: "web", Replicas: 1, Env: map[string]string{"MODE": "a"}, Domains: []string{"a.example.com"}}
	v2 := store.DesiredService{Name: "web", Replicas: 3, Env: map[string]string{"MODE": "b", "EXTRA": "x"}, Domains: []string{"a.example.com"}}
	revs := []store.AppConfigRevision{ttTestRev(t, 1, t0, v1), ttTestRev(t, 2, t0.Add(2*time.Hour), v2)}
	attempts := []store.DeployAttempt{
		{ID: "d1", Image: "app:1", CommitSHA: "aaa", Status: store.DeployAttemptStatusSucceeded, StartedAt: t0.Add(time.Minute)},
		{ID: "d2", Image: "app:2", CommitSHA: "bbb", Status: store.DeployAttemptStatusSucceeded, StartedAt: t0.Add(3 * time.Hour)},
		{ID: "d3", Image: "app:bad", Status: store.DeployAttemptStatusFailed, StartedAt: t0.Add(30 * time.Minute)},
	}

	mid, err := ttAt("web", revs, attempts, t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if mid.Revision.N != 1 || mid.Replicas != 1 || mid.Deploy == nil || mid.Deploy.ID != "d1" {
		t.Fatalf("mid state wrong: %+v", mid)
	}
	if len(mid.EnvKeys) != 1 || mid.EnvKeys[0] != "MODE" {
		t.Fatalf("env keys: %v", mid.EnvKeys)
	}

	now, err := ttAt("web", revs, attempts, t0.Add(4*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if now.Revision.N != 2 || now.Deploy.ID != "d2" {
		t.Fatalf("now state wrong: %+v", now)
	}
	d := ttCompare(mid, now)
	kinds := map[string]bool{}
	for _, c := range d.Changes {
		kinds[c.Kind] = true
	}
	if !kinds[configrev.KindScale] || !kinds[configrev.KindEnv] || !kinds["deploy"] {
		t.Fatalf("diff kinds: %+v", d.Changes)
	}

	if _, err := ttAt("web", revs, attempts, t0.Add(-time.Hour)); !errors.Is(err, errNoHistory) {
		t.Fatalf("before history: %v", err)
	}
}
