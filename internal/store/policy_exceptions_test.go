package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPolicyException_DeletedWithItsApp(t *testing.T) {
	t.Parallel()
	db, ctx := openTestDB(t), context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, app := range []string{"web", "other"} {
		if _, err := db.AddPolicyException(ctx, PolicyException{App: app, Rule: "forbid_latest_tag", Reason: "r", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListPolicyExceptions(ctx, "")
	if err != nil || len(got) != 1 || got[0].App != "other" || !got[0].ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("after delete: %+v %v", got, err)
	}
	if err := db.DeletePolicyException(ctx, got[0].ID+100); !errors.Is(err, ErrPolicyExceptionNotFound) {
		t.Errorf("missing: %v", err)
	}
}
