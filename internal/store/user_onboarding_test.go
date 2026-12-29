package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func seedUserOnboardingUser(t *testing.T, db *DB, id string) {
	t.Helper()
	u := User{ID: id, Email: id + "@example.com", DisplayName: id, CreatedAt: time.Now().UTC()}
	if err := db.CreateUser(context.Background(), u); err != nil {
		t.Fatal(err)
	}
}

// seedOldUserOnboardingUser writes the row by hand: CreateUser needs columns an older schema does not have.
func seedOldUserOnboardingUser(t *testing.T, db *DB, id string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(),
		`INSERT INTO users (id, email, display_name, abilities, is_first_user, created_at) VALUES (?, ?, ?, '[]', 0, ?)`,
		id, id+"@example.com", id, formatTime(time.Now().UTC())); err != nil {
		t.Fatal(err)
	}
}

func TestUserOnboardingTransitions(t *testing.T) {
	states := []UserOnboardingState{UserOnboardingNotStarted, UserOnboardingInProgress, UserOnboardingSnoozed, UserOnboardingCompleted, UserOnboardingDismissed}
	// path reaches each state from not_started through legal moves.
	path := map[UserOnboardingState][]UserOnboardingState{
		UserOnboardingNotStarted: nil,
		UserOnboardingInProgress: {UserOnboardingInProgress},
		UserOnboardingSnoozed:    {UserOnboardingInProgress, UserOnboardingSnoozed},
		UserOnboardingCompleted:  {UserOnboardingInProgress, UserOnboardingCompleted},
		UserOnboardingDismissed:  {UserOnboardingDismissed},
	}
	legal := map[[2]UserOnboardingState]bool{
		{UserOnboardingNotStarted, UserOnboardingInProgress}: true,
		{UserOnboardingNotStarted, UserOnboardingSnoozed}:    true,
		{UserOnboardingNotStarted, UserOnboardingDismissed}:  true,
		{UserOnboardingInProgress, UserOnboardingSnoozed}:    true,
		{UserOnboardingInProgress, UserOnboardingCompleted}:  true,
		{UserOnboardingInProgress, UserOnboardingDismissed}:  true,
		{UserOnboardingSnoozed, UserOnboardingInProgress}:    true,
		{UserOnboardingSnoozed, UserOnboardingDismissed}:     true,
		{UserOnboardingCompleted, UserOnboardingDismissed}:   true,
	}
	for _, from := range states {
		for _, to := range states {
			t.Run(string(from)+"_to_"+string(to), func(t *testing.T) {
				db := openTestDB(t)
				ctx := context.Background()
				seedUserOnboardingUser(t, db, "u1")
				for _, s := range path[from] {
					if _, err := db.TransitionUserOnboarding(ctx, "u1", s, ""); err != nil {
						t.Fatalf("setup to %s: %v", s, err)
					}
				}
				got, err := db.TransitionUserOnboarding(ctx, "u1", to, "")
				if from == to || legal[[2]UserOnboardingState{from, to}] {
					if err != nil {
						t.Fatalf("want ok, got %v", err)
					}
					if got.State != to {
						t.Fatalf("state = %s, want %s", got.State, to)
					}
					return
				}
				var inv *InvalidUserOnboardingTransitionError
				if !errors.Is(err, ErrInvalidUserOnboardingTransition) || !errors.As(err, &inv) {
					t.Fatalf("want invalid transition, got %v", err)
				}
				if cur, _ := db.GetUserOnboarding(ctx, "u1"); cur.State != from {
					t.Fatalf("state changed to %s after refused move", cur.State)
				}
			})
		}
	}
}

func TestUserOnboardingIdempotentAndStamps(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedUserOnboardingUser(t, db, "u1")
	first, err := db.TransitionUserOnboarding(ctx, "u1", UserOnboardingInProgress, "theme")
	if err != nil || first.StartedAt == nil || first.CurrentStep != "theme" || first.Version != UserOnboardingFlowVersion {
		t.Fatalf("first = %+v, %v", first, err)
	}
	again, err := db.TransitionUserOnboarding(ctx, "u1", UserOnboardingInProgress, "")
	if err != nil || !again.StartedAt.Equal(*first.StartedAt) || again.CurrentStep != "theme" {
		t.Fatalf("repeat changed row: %+v, %v", again, err)
	}
	done, err := db.TransitionUserOnboarding(ctx, "u1", UserOnboardingCompleted, "finish")
	if err != nil || done.CompletedAt == nil {
		t.Fatalf("complete = %+v, %v", done, err)
	}
	if _, err := db.TransitionUserOnboarding(ctx, "u1", UserOnboardingInProgress, ""); !errors.Is(err, ErrInvalidUserOnboardingTransition) {
		t.Fatalf("backwards = %v", err)
	}
	if _, err := db.TransitionUserOnboarding(ctx, "u1", UserOnboardingState("bogus"), ""); !errors.Is(err, ErrInvalidUserOnboardingTransition) {
		t.Fatalf("unknown state = %v", err)
	}
}

func TestUserOnboardingResetAndIsolation(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedUserOnboardingUser(t, db, "u1")
	seedUserOnboardingUser(t, db, "u2")
	if _, err := db.TransitionUserOnboarding(ctx, "u1", UserOnboardingDismissed, ""); err != nil {
		t.Fatal(err)
	}
	if o, _ := db.GetUserOnboarding(ctx, "u2"); o.State != UserOnboardingNotStarted {
		t.Fatalf("u2 = %s, want not_started", o.State)
	}
	if err := db.ResetUserOnboarding(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	o, _ := db.GetUserOnboarding(ctx, "u1")
	if o.State != UserOnboardingNotStarted || o.DismissedAt != nil {
		t.Fatalf("after reset = %+v", o)
	}
	if _, err := db.TransitionUserOnboarding(ctx, "u1", UserOnboardingInProgress, ""); err != nil {
		t.Fatalf("restart after reset: %v", err)
	}
	if err := db.ResetUserOnboarding(ctx, "nobody"); err != nil {
		t.Fatalf("reset unknown user: %v", err)
	}
}

func TestUserOnboardingAutoOpenOnlyForAccountsMadeAfterUpgrade(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "levelrail.db")
	old, err := Open(ctx, path, WithMigrationCeiling(3958))
	if err != nil {
		t.Fatal(err)
	}
	seedOldUserOnboardingUser(t, old, "untouched")
	seedOldUserOnboardingUser(t, old, "midway")
	if _, err := old.ExecContext(ctx, `INSERT INTO user_onboarding (user_id, state, updated_at) VALUES ('midway', 'in_progress', '')`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	seedUserOnboardingUser(t, db, "new")
	for id, want := range map[string]bool{"untouched": false, "midway": false, "new": true} {
		o, err := db.GetUserOnboarding(ctx, id)
		if err != nil || o.AutoOpen != want {
			t.Errorf("%s: auto open = %v (%v), want %v", id, o.AutoOpen, err, want)
		}
	}
	// Saving the first move must not switch the flag off for a new account.
	o, err := db.TransitionUserOnboarding(ctx, "new", UserOnboardingInProgress, "")
	if err != nil || !o.AutoOpen {
		t.Errorf("new after start: auto open = %v (%v)", o.AutoOpen, err)
	}
}

func TestUserOnboardingWhatsNewIsOfferedOnceToOlderAccounts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "levelrail.db")
	old, err := Open(ctx, path, WithMigrationCeiling(4049))
	if err != nil {
		t.Fatal(err)
	}
	for id, state := range map[string]UserOnboardingState{
		"finishes": UserOnboardingNotStarted, "dismisses": UserOnboardingInProgress, "settled": UserOnboardingDismissed,
	} {
		seedOldUserOnboardingUser(t, old, id)
		if _, err := old.ExecContext(ctx, `INSERT INTO user_onboarding (user_id, state, updated_at, auto_open) VALUES (?, ?, '', 0)`, id, string(state)); err != nil {
			t.Fatal(err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	seedUserOnboardingUser(t, db, "new")
	offered := func(id string) bool {
		t.Helper()
		o, err := db.GetUserOnboarding(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return o.WhatsNew
	}
	for id, want := range map[string]bool{"finishes": true, "dismisses": true, "settled": false, "new": false} {
		if got := offered(id); got != want {
			t.Errorf("%s: offered = %v, want %v", id, got, want)
		}
	}
	for id, moves := range map[string][]UserOnboardingState{
		"finishes":  {UserOnboardingInProgress, UserOnboardingSnoozed, UserOnboardingInProgress, UserOnboardingCompleted},
		"dismisses": {UserOnboardingDismissed},
	} {
		for i, to := range moves {
			o, err := db.TransitionUserOnboarding(ctx, id, to, "")
			if err != nil {
				t.Fatalf("%s to %s: %v", id, to, err)
			}
			if last := i == len(moves)-1; o.WhatsNew == last {
				t.Errorf("%s at %s: offered = %v", id, to, o.WhatsNew)
			}
		}
		// Running setup again must bring back neither the offer nor the automatic screen.
		if err := db.ResetUserOnboarding(ctx, id); err != nil {
			t.Fatal(err)
		}
		if o, err := db.GetUserOnboarding(ctx, id); err != nil || o.State != UserOnboardingNotStarted || o.WhatsNew || o.AutoOpen {
			t.Errorf("%s after reset = %+v (%v)", id, o, err)
		}
	}
}
