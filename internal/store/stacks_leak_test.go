package store

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestStackRevisions_RefuseJSONEscapedSecretLeak(t *testing.T) {
	db := openTestDB(t)
	s := newTestStack(t, db, "escaped")
	value := `p<a"ss&w\rd`
	docs, _ := json.Marshal(map[string]string{"content": "env: {X: '" + value + "'}"})
	_, err := db.AppendStackRevision(t.Context(), NewStackRevision{
		StackID: s.ID, RenderedDocs: docs, Secrets: map[string]string{"DB_PASSWORD": value},
	}, time.Now())
	if !errors.Is(err, ErrStackSecretLeak) {
		t.Fatalf("err = %v", err)
	}
}

func TestStackRevisions_ShortSecretValueIsNotMatched(t *testing.T) {
	db := openTestDB(t)
	s := newTestStack(t, db, "short")
	_, err := db.AppendStackRevision(t.Context(), NewStackRevision{
		StackID: s.ID, RenderedDocs: []byte("env: {X: x}"), Secrets: map[string]string{"K": "x"},
	}, time.Now())
	if err != nil {
		t.Fatalf("one character value must not refuse the revision: %v", err)
	}
}

func TestPruneStackRevisionsKeepsRecentPinnedAndUnfinished(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	s := newTestStack(t, db, "prune")
	for i := 0; i < 6; i++ {
		rev, err := db.AppendStackRevision(ctx, NewStackRevision{StackID: s.ID, RenderedDocs: []byte(`{}`)}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SetStackRevisionStatus(ctx, s.ID, rev.Number, StackRevApplied, nil, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetStackPin(ctx, s.ID, 1); err != nil {
		t.Fatal(err)
	}
	n, err := db.PruneStackRevisions(ctx, s.ID, 2)
	if err != nil || n != 3 {
		t.Fatalf("pruned %d, %v; want 3 (revisions 2 to 4)", n, err)
	}
	revs, _ := db.ListStackRevisions(ctx, s.ID, 100)
	if len(revs) != 3 {
		t.Fatalf("left %d revisions, want pinned 1 plus last two", len(revs))
	}
}
