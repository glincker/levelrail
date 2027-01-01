package sincehealthy

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var t0 = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

func minute(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }

func TestBuildOrdersChangesSinceHealthyWithoutFreeText(t *testing.T) {
	res := Build(Input{
		App: "web", LastHealthy: t0, Now: minute(60),
		Events: Source[store.AppEvent]{Recorded: true, Rows: []store.AppEvent{
			{ID: "c", Kind: store.AppEventConfigChange, Keys: []string{"resources", "domains", "port"}, Title: "hunter2", Detail: "hunter2", CreatedAt: minute(20)},
			{ID: "e", Kind: store.AppEventEnvChange, Keys: []string{"API_URL"}, Detail: "hunter2", CreatedAt: minute(10)},
			{ID: "old", Kind: store.AppEventRestart, CreatedAt: minute(-5)},
		}},
		Env: Source[store.EnvChange]{Recorded: true, Rows: []store.EnvChange{{ID: 1, Key: "API_URL", Action: "changed", At: minute(10)}}},
		Restarts: Source[store.RestartEvent]{Recorded: true, Rows: []store.RestartEvent{
			{Container: "web-1", At: minute(31)}, {Container: "web-1", At: minute(30)},
		}},
	})
	var kinds []Kind
	for _, e := range res.Entries {
		kinds = append(kinds, e.Kind)
	}
	want := []Kind{KindEnv, KindLimits, KindDomain, KindConfig, KindRestart}
	slices.Sort(kinds[1:4])
	slices.Sort(want[1:4])
	if !slices.Equal(kinds, want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
	if got := res.Entries[4].Count; got != 2 {
		t.Errorf("restart count = %d, want 2", got)
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "hunter2") {
		t.Errorf("free text leaked: %s", b)
	}
}

func TestBuildAnchorAndNotes(t *testing.T) {
	done := minute(5)
	res := Build(Input{
		App: "web", Now: minute(60),
		Deploys: Source[store.DeployAttempt]{Recorded: true, Rows: []store.DeployAttempt{
			{ID: "d", Status: store.DeployAttemptStatusSucceeded, StartedAt: t0, FinishedAt: &done},
		}},
		Env: Source[store.EnvChange]{Recorded: true, Limit: 1, Rows: []store.EnvChange{{Key: "A", At: minute(50)}}},
	})
	if res.Basis != BasisDeploy || !res.Since.Equal(done) || len(res.Entries) != 2 {
		t.Fatalf("basis %s since %s entries %d", res.Basis, res.Since, len(res.Entries))
	}
	for _, n := range []Note{{SourceEnv, StateTrimmed}, {SourceDatabases, StateNotRecorded}} {
		if !slices.Contains(res.Notes, n) {
			t.Errorf("missing note %v in %v", n, res.Notes)
		}
	}
}
