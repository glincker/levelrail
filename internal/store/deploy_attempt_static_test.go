package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestListStaticRetentionCandidates(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Now().Add(-time.Hour)
	for i := range 5 {
		a := DeployAttempt{ID: fmt.Sprintf("dep_%d", i), ServiceName: "web", Image: "web:v1", CommitSHA: fmt.Sprintf("sha%d", i), Status: DeployAttemptStatusSucceeded, StartedAt: base.Add(time.Duration(i) * time.Minute)}
		if i == 3 {
			a.Reason = "RollbackTo:sha1"
		}
		if i == 4 {
			a.Status = DeployAttemptStatusFailed
		}
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatal(err)
		}
		if err := db.SetDeployAttemptDigest(ctx, a.ID, "sha256:aa", DigestReasonStaticTree); err != nil {
			t.Fatal(err)
		}
	}
	first, err := db.ListStaticRetentionCandidates(ctx, "web", nil, 2)
	if err != nil || len(first) != 2 || first[0].ID != "dep_2" || first[1].ID != "dep_1" {
		t.Fatalf("first batch = %v, err %v, want dep_2 then dep_1", first, err)
	}
	k := KeyOf(first[1])
	rest, err := db.ListStaticRetentionCandidates(ctx, "web", &k, 2)
	if err != nil || len(rest) != 1 || rest[0].ID != "dep_0" {
		t.Fatalf("rest = %v, err %v, want dep_0", rest, err)
	}
	win, total, err := db.ListDeployAttemptsWindow(ctx, "web", 2, 1)
	if err != nil || total != 5 || len(win) != 2 || win[0].ID != "dep_3" {
		t.Fatalf("window = %v total %d err %v", win, total, err)
	}
}
