package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/imagelife"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

type failingAttempts struct{ DeployAttemptStore }

func (failingAttempts) ListDeployAttempts(context.Context, string) ([]store.DeployAttempt, error) {
	return nil, errors.New("db down")
}

func TestProvenanceVerdictFailsClosedWhenAttemptsUnreadable(t *testing.T) {
	rt := NewRouter(nil, testBrand(), openTestDB(t))
	rt.deployAttempts = failingAttempts{}
	set := policy.Set{policy.RuleProvenanceCommit: {Mode: policy.ModeEnforce}}
	v := rt.provenanceVerdict(context.Background(), set, store.DesiredService{Name: "a", Image: "r/a:1"})
	if v == nil || !v.Applicable || !v.LookupFailed {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestProvenancePeekNeverFetches(t *testing.T) {
	calls := 0
	s := &provenanceState{fetchFn: func(context.Context, string) (*imagelife.Provenance, error) {
		calls++
		return &imagelife.Provenance{Commit: "abc"}, nil
	}}
	if s.peek("r/a@sha256:x") != nil || calls != 0 {
		t.Fatal("peek fetched")
	}
	if _, err := s.lookup(context.Background(), "r/a@sha256:x", false, time.Minute); err != nil {
		t.Fatal(err)
	}
	if p := s.peek("r/a@sha256:x"); p == nil || p.Commit != "abc" || calls != 1 {
		t.Fatalf("peek after lookup = %+v calls=%d", p, calls)
	}
}

func TestProvenanceFailureCachedBriefly(t *testing.T) {
	calls := 0
	s := &provenanceState{fetchFn: func(context.Context, string) (*imagelife.Provenance, error) {
		calls++
		return nil, errors.New("registry down")
	}}
	for i := 0; i < 3; i++ {
		if _, err := s.lookup(context.Background(), "r/a@sha256:y", false, time.Minute); err == nil {
			t.Fatal("want error")
		}
	}
	if calls != 1 {
		t.Fatalf("fetches = %d, want 1", calls)
	}
}
