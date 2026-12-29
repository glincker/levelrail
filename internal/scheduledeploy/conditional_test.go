package scheduledeploy

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeConditional struct {
	why      map[string]string
	finished map[string]string
}

func (f *fakeConditional) ListPendingConditionalPromotions(context.Context) ([]store.ConditionalPromotion, error) {
	return []store.ConditionalPromotion{{Deploy: store.ScheduledDeploy{ID: "ok"}}, {Deploy: store.ScheduledDeploy{ID: "bad"}}}, nil
}

func (f *fakeConditional) ClaimScheduledDeploy(context.Context, string, time.Time, time.Time) error {
	return nil
}

func (f *fakeConditional) FinishScheduledDeploy(_ context.Context, id, _, reason, _ string, _ time.Time) error {
	f.finished[id] = reason
	return nil
}

func (f *fakeConditional) CheckPromotionCondition(_ context.Context, c store.ConditionalPromotion) (string, error) {
	return f.why[c.Deploy.ID], nil
}

func TestConditionalWatcherEndsOnlyFailedConditions(t *testing.T) {
	f := &fakeConditional{why: map[string]string{"bad": "source app is not healthy"}, finished: map[string]string{}}
	if err := (&ConditionalWatcher{Store: f, Check: f}).Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.finished) != 1 || f.finished["bad"] != "condition failed: source app is not healthy" {
		t.Errorf("finished = %v", f.finished)
	}
}
