package alerting

import (
	"context"
	"testing"
)

func TestListAllDeployTargets(t *testing.T) {
	db := newTestDeployNotifyDB(t)
	ctx := context.Background()
	for _, target := range []DeployTarget{
		{ID: "dnt_1", ResourceID: "service:web", NotifyURL: "https://a.example.com", NotifyKind: NotifyGeneric, Enabled: true},
		{ID: "dnt_2", ResourceID: "service:worker", NotifyURL: "https://b.example.com", NotifyKind: NotifySlack},
	} {
		if err := db.SaveDeployTarget(ctx, target); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListAllDeployTargets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d targets, want 2", len(got))
	}
}
