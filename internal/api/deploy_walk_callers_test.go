package api

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// The match sits older than several pages, so every caller has to page to it without a full read.
func TestDeployWalkCallersFindOldAttempts(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	svc := store.DesiredService{Name: "web", Image: "img:new", Port: 3000}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Add(-100 * time.Hour).Truncate(time.Second)
	save := func(a store.DeployAttempt) {
		t.Helper()
		a.ServiceName, a.Source = "web", store.DeployAttemptSourceImage
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	save(store.DeployAttempt{ID: "dep_old", Image: "img:old", ImageDigest: "sha256:old", Status: store.DeployAttemptStatusSucceeded, StartedAt: base})
	save(store.DeployAttempt{ID: "dep_serving", Image: "img:new", ImageDigest: "sha256:new", DigestReason: store.DigestReasonResolved, Status: store.DeployAttemptStatusSucceeded, StartedAt: base.Add(time.Hour)})
	for i := 2; i < 50; i++ {
		save(store.DeployAttempt{ID: fmt.Sprintf("dep_%02d", i), Image: "img:new", Status: store.DeployAttemptStatusFailed, StartedAt: base.Add(time.Duration(i) * time.Hour)})
	}
	counter := &countingAttempts{DB: db}
	rt.deployAttempts = counter

	if !rt.ranBefore(ctx, "web", "sha256:old") {
		t.Error("ranBefore missed an old succeeded digest")
	}
	if got := rt.servingDigest(ctx, svc); got != "sha256:new" {
		t.Errorf("servingDigest = %q", got)
	}
	if !rt.pinnedFromTag(ctx, "web", "img:new") {
		t.Error("pinnedFromTag missed an old resolved attempt")
	}
	if id, _, err := rt.rollbackTargetFor(ctx, "web", "dep_49"); err != nil || id != "dep_old" {
		t.Errorf("rollbackTargetFor = %q, %v", id, err)
	}
	if target, err := rt.bulkRollbackTarget(ctx, svc); err != nil || target == nil || target.ID != "dep_old" {
		t.Errorf("bulkRollbackTarget = %+v, %v", target, err)
	}
	if !rt.succeededBefore(ctx, "web", "dep_49") {
		t.Error("succeededBefore missed an old success")
	}
	if got := rt.deployMarkersSince(ctx, "web", base.Add(40*time.Hour)); len(got) != 10 {
		t.Errorf("markers = %d, want 10", len(got))
	}
	held := store.DeployAttempt{ID: "dep_45", ServiceName: "web", StartedAt: base.Add(45 * time.Hour)}
	if newer, err := rt.hasNewerDeploy(ctx, held); err != nil || newer {
		t.Errorf("failed newer attempts supersede nothing: %v, %v", newer, err)
	}
	held = store.DeployAttempt{ID: "dep_held", ServiceName: "web", StartedAt: base.Add(30 * time.Minute)}
	if newer, err := rt.hasNewerDeploy(ctx, held); err != nil || !newer {
		t.Errorf("an old newer success must supersede: %v, %v", newer, err)
	}
	if running, err := rt.appDeployRunning(ctx, "web"); err != nil || running {
		t.Errorf("appDeployRunning = %v, %v", running, err)
	}
	save(store.DeployAttempt{ID: "dep_switch", Image: "img:other", Status: store.DeployAttemptStatusSucceeded, StartedAt: base.Add(60 * time.Hour)})
	save(store.DeployAttempt{ID: "dep_repin", Image: "img:new", DigestReason: store.DigestReasonPinned, Status: store.DeployAttemptStatusSucceeded, StartedAt: base.Add(61 * time.Hour)})
	if rt.pinnedFromTag(ctx, "web", "img:new") {
		t.Error("a pin the operator named after a switch must stay")
	}
	if n := counter.full.Load(); n != 0 {
		t.Errorf("full history reads = %d", n)
	}
}
