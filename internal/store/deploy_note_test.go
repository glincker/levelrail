package store

import (
	"context"
	"testing"
)

func TestDeployNote_SetReplaceClear(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	for _, note := range []string{"first", "broke checkout"} {
		if err := db.SetDeployNote(ctx, "web", "att_1", note, "dana"); err != nil {
			t.Fatal(err)
		}
		got, err := db.DeployNotes(ctx, []string{"att_1", "att_2"})
		if err != nil || len(got) != 1 || got["att_1"] != note {
			t.Fatalf("notes = %v, %v, want %q", got, err, note)
		}
	}
	if err := db.SetDeployNote(ctx, "web", "att_1", "", "dana"); err != nil {
		t.Fatal(err)
	}
	if got, err := db.DeployNotes(ctx, []string{"att_1"}); err != nil || len(got) != 0 {
		t.Fatalf("after clear = %v, %v", got, err)
	}
}
