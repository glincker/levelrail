package store

import (
	"context"
	"maps"
	"testing"
)

func TestEnvRename_MovesNote(t *testing.T) {
	ctx := context.Background()
	for label, tc := range map[string]struct{ before, want map[string]string }{
		"note follows the variable":           {map[string]string{"A": "from the vendor", "OTHER": "kept"}, map[string]string{"B2": "from the vendor", "OTHER": "kept"}},
		"leftover under the new name is lost": {map[string]string{"A": "current", "B2": "orphan"}, map[string]string{"B2": "current"}},
	} {
		t.Run(label, func(t *testing.T) {
			db := openTestDB(t)
			seedEnvApp(t, db)
			for k, n := range tc.before {
				if err := db.SaveVariableNote(ctx, "web", k, n); err != nil {
					t.Fatal(err)
				}
			}
			plan := EnvPlan{Rename: map[string]string{"A": "B2"}, Set: map[string]string{"B2": "1"}, Unset: []string{"A"}}
			for _, dry := range []bool{true, false} {
				plan.DryRun = dry
				if _, err := db.ApplyEnvPlan(ctx, "web", plan); err != nil {
					t.Fatal(err)
				}
				want := tc.want
				if dry {
					want = tc.before
				}
				if got, err := db.ListVariableNotes(ctx, "web"); err != nil || !maps.Equal(got, want) {
					t.Fatalf("dry run %v: notes = %v, %v, want %v", dry, got, err, want)
				}
			}
		})
	}
}
