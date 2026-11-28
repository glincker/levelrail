package store

import (
	"context"
	"testing"
)

func annRow(id, tier string, seq int64) AnnouncementRow {
	return AnnouncementRow{ID: id, Tier: tier, Kind: "announcement", PayloadJSON: "{}", IssuedAt: "2026-11-27T00:00:00Z", ExpiresAt: "2026-12-27T00:00:00Z", Sequence: seq}
}

func TestAnnounceLowOnlyFeedKeepsSecurityRowsAndSequence(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	sec := AnnouncementFeedState{LastSequence: 5, SecuritySequence: 5, SecuritySigned: true, VerifiedAt: "x"}
	if err := db.SaveAnnouncementFeed(ctx, sec, []AnnouncementRow{annRow("adv", "advisory", 5), annRow("crit", "critical", 5), annRow("old", "info", 5)}, nil); err != nil {
		t.Fatal(err)
	}
	low := AnnouncementFeedState{LastSequence: 900, SecuritySequence: 900, VerifiedAt: "y"}
	rows := []AnnouncementRow{annRow("new", "info", 900), annRow("adv", "info", 900), annRow("sneak", "advisory", 900)}
	if err := db.SaveAnnouncementFeed(ctx, low, rows, nil); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListAnnouncements(ctx)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]string{}
	for _, r := range got {
		have[r.ID] = r.Tier
	}
	if len(have) != 3 || have["adv"] != "advisory" || have["crit"] != "critical" || have["new"] != "info" {
		t.Fatalf("security rows must survive and a low feed must not add or shadow them: %v", have)
	}
	st, err := db.GetAnnouncementFeedState(ctx)
	if err != nil || st.LastSequence != 900 || st.SecuritySequence != 5 {
		t.Fatalf("a low-only feed must not move the security sequence: %+v %v", st, err)
	}
	if err := db.SaveAnnouncementFeed(ctx, AnnouncementFeedState{LastSequence: 6, SecuritySequence: 6, SecuritySigned: true}, nil, nil); err != nil {
		t.Fatal(err)
	}
	st, _ = db.GetAnnouncementFeedState(ctx)
	if st.LastSequence != 900 || st.SecuritySequence != 6 {
		t.Fatalf("a security feed advances its own sequence and never lowers the low one: %+v", st)
	}
}

func TestAnnounceOldSecurityFeedBelowLowCounterKeepsLowRows(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	save := func(st AnnouncementFeedState, rows ...AnnouncementRow) {
		t.Helper()
		if err := db.SaveAnnouncementFeed(ctx, st, rows, nil); err != nil {
			t.Fatal(err)
		}
	}
	save(AnnouncementFeedState{LastSequence: 10, SecuritySequence: 10, SecuritySigned: true, VerifiedAt: "v10", ExpiresAt: "e10"}, annRow("adv", "advisory", 10))
	save(AnnouncementFeedState{LastSequence: 20, VerifiedAt: "v20", ExpiresAt: "e20"}, annRow("low20", "info", 20))
	save(AnnouncementFeedState{LastSequence: 12, SecuritySequence: 12, SecuritySigned: true, VerifiedAt: "v12", ExpiresAt: "e12"},
		annRow("adv2", "advisory", 12), annRow("low12", "info", 12))
	got, _ := db.ListAnnouncements(ctx)
	have := map[string]bool{}
	for _, r := range got {
		have[r.ID] = true
	}
	if !have["low20"] || have["low12"] || !have["adv2"] || have["adv"] || len(have) != 2 {
		t.Fatalf("an old security feed replaces only security rows: %v", have)
	}
	st, _ := db.GetAnnouncementFeedState(ctx)
	if st.LastSequence != 20 || st.SecuritySequence != 12 || st.ExpiresAt != "e20" || st.VerifiedAt != "v20" {
		t.Fatalf("low counter and low timestamps must stay: %+v", st)
	}
	if st.SecurityExpiresAt != "e12" || st.SecurityVerifiedAt != "v12" {
		t.Fatalf("security timestamps follow the security feed: %+v", st)
	}
}

func TestAnnounceLowFeedKeepsSecurityTimestampsAndSecurityFeedReanchors(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveAnnouncementFeed(ctx, AnnouncementFeedState{LastSequence: 5, SecuritySequence: 5, SecuritySigned: true, VerifiedAt: "v5", ExpiresAt: "e5"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAnnouncementFeed(ctx, AnnouncementFeedState{LastSequence: 6000, VerifiedAt: "v6000", ExpiresAt: "e6000"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	st, _ := db.GetAnnouncementFeedState(ctx)
	if st.SecurityExpiresAt != "e5" || st.SecurityVerifiedAt != "v5" || st.ExpiresAt != "e6000" {
		t.Fatalf("a low feed must not refresh security freshness: %+v", st)
	}
	if err := db.SaveAnnouncementFeed(ctx, AnnouncementFeedState{LastSequence: 7000, SecuritySequence: 7000, SecuritySigned: true, VerifiedAt: "v7", ExpiresAt: "e7"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	st, _ = db.GetAnnouncementFeedState(ctx)
	if st.LastSequence != 7000 || st.SecuritySequence != 7000 || st.ExpiresAt != "e7" {
		t.Fatalf("a newer security feed re-anchors the low counter: %+v", st)
	}
}
