package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
)

func seedStreakChannels(tb testing.TB, n int) (*Router, *alerting.DB) {
	tb.Helper()
	ctx := context.Background()
	adb, err := alerting.Open(ctx, filepath.Join(tb.TempDir(), "alerting.db"))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = adb.Close() })
	for i := range n {
		id := "nch_" + strconv.Itoa(i)
		if err := adb.SaveNotificationChannel(ctx, alerting.NotificationChannel{ID: id, Name: id, Kind: alerting.NotifySlack, NotifyURL: "https://example.com/hook"}); err != nil {
			tb.Fatal(err)
		}
		// i%4 failures on top of one success, with a held row that must be ignored.
		for j := range i%4 + 3 {
			d := alerting.NotificationDelivery{ID: id + "_" + strconv.Itoa(j), ChannelID: id, Trigger: "test", Success: j == 0, Error: "x"}
			if j == 2 {
				d.Trigger = "alert-held"
				d.Success = true
			}
			if err := adb.RecordNotificationDelivery(ctx, d); err != nil {
				tb.Fatal(err)
			}
		}
	}
	db := openTestDB(tb)
	rt := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testBrand(), db, WithNotificationChannels(adb), WithNotificationDeliveries(adb))
	return rt, adb
}

func listChannelsBody(tb testing.TB, rt *Router) string {
	tb.Helper()
	rec := httptest.NewRecorder()
	rt.handleListNotificationChannels(rec, httptest.NewRequest(http.MethodGet, "/api/v1/notification-channels", nil))
	if rec.Code != http.StatusOK {
		tb.Fatal(rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func BenchmarkNotificationChannelList50(b *testing.B) {
	rt, _ := seedStreakChannels(b, 50)
	for b.Loop() {
		listChannelsBody(b, rt)
	}
}

func TestNotificationChannelStreaksBatchMatchesPerChannel(t *testing.T) {
	rt, adb := seedStreakChannels(t, 8)
	got := listChannelsBody(t, rt)
	rt.notificationDeliveries = struct {
		NotificationDeliveryStore
		channelStreakReader
	}{adb, adb}
	if want := listChannelsBody(t, rt); got != want {
		t.Errorf("batched JSON differs:\n%s\n%s", got, want)
	}
}
