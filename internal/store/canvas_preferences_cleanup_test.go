package store

import "testing"

func TestDeleteProjectCanvasPreferencesKeepsOtherProjects(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	users := []string{"cp_user_a", "cp_user_b"}
	keys := []string{"canvas_draft:1", "canvas_views:1", "canvas_draft:12", "canvas_views:12", "appearance", "canvas_draft:1x"}
	for _, u := range users {
		seedUserOnboardingUser(t, db, u)
		for _, k := range keys {
			if err := db.SetUserPreference(ctx, u, k, `{}`, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := db.DeleteProjectCanvasPreferences(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		for _, k := range keys {
			_, found, err := db.GetUserPreference(ctx, u, k)
			if err != nil {
				t.Fatal(err)
			}
			gone := k == "canvas_draft:1" || k == "canvas_views:1"
			if found == gone {
				t.Fatalf("user %s key %s found=%v, want %v", u, k, found, !gone)
			}
		}
	}
}
