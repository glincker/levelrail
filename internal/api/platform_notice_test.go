package api

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
)

type noticeRecorder struct {
	NotificationChannelTester
	texts []string
}

func (n *noticeRecorder) SendSystemNotice(_ context.Context, _ alerting.NotificationChannel, text string) error {
	n.texts = append(n.texts, text)
	return nil
}

func TestNotifyDDNSOncePerState(t *testing.T) {
	ctx := context.Background()
	adb := newTestAlertingDB(t)
	sender := &noticeRecorder{}
	rt := NewRouter(discardLogger(), testBrand(), openTestDB(t), WithInbox(adb), WithNotificationChannels(adb), WithNotificationChannelTester(sender))

	history := func() []alerting.HistoryEntry {
		rows, err := adb.ListHistory(ctx, alerting.HistoryFilter{RuleID: ddnsNoticeRuleID})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if rt.NotifyDDNS(ctx, false, "") {
		t.Fatal("recovery without a failure")
	}
	if !rt.NotifyDDNS(ctx, true, "boom") || rt.NotifyDDNS(ctx, true, "boom") {
		t.Fatal("a failure is raised once")
	}
	if rows := history(); len(rows) != 1 {
		t.Fatalf("no channels still records the inbox entry: %+v", rows)
	}
	if err := adb.SaveNotificationChannel(ctx, alerting.NotificationChannel{ID: "nc_1", Name: "ops", Kind: alerting.NotifySlack, NotifyURL: "https://hooks.example/x", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if !rt.NotifyDDNS(ctx, false, "") || rt.NotifyDDNS(ctx, false, "") {
		t.Fatal("a recovery is raised once")
	}
	if !rt.NotifyDDNS(ctx, true, `Get "https://dyn.example/update?token=sekrit": refused`) {
		t.Fatal("second failure")
	}
	if len(sender.texts) != 2 || strings.Contains(strings.Join(sender.texts, " "), "sekrit") {
		t.Fatalf("texts = %q", sender.texts)
	}
}
