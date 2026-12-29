package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// A restart or a failed restore leaves a member on the new image, so rolling the run back includes it.
func TestReleaseGroupRollbackRestoresUnfinishedMembers(t *testing.T) {
	for name, step := range map[string]string{
		"cut short by a restart": `"status":"` + deploy.GroupDeploying + `"`,
		"restore failed":         `"status":"` + deploy.GroupFailed + `","deployed_image":"nginx:2"`,
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie := newSafetyRouter(t, nil)
			ctx := context.Background()
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:2", Port: 80}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveReleaseGroup(ctx, store.ReleaseGroup{Name: "both", Apps: []string{"web"}, HealthTimeoutSeconds: 1}); err != nil {
				t.Fatal(err)
			}
			steps := `[{"app":"web","image":"nginx:2","previous_image":"nginx:1",` + step + `}]`
			if err := db.SaveReleaseGroupRun(ctx, store.ReleaseGroupRun{ID: "run1", Group: "both", Status: deploy.GroupRunFailed, Steps: steps, CreatedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/release-groups/both/runs/run1/rollback", `{"confirm":"both"}`)
			if rec.Code != http.StatusAccepted {
				t.Fatalf("rollback = %d %s", rec.Code, rec.Body.String())
			}
			// The restore runs in the background; wait for it so the database outlives it.
			deadline := time.Now().Add(10 * time.Second)
			for {
				runs, err := db.ListReleaseGroupRuns(ctx, "both", 1)
				if err != nil {
					t.Fatal(err)
				}
				if len(runs) == 1 && !runs[0].FinishedAt.IsZero() && runs[0].ID != "run1" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("restore did not finish: %+v", runs)
				}
				time.Sleep(20 * time.Millisecond)
			}
			if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "nginx:1" {
				t.Fatalf("web = %+v, %v", svc, err)
			}
		})
	}
}
