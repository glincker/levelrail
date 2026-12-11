package store

import (
	"context"
	"testing"
)

func TestPendingVolumeProtections_OnlyNewlyAttachedVolumes(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	svc := DesiredService{Name: "web", Image: "img:v1", Port: 80, Volumes: []ServiceVolume{{Name: "app-web-data", ContainerPath: "/data"}}}
	drain := func() []string {
		t.Helper()
		got, err := db.ListPendingVolumeProtections(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, p := range got {
			names = append(names, p.DockerName)
			if err := db.DeletePendingVolumeProtection(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		return names
	}
	save := func() {
		t.Helper()
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
	}
	save()
	if got := drain(); len(got) != 1 || got[0] != "app-web-data" {
		t.Fatalf("new app = %v", got)
	}
	svc.Image = "img:v2"
	save()
	if got := drain(); len(got) != 0 {
		t.Fatalf("redeploy queued %v", got)
	}
	svc.Volumes = append(svc.Volumes, ServiceVolume{Name: "app-web-media", ContainerPath: "/media"},
		ServiceVolume{Name: "app-db-data", ContainerPath: "/shared", Owner: "db"})
	save()
	if got := drain(); len(got) != 1 || got[0] != "app-web-media" {
		t.Fatalf("attach = %v", got)
	}
}
