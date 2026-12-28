package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

func TestReleaseGroupRollbackPassesTheDeployGates(t *testing.T) {
	const path = "/api/v1/release-groups/both/runs/run1/rollback"
	for name, tc := range map[string]struct {
		setup func(t *testing.T, rt *Router, db *store.DB, cookie *http.Cookie)
		want  string
	}{
		"protected environment": {func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			seedProtectedDeployFixture(t, db)
		}, "protected environment"},
		"freeze": {func(t *testing.T, rt *Router, _ *store.DB, cookie *http.Cookie) {
			if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/deploy-freeze", alwaysFrozen()); rec.Code != http.StatusOK {
				t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
			}
		}, "deploy freeze"},
		"newer image": {func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "nginx:3", Port: 80}); err != nil {
				t.Fatal(err)
			}
		}, "deployed again"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie := newSafetyRouter(t, nil)
			ctx := context.Background()
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:2", Port: 80}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveReleaseGroup(ctx, store.ReleaseGroup{Name: "both", Apps: []string{"web"}}); err != nil {
				t.Fatal(err)
			}
			steps := `[{"app":"web","image":"nginx:2","previous_image":"nginx:1","deployed_image":"nginx:2","status":"` + deploy.GroupHealthy + `"}]`
			if err := db.SaveReleaseGroupRun(ctx, store.ReleaseGroupRun{ID: "run1", Group: "both", Status: "succeeded", Steps: steps, CreatedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			tc.setup(t, rt, db, cookie)
			before, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			rec := apiDo(t, rt, cookie, http.MethodPost, path, `{"confirm":"both"}`)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("rollback = %d %s", rec.Code, rec.Body.String())
			}
			if after, err := db.GetDesiredService(ctx, "web"); err != nil || after.Image != before.Image {
				t.Fatalf("image = %v, %v", after, err)
			}
		})
	}
}
