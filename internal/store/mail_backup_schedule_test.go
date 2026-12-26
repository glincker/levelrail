package store

import (
	"context"
	"testing"
	"time"
)

func TestMailBackupScheduleClaimOnce(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, found, err := db.GetMailBackupSchedule(ctx, "mail"); err != nil || found {
		t.Fatalf("empty: %v %v", found, err)
	}
	saved := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := db.SaveMailBackupSchedule(ctx, MailBackupSchedule{App: "mail", Enabled: true, Cron: "0 3 * * *", Keep: 5}, saved); err != nil {
		t.Fatal(err)
	}
	s, _, err := db.GetMailBackupSchedule(ctx, "mail")
	if err != nil {
		t.Fatal(err)
	}
	now := saved.Add(72 * time.Hour)
	if ok, err := db.ClaimMailBackupRun(ctx, "mail", s.AnchorAt, now); err != nil || !ok {
		t.Fatalf("first claim: %v %v", ok, err)
	}
	if ok, err := db.ClaimMailBackupRun(ctx, "mail", s.AnchorAt, now.Add(time.Second)); err != nil || ok {
		t.Fatalf("second claim of the same point must lose: %v %v", ok, err)
	}
	if err := db.ReleaseMailBackupRun(ctx, s, now); err != nil {
		t.Fatal(err)
	}
	got, _, _ := db.GetMailBackupSchedule(ctx, "mail")
	if got != s {
		t.Fatalf("release must restore the row: %+v want %+v", got, s)
	}
	if err := db.DisableMailBackupSchedule(ctx, "mail", "gone"); err != nil {
		t.Fatal(err)
	}
	list, err := db.ListEnabledMailBackupSchedules(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("disabled must not be listed: %v %v", list, err)
	}
}
