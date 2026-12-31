package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

type pagedOnlyAttempts struct{ *store.DB }

func (pagedOnlyAttempts) ListDeployAttempts(context.Context, string) ([]store.DeployAttempt, error) {
	return nil, errors.New("whole history read")
}

func TestPinBuiltImagesPagesToTheNewestLocalBuild(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	start := time.Now().Add(-time.Hour)
	for i := 0; i <= deployAttemptWalkPage+1; i++ {
		id, err := store.NewDeployAttemptID()
		if err != nil {
			t.Fatal(err)
		}
		a := store.DeployAttempt{
			ID: id, ServiceName: "web", Image: "web:other", Source: store.DeployAttemptSourceManual,
			Status: store.DeployAttemptStatusSucceeded, StartedAt: start.Add(time.Duration(i) * time.Second),
		}
		if i == 0 {
			a.Image, a.ImageDigest, a.DigestReason = "web:built", "sha256:abc", store.DigestReasonLocalBuild
		}
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	rt.deployAttempts = pagedOnlyAttempts{db}

	got, err := rt.pinBuiltImages(ctx, []store.DesiredService{{Name: "web", Image: "web:built"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got["web"].LocalID != "sha256:abc" {
		t.Fatalf("resolution = %+v", got["web"])
	}
}

type batchOnlyRules struct{ *alerting.DB }

func (batchOnlyRules) ListRulesForResource(context.Context, string) ([]alerting.Rule, error) {
	return nil, errors.New("per app read")
}

func TestCountAlertRulesReadsAllAppsAtOnce(t *testing.T) {
	rt, db, adb := newTestRouterWithAlerting(t)
	ctx := context.Background()
	for _, name := range []string{"a", "b"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	rule := alerting.Rule{ID: "r1", Name: "b restarts", Kind: alerting.KindCrashloop, ResourceID: resourceIDForApp("b"), RestartCountThreshold: 3, RestartWindow: time.Minute}
	if err := adb.SaveRule(ctx, rule); err != nil {
		t.Fatal(err)
	}
	rt.alertRules = batchOnlyRules{adb}
	if got := rt.countAlertRules(ctx); got != 1 {
		t.Fatalf("count = %d, want 1", got)
	}
}
