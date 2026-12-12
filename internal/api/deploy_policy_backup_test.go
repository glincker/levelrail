package api

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

func TestDeployPolicyRequiresRecentBackup(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	rt.serviceVolumeBackupHistory = db
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "data-app", Image: "nginx:1", Port: 80,
		Volumes: []store.ServiceVolume{{Name: "app-data-app-vol", ContainerPath: "/data"}}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bkt_1", Name: "bucket", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org", `{"rules":{"require_recent_backup":{"mode":"enforce"}}}`))
	if put.Code != http.StatusOK {
		t.Fatalf("put = %d %s", put.Code, put.Body)
	}

	// An app with no data is unaffected.
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2"}`)); rec.Code >= http.StatusBadRequest {
		t.Fatalf("no data app = %d %s", rec.Code, rec.Body)
	}
	blocked := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/data-app/deploys", `{"image":"nginx:2"}`))
	if blocked.Code != http.StatusUnprocessableEntity {
		t.Fatalf("no backup = %d %s", blocked.Code, blocked.Body)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "bh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "data-app", VolumeName: "vol", TargetID: "bkt_1", ObjectKey: "k1", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(ctx, "bh_1", store.BackupStatusFailed, 0, "", "boom", now); err != nil {
		t.Fatal(err)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/data-app/deploys", `{"image":"nginx:2"}`)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("failed backup only = %d %s", rec.Code, rec.Body)
	}
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "bh_2", ResourceKind: store.BackupResourceKindVolume, ServiceName: "data-app", VolumeName: "vol", TargetID: "bkt_1", ObjectKey: "k2", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(ctx, "bh_2", store.BackupStatusSucceeded, 10, "abc", "", now); err != nil {
		t.Fatal(err)
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/data-app/deploys", `{"image":"nginx:2"}`)); rec.Code >= http.StatusBadRequest {
		t.Fatalf("recent backup = %d %s", rec.Code, rec.Body)
	}
}

// History is keyed by the logical volume name while the service stores the
// Docker name, so the rule must translate before it looks up backups.
func TestBackupStateUsesLogicalVolumeName(t *testing.T) {
	ctx := context.Background()
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	rt.serviceVolumeBackupHistory = db
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bkt_1", Name: "bucket", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "data", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	set := policy.Set{policy.RuleRequireBackup: {Mode: policy.ModeEnforce}}
	cases := []struct {
		name   string
		status string
		age    time.Duration
		none   bool
		block  bool
	}{
		{name: "recent success", status: store.BackupStatusSucceeded, age: time.Hour},
		{name: "no history", none: true, block: true},
		{name: "old success", status: store.BackupStatusSucceeded, age: 72 * time.Hour, block: true},
		{name: "failed only", status: store.BackupStatusFailed, age: time.Hour, block: true},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A service per case keeps history rows from leaking between cases.
			name := fmt.Sprintf("pb%d", i)
			svc := store.DesiredService{Name: name, Image: "nginx:1", Port: 80,
				Volumes: []store.ServiceVolume{{Name: "app-" + name + "-data", ContainerPath: "/data"}}}
			if err := db.SaveDesiredService(ctx, svc); err != nil {
				t.Fatal(err)
			}
			if !tc.none {
				id := fmt.Sprintf("bh_c%d", i)
				at := time.Now().Add(-tc.age).UTC().Format(time.RFC3339)
				if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: id, ResourceKind: store.BackupResourceKindVolume, ServiceName: name, VolumeName: "data", TargetID: "bkt_1", ObjectKey: id, StartedAt: at}); err != nil {
					t.Fatal(err)
				}
				if err := db.FinishBackupHistory(ctx, id, tc.status, 1, "x", "", at); err != nil {
					t.Fatal(err)
				}
			}
			subj := rt.subjectWithBackup(ctx, set, svc)
			if got := len(policy.Blocking(policy.Evaluate(set, subj))) > 0; got != tc.block {
				t.Fatalf("blocked = %v, want %v", got, tc.block)
			}
		})
	}
}
