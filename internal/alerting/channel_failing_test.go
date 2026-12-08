package alerting

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type fakeNotice struct{ sent []string }

func (f *fakeNotice) SendSystemNotice(_ context.Context, c NotificationChannel, text string) error {
	f.sent = append(f.sent, c.ID+"|"+text)
	return nil
}

func TestChannelWatch_RaisesFallsBackAndClears(t *testing.T) {
	db := newTestDeployNotifyDB(t)
	ctx := context.Background()
	for _, c := range []NotificationChannel{
		{ID: "chn_bad", Name: "Bad", Kind: NotifySlack, NotifyURL: "https://hooks.example/x", Enabled: true},
		{ID: "chn_ok", Name: "Good", Kind: NotifyGeneric, NotifyURL: "https://hooks.example/y", Enabled: true},
	} {
		if err := db.SaveNotificationChannel(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	sender := &fakeNotice{}
	w := NewChannelWatch(db, sender, func(context.Context) int { return 3 }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	record := func(ok bool) {
		t.Helper()
		d := NotificationDelivery{ID: "ndl_" + time.Now().Format("150405.000000000"), ChannelID: "chn_bad", Trigger: "test", Success: ok}
		if !ok {
			d.Error = "post https://hooks.example/x: status 500"
		}
		if err := db.RecordNotificationDelivery(ctx, d); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
		if err := w.Check(ctx, "chn_bad"); err != nil {
			t.Fatal(err)
		}
	}
	record(false)
	record(false)
	if len(sender.sent) != 0 {
		t.Fatalf("notice sent before the streak, got %v", sender.sent)
	}
	record(false)
	record(false)
	if len(sender.sent) != 1 || !strings.HasPrefix(sender.sent[0], "chn_ok|") {
		t.Fatalf("want one notice via chn_ok, got %v", sender.sent)
	}
	if strings.Contains(sender.sent[0], "hooks.example") {
		t.Errorf("notice leaks the webhook url: %s", sender.sent[0])
	}
	hist, err := db.ListHistory(ctx, HistoryFilter{RuleID: channelFailingRulePrefix + "chn_bad"})
	if err != nil || len(hist) != 1 || hist[0].Event != EventFired {
		t.Fatalf("history = %+v, err %v", hist, err)
	}
	record(true)
	hist, _ = db.ListHistory(ctx, HistoryFilter{RuleID: channelFailingRulePrefix + "chn_bad"})
	if len(hist) != 2 || hist[0].Event != EventResolved {
		t.Fatalf("item not cleared: %+v", hist)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("extra notices: %v", sender.sent)
	}
}
