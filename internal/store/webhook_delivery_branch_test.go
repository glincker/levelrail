package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestListUndeployedWebhookNotes(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	n := 0
	add := func(app, note, attempt string) {
		t.Helper()
		n++
		id, err := NewWebhookDeliveryID()
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SaveWebhookDelivery(ctx, WebhookDelivery{ID: id, ServiceName: app, Note: note, AttemptID: attempt, ReceivedAt: start.Add(time.Duration(n) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, app := range []string{"deleted", "redeployed", "never"} {
		if err := db.SaveDesiredService(ctx, DesiredService{Name: app, Port: 3000}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveGitSource(ctx, GitSource{ServiceName: app, RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
			t.Fatal(err)
		}
	}
	add("deleted", "", "a0")
	add("deleted", "gone", "")
	add("redeployed", "gone", "")
	add("redeployed", "", "a1")
	add("never", "", "")

	got, err := db.ListUndeployedWebhookNotes(ctx, 200)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string][]string{"deleted": {"gone"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	add("deleted", "later", "")
	if got, err = db.ListUndeployedWebhookNotes(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if want := []string{"later"}; !reflect.DeepEqual(got["deleted"], want) {
		t.Fatalf("limit ignored: %v", got["deleted"])
	}
}
