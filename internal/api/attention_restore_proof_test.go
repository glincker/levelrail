package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestRestoreProofAttentionLinksTheOneApp(t *testing.T) {
	ctx := context.Background()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	rt.backupProtection = &fakeBackupProtection{health: []backup.ResourceHealth{{
		Kind: store.BackupResourceKindVolume, AppName: "data-app", ResourceName: "vol",
		LastBackup: &backup.HealthBackup{ID: "bh_1"},
	}}}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "data-app", Image: "nginx:1", Port: 80,
		Volumes: []store.ServiceVolume{{Name: "app-data-app-vol", ContainerPath: "/data"}}}); err != nil {
		t.Fatal(err)
	}
	for _, it := range fetchFeed(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "")) {
		if it.Kind == kindRestoreUnproven {
			if it.Link != "/apps/data-app" {
				t.Fatalf("link = %q", it.Link)
			}
			if !strings.Contains(it.Action, "Run restore tests") {
				t.Fatalf("action = %q", it.Action)
			}
			return
		}
	}
	t.Fatal("no restore proof item")
}
