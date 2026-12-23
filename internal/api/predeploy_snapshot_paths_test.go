package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// abortingSnapshots aborts the canary while the promotion's snapshot step runs.
type abortingSnapshots struct {
	PredeploySnapshotStore
	abort func()
}

func (a abortingSnapshots) GetPredeploySnapshotSettings(_ context.Context, _ string) (store.PredeploySnapshotSettings, error) {
	if a.abort != nil {
		a.abort()
	}
	return store.PredeploySnapshotSettings{Mode: store.PredeployModeOff}, nil
}

type unsavableSnapshots struct{ PredeploySnapshotStore }

func (unsavableSnapshots) SavePredeploySnapshot(context.Context, store.PredeploySnapshot) error {
	return errors.New("disk full")
}

func requireSnapshots(t *testing.T, rt *Router, db *store.DB) store.DesiredService {
	t.Helper()
	ctx := context.Background()
	svc := store.DesiredService{Name: "web", Image: "nginx:1", Port: 80, Volumes: []store.ServiceVolume{{Name: store.ServiceVolumeName("web", "data"), ContainerPath: "/data"}}}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if err := db.SetPredeploySnapshotSettings(ctx, "web", store.PredeploySnapshotSettings{Mode: store.PredeployModeRequire}); err != nil {
		t.Fatal(err)
	}
	rt.predeploySnapshots = db
	return svc
}

// Changing the image through the app settings, or calling a new image a rollback, is still a deploy.
func TestRequiredSnapshotCoversSettingsAndClaimedRollback(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: newDigest})
	requireSnapshots(t, rt, db)
	for name, c := range map[string]struct{ method, path, body string }{
		"settings":         {http.MethodPut, "/api/v1/apps/web", `{"image":"nginx:2"}`},
		"claimed rollback": {http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:1","rollback":true}`},
	} {
		if rec := serve(rt, authedRequest(t, cookie, c.method, c.path, c.body)); rec.Code != http.StatusConflict {
			t.Errorf("%s = %d %s, want 409", name, rec.Code, rec.Body)
		}
	}
	if got, _ := db.GetDesiredService(context.Background(), "web"); got.Image != "nginx:1" {
		t.Errorf("image = %q, want the old release", got.Image)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web", `{"env":{"A":"b"}}`)); rec.Code != http.StatusOK {
		t.Errorf("a settings change without a new image = %d %s, want 200", rec.Code, rec.Body)
	}
}

func TestCanaryAbortWinsOverPromoteInProgress(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	ctx := context.Background()
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2","stages":[10,50,100],"interval":"2m"}`); rec.Code != http.StatusCreated {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	rel, _, _ := db.GetCanaryRelease(ctx, "web")
	rt.predeploySnapshots = abortingSnapshots{db, func() {
		if rec := canaryCall(t, rt.handleAbortCanary, http.MethodDelete, ""); rec.Code != http.StatusOK {
			t.Errorf("abort = %d %s", rec.Code, rec.Body)
		}
	}}
	if err := rt.CanaryActions().Promote(ctx, rel); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetDesiredService(ctx, "web"); got.Image != "nginx:1" {
		t.Errorf("image = %q, want the stable release after an abort", got.Image)
	}
	if o, _, _ := db.GetCanaryOutcome(ctx, "web"); o.Outcome != store.CanaryOutcomeAborted {
		t.Errorf("outcome = %q, want aborted", o.Outcome)
	}
}

func TestVolumeSnapshotThatCannotBeRecordedIsFailed(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	svc := requireSnapshots(t, rt, db)
	rt.predeploySnapshots = unsavableSnapshots{db}
	rows := rt.snapshotVolumes(context.Background(), "web", "", "", errors.New("no target"), []store.DesiredService{svc})
	if len(rows) != 1 || rows[0].ID != "" || failedSnapshots(rows) != "web/data: the snapshot could not be recorded" {
		t.Fatalf("rows = %+v", rows)
	}
}

type failingBackups struct{}

func (failingBackups) RunBackup(context.Context, string, string, string, string, string) error {
	return errors.New("no backup target")
}

// slowSnapshots runs during between the start and the end of an app's snapshot, once.
type slowSnapshots struct {
	PredeploySnapshotStore
	during func()
}

func (slowSnapshots) GetPredeploySnapshotSettings(context.Context, string) (store.PredeploySnapshotSettings, error) {
	return store.PredeploySnapshotSettings{Mode: store.PredeployModeOn}, nil
}

func (s *slowSnapshots) SavePredeploySnapshot(ctx context.Context, p store.PredeploySnapshot) error {
	if f := s.during; f != nil {
		s.during = nil
		f()
	}
	return s.PredeploySnapshotStore.SavePredeploySnapshot(ctx, p)
}

// A deploy whose snapshot was slow must not overwrite a newer one or slip through a gate that closed meanwhile.
func TestSlowSnapshotDeployStopsWhenTheAppMoved(t *testing.T) {
	ctx := context.Background()
	paths := map[string]func(*Router, *http.Cookie) int{
		"settings": func(rt *Router, c *http.Cookie) int {
			return serve(rt, authedRequest(t, c, http.MethodPut, "/api/v1/apps/web", `{"image":"nginx:2"}`)).Code
		},
		"deploy": func(rt *Router, c *http.Cookie) int {
			return serve(rt, authedRequest(t, c, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2"}`)).Code
		},
		"promote": func(rt *Router, _ *http.Cookie) int {
			svc, err := rt.apps.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := rt.promoteImage(ctx, *svc, "nginx:2"); errors.Is(err, deploy.ErrReleaseChanged) {
				return http.StatusConflict
			}
			return http.StatusOK
		},
	}
	for name, run := range paths {
		for event, want := range map[string]string{"newer deploy": "nginx:3", "protection": "nginx:1"} {
			t.Run(name+"/"+event, func(t *testing.T) {
				rt, db, cookie := newSafetyRouter(t, stubResolver{digest: newDigest})
				svc, err := db.GetDesiredService(ctx, "web")
				if err != nil {
					t.Fatal(err)
				}
				svc.DatabaseEnv = map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "pg"}}
				if err := db.SaveDesiredService(ctx, *svc); err != nil {
					t.Fatal(err)
				}
				rt.predeploySnapshots = &slowSnapshots{db, func() {
					cur, err := db.GetDesiredService(ctx, "web")
					if err == nil && event == "newer deploy" {
						cur.Image = "nginx:3"
						err = db.SaveDesiredService(ctx, *cur)
					} else if err == nil {
						err = db.SetAppProtection(ctx, "web", "incident", "ops")
					}
					if err != nil {
						t.Error(err)
					}
				}}
				rt.backupRunner = failingBackups{}
				if code := run(rt, cookie); code != http.StatusConflict {
					t.Errorf("status = %d, want 409", code)
				}
				if got, _ := db.GetDesiredService(ctx, "web"); got.Image != want {
					t.Errorf("image = %q, want %q", got.Image, want)
				}
			})
		}
	}
}

// An undo that waited for approval returns to a release that ran before, so a broken backup must not block it.
func TestApprovedPromotionUndoNeedsNoSnapshot(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	requireSnapshots(t, rt, db)
	for source, blocked := range map[string]bool{"": false, "staging-web": true} {
		_, err := rt.applyClaimedApproval(context.Background(), store.DeployApproval{
			ID: "dap_1", ServiceName: "web", SourceServiceName: source, Action: store.DeployApprovalActionPromote, Image: "nginx:0",
		})
		if (err != nil) != blocked {
			t.Errorf("source %q: err = %v, want blocked %v", source, err, blocked)
		}
	}
}
