package store

import (
	"context"
	"testing"
	"time"
)

func TestFinishDoesNotOverwriteReapedAttempt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "cut", Image: "cut:new"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ id, app, image, want string }{
		{"att_stall", "stall", "stall:new", DeployAttemptStatusFailed},
		{"att_cut", "cut", "cut:new", DeployAttemptStatusSucceeded},
	} {
		a := DeployAttempt{ID: c.id, ServiceName: c.app, Image: c.image, Source: DeployAttemptSourceManual, Status: DeployAttemptStatusRunning, StartedAt: time.Now()}
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
		if _, moved, err := db.ReapDeployAttempt(ctx, a, DeployReasonStalled, time.Now()); err != nil || !moved {
			t.Fatalf("reap %s = %v, %v", c.id, moved, err)
		}
		late := DeployAttemptStatusSucceeded
		if c.want == late {
			late = DeployAttemptStatusFailed
		}
		if err := db.FinishDeployAttempt(ctx, c.id, late, time.Now(), "late"); err != nil {
			t.Fatal(err)
		}
		if got, _ := db.GetDeployAttempt(ctx, c.id); got.Status != c.want {
			t.Fatalf("%s = %s, want %s", c.id, got.Status, c.want)
		}
	}
}
