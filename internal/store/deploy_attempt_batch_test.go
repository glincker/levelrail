package store

import (
	"context"
	"testing"
	"time"
)

func TestListDeployAttemptsLightByService(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	start := time.Now()
	for i, a := range []DeployAttempt{{ID: "dep_1", ServiceName: "web"}, {ID: "dep_2", ServiceName: "web"}, {ID: "dep_3", ServiceName: "other"}} {
		a.Image, a.Source, a.Status = "nginx:1", DeployAttemptSourceImage, DeployAttemptStatusSucceeded
		a.StartedAt = start.Add(time.Duration(i) * time.Second)
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListDeployAttemptsLightByService(ctx, []string{"web"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got["web"]) != 2 || got["web"][0].ID != "dep_2" || got["web"][0].Image != "nginx:1" {
		t.Fatalf("attempts = %+v", got)
	}
}
