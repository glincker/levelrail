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
