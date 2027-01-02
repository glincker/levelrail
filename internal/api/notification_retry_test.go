package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
)

type countingNoticeSender struct {
	NotificationChannelTester
	sent int
	err  error
}

func (s *countingNoticeSender) SendChannelTest(context.Context, alerting.NotificationChannel) error {
	s.sent++
	return s.err
}

func (s *countingNoticeSender) SendSystemNotice(context.Context, alerting.NotificationChannel, string) error {
	s.sent++
	return s.err
}

func TestHandleRetryNotificationDelivery_Cooldown(t *testing.T) {
	rt, db, adb := newTestRouterWithNotificationChannels(t)
	sender := &countingNoticeSender{err: errors.New("still down")}
	rt.notificationChannelTester = sender
	cookie := loginTestSession(t, rt, db)
	seedNotificationChannel(t, adb, "chn_cool", alerting.NotifyGeneric, "https://example.com")
	for _, id := range []string{"ndl_cool1", "ndl_cool2"} {
		if err := adb.RecordNotificationDelivery(t.Context(), alerting.NotificationDelivery{ID: id, ChannelID: "chn_cool", Trigger: "deploy-failed", Error: "boom"}); err != nil {
			t.Fatal(err)
		}
	}
	retry := func(id string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/notification-channels/chn_cool/deliveries/"+id+"/retry", ""))
		return rec
	}
	refused := func(what, id string) {
		t.Helper()
		before := sender.sent
		rec := retry(id)
		wait, err := strconv.Atoi(rec.Header().Get("Retry-After"))
		if rec.Code != http.StatusTooManyRequests || err != nil || wait < 1 || wait > 30 || sender.sent != before {
			t.Errorf("%s: status=%d Retry-After=%q sent=%d", what, rec.Code, rec.Header().Get("Retry-After"), sender.sent-before)
		}
	}

	if rec := retry("ndl_cool1"); rec.Code != http.StatusBadGateway || sender.sent != 1 {
		t.Fatalf("first retry: status=%d sent=%d", rec.Code, sender.sent)
	}
	refused("same delivery", "ndl_cool1")

	list, err := adb.ListNotificationDeliveries(t.Context(), "chn_cool", 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list {
		if alerting.RetryOrigin(d.ID) != "" {
			refused("the failed retry itself", d.ID)
		}
	}

	deliveryRetryCooldown.mu.Lock()
	delete(deliveryRetryCooldown.last, "chn_cool/ndl_cool1")
	deliveryRetryCooldown.mu.Unlock()
	refused("after a restart", "ndl_cool1")

	sender.err = nil
	if rec := retry("ndl_cool2"); rec.Code != http.StatusNoContent {
		t.Errorf("another delivery: status=%d, want 204", rec.Code)
	}
}

func TestRetryCooldownReserve(t *testing.T) {
	c := &retryCooldown{last: map[string]time.Time{}}
	now := time.Now()
	if wait := c.reserve("a", time.Time{}, time.Minute, now); wait != 0 {
		t.Fatalf("first = %v, want 0", wait)
	}
	if wait := c.reserve("a", time.Time{}, time.Minute, now.Add(20*time.Second)); wait != 40*time.Second {
		t.Errorf("early = %v, want 40s", wait)
	}
	if wait := c.reserve("a", time.Time{}, time.Minute, now.Add(time.Minute)); wait != 0 {
		t.Errorf("after the cooldown = %v, want 0", wait)
	}
}
