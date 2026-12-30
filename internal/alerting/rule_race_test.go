package alerting

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

// racingRules changes the stored rule right after the background writer reads it.
type racingRules struct {
	*DB
	race func()
}

func (r racingRules) GetRule(ctx context.Context, id string) (*Rule, error) {
	rule, err := r.DB.GetRule(ctx, id)
	r.race()
	return rule, err
}

func TestBackgroundRuleWritersKeepConcurrentChanges(t *testing.T) {
	t.Parallel()
	for _, deleted := range []bool{false, true} {
		ctx, db := context.Background(), newTestDB(t)
		r := Rule{ID: "r1", Name: "before", Kind: KindCertExpiry, ResourceID: "domain:a.example.com", Enabled: true,
			Labels: map[string]string{LabelDomainOwner: "web"}}
		if err := db.SaveRule(ctx, r); err != nil {
			t.Fatal(err)
		}
		race := func() {
			var err error
			if deleted {
				err = db.DeleteRule(ctx, r.ID)
			} else {
				edited := r
				edited.Name = "after"
				err = db.SaveRule(ctx, edited)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		e := &Engine{rules: db, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
		e.SetDomainOwners(&fixedOwner{app: "other"}, racingRules{DB: db, race: race})
		if _, err := e.retireMovedDomainRule(ctx, r, time.Now()); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetRule(ctx, r.ID)
		if deleted {
			if !errors.Is(err, ErrRuleNotFound) {
				t.Fatalf("deleted rule came back: %+v, err = %v", got, err)
			}
			continue
		}
		if err != nil || got.Name != "after" || !got.Enabled {
			t.Fatalf("user edit was overwritten: %+v, err = %v", got, err)
		}
	}
}

func TestEditRuleRetriesAndNeverRecreates(t *testing.T) {
	t.Parallel()
	ctx, db := context.Background(), newTestDB(t)
	r := Rule{ID: "r1", Name: "before", Kind: KindCertExpiry, ResourceID: DefaultRuleResource, Enabled: true}
	if err := db.SaveRule(ctx, r); err != nil {
		t.Fatal(err)
	}
	calls := 0
	_, saved, err := db.editRule(ctx, r.ID, func(cur *Rule) bool {
		if calls++; calls == 1 {
			edited := r
			edited.Name = "after"
			if err := db.SaveRule(ctx, edited); err != nil {
				t.Fatal(err)
			}
		}
		cur.Enabled = false
		return true
	})
	got, getErr := db.GetRule(ctx, r.ID)
	if err != nil || !saved || getErr != nil || got.Name != "after" || got.Enabled {
		t.Fatalf("edit = %v %v, rule = %+v %v", saved, err, got, getErr)
	}
	_, saved, err = db.editRule(ctx, r.ID, func(*Rule) bool {
		if err := db.DeleteRule(ctx, r.ID); err != nil {
			t.Fatal(err)
		}
		return true
	})
	if saved || !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("edit of a deleted rule = %v %v", saved, err)
	}
}
