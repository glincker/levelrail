package api

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestCompareStatements(t *testing.T) {
	t.Parallel()
	rules := statementRules{minCalls: 10, slowerPercent: 150, minDeltaMs: 5}
	base := store.StatementSnapshot{Statements: []store.StatementCounter{
		{ID: "slow", Calls: 100, TotalMS: 1000}, {ID: "same", Calls: 100, TotalMS: 1000}, {ID: "rare", Calls: 100, TotalMS: 1000},
	}}
	end := store.StatementSnapshot{Statements: []store.StatementCounter{
		{ID: "slow", Calls: 200, TotalMS: 6000}, {ID: "same", Calls: 200, TotalMS: 2000}, {ID: "rare", Calls: 105, TotalMS: 9000},
		{ID: "new", Calls: 20, TotalMS: 40},
	}}
	got, compared, reset := compareStatements(base, end, rules)
	if reset || compared != 3 || len(got) != 2 || got[0].ID != "slow" || got[0].Change != queriesSlower || *got[0].BeforeMeanMs != 10 || got[1].Change != queriesNew {
		t.Fatalf("got %+v compared=%d reset=%v", got, compared, reset)
	}
	base.Truncated = true
	if got, _, _ := compareStatements(base, end, rules); len(got) != 1 {
		t.Errorf("a cut snapshot claims no new statement: %+v", got)
	}
	if _, _, reset := compareStatements(end, base, rules); !reset {
		t.Error("counters going backwards are a reset")
	}
}

// noCountersRuntime answers like a Postgres without pg_stat_statements.
type noCountersRuntime struct{ docker.Runtime }

func (noCountersRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return &docker.ContainerState{ID: "c1", Running: true}, nil
}

func (noCountersRuntime) ExecWithInput(context.Context, string, []string, io.Reader) (io.ReadCloser, error) {
	return nil, errors.New("relation pg_stat_statements does not exist")
}

// failingSnapshotStore refuses to save the snapshots of one app.
type failingSnapshotStore struct {
	*store.DB
	bad   string
	mu    sync.Mutex
	saved []string
}

func (s *failingSnapshotStore) NewestDeployAttemptIDs(_ context.Context, apps []string) (map[string]string, error) {
	out := map[string]string{}
	for _, a := range apps {
		out[a] = "dep_" + a
	}
	return out, nil
}

func (s *failingSnapshotStore) GetDeployAttempt(_ context.Context, id string) (*store.DeployAttempt, error) {
	return &store.DeployAttempt{ID: id, StartedAt: time.Now()}, nil
}

func (s *failingSnapshotStore) SaveStatementSnapshot(_ context.Context, snap store.StatementSnapshot, _ int) error {
	if snap.App == s.bad {
		return errors.New("disk full")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = append(s.saved, snap.App+"/"+snap.Database)
	return nil
}

func TestSampleDeployQueries_OneAppCannotHoldBackTheOthers(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"a", "b", "c"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{
			Name: app, Image: "img:v1", Port: 3000,
			DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "pg", Field: "url"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	rt.execRuntime = func(string) (docker.Runtime, error) { return noCountersRuntime{}, nil }
	ss := &failingSnapshotStore{DB: db, bad: "a"}
	if err := rt.sampleDeployQueries(ctx, ss, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(ss.saved) != 2 {
		t.Errorf("saved = %v, want the two other apps", ss.saved)
	}
}
