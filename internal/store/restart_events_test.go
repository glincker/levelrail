package store

import (
	"context"
	"testing"
	"time"
)

func TestRestartEventsBoundedAndDeduped(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	code := 137
	for i := range 6 {
		e := RestartEvent{ServiceName: "web", Container: "web-abc", At: base.Add(time.Duration(i) * time.Second), ExitCode: &code, OOMKilled: true}
		for range 2 {
			if err := db.AddRestartEvent(ctx, e, 3); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := db.ListRestartEvents(ctx, "web", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || !got[0].At.Equal(base.Add(5*time.Second)) || got[0].ExitCode == nil || *got[0].ExitCode != 137 || !got[0].OOMKilled {
		t.Fatalf("events = %+v, want the 3 newest", got)
	}
	if err := db.DeleteRestartEvents(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if got, _ = db.ListRestartEvents(ctx, "web", 100); len(got) != 0 {
		t.Fatalf("after delete = %+v", got)
	}
}
