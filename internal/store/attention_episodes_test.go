package store

import (
	"context"
	"testing"
	"time"
)

func TestAttentionEpisodesRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	e := AttentionEpisode{ID: "e1", Key: "disk:a", Kind: "disk", Severity: "critical", Title: "Disk a", OpenedAt: now, ReadVisible: true}
	save := func() {
		t.Helper()
		if err := db.SaveAttentionEpisode(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	save()
	e.NotifiedAt, e.ClearedAt, e.EventOpenedAt = now, now.Add(time.Hour), now
	save()

	live, err := db.ListLiveAttentionEpisodes(ctx)
	if err != nil || len(live) != 1 || !live[0].ClearedAt.Equal(e.ClearedAt) || !live[0].ReadVisible {
		t.Fatalf("a cleared episode still owing its resolved message stays live: %+v %v", live, err)
	}
	if !live[0].EventOpenedAt.Equal(now) {
		t.Fatalf("event_opened_at = %v, want %v", live[0].EventOpenedAt, now)
	}
	if n, err := db.CountAttentionMessages(ctx, now.Add(-time.Minute)); err != nil || n != 1 {
		t.Fatalf("messages = %d, %v", n, err)
	}
	if err := db.PruneAttentionEpisodes(ctx, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if all, err := db.ListAttentionEpisodes(ctx, false, 10); err != nil || len(all) != 0 {
		t.Fatalf("pruned: %+v %v", all, err)
	}
}
