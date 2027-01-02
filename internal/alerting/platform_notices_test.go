package alerting

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/outage"
	"github.com/glincker/levelrail/internal/store"
)

func TestPlatformReleaseNotifiesEachReleaseOnceAfterDelivery(t *testing.T) {
	ctx := context.Background()
	accepted, sent := 0, []string{}
	p := &PlatformRelease{
		Marks:    newTestDB(t),
		Channels: func(context.Context) []string { return []string{"ops"} },
		Send: func(_ context.Context, _ []string, text string) (int, string) {
			sent = append(sent, text)
			return accepted, "refused"
		},
	}
	if err := p.Notify(ctx, "v1.0.0", "v1.1.0", "https://example.com/r"); err == nil {
		t.Fatal("refused delivery reported no error")
	}
	accepted = 1
	for range 2 {
		if err := p.Notify(ctx, "v1.0.0", "v1.1.0", "https://example.com/r"); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 2 || !strings.Contains(sent[1], "v1.1.0") {
		t.Fatalf("sent = %q, want one retry then nothing", sent)
	}
}

func TestDueOutageWaitsSkipsUplinkAndStale(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	at := func(ago time.Duration) string { return now.Add(-ago).Format(time.RFC3339) }
	for _, tc := range []struct {
		name string
		kind string
		ago  time.Duration
		want bool
	}{
		{"settling", outage.KindReboot, time.Minute, false},
		{"due", outage.KindReboot, 10 * time.Minute, true},
		{"restart due", outage.KindRestart, 10 * time.Minute, true},
		{"uplink", outage.KindUplink, 10 * time.Minute, false},
		{"stale", outage.KindReboot, 3 * time.Hour, false},
	} {
		_, due := DueOutage([]store.Outage{{ID: "o", Kind: tc.kind, EndedAt: at(tc.ago)}}, 5*time.Minute, now)
		if due != tc.want {
			t.Errorf("%s: due = %v, want %v", tc.name, due, tc.want)
		}
	}
}

func TestOutageMessageNamesAppsNotBack(t *testing.T) {
	o := store.Outage{Kind: outage.KindReboot, StartedAt: "2027-01-01T10:00:00Z", EndedAt: "2027-01-01T10:04:00Z"}
	got := OutageMessage(o, []string{"blog"})
	for _, want := range []string{"rebooted", "4m0s", "Apps not back: blog."} {
		if !strings.Contains(got, want) {
			t.Errorf("message %q lacks %q", got, want)
		}
	}
}
