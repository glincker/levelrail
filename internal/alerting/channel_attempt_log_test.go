package alerting

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/whlog"
)

type attemptCapture struct{ got []whlog.Attempt }

func (c *attemptCapture) RecordWebhookAttempt(_ context.Context, a whlog.Attempt) error {
	c.got = append(c.got, a)
	return nil
}

func TestChannelDeliveryWritesAttemptWithoutSecretURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	defer srv.Close()
	secretURL := srv.URL + "/hook?token=s3cret"

	db := newTestDeployNotifyDB(t)
	ctx := context.Background()
	if err := db.SaveNotificationChannel(ctx, NotificationChannel{ID: "chn_1", Name: "Hook", Kind: NotifyGeneric, NotifyURL: secretURL, Enabled: true}); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	capture := &attemptCapture{}
	db.SetAttemptSink(&whlog.Sink{Recorder: capture})

	started := time.Now()
	sendErr := sendChatTextForTest(ctx, secretURL)
	recordTimedDelivery(ctx, db, slog.New(slog.NewTextHandler(io.Discard, nil)), "chn_1", "test", sendErr, time.Since(started)+time.Millisecond)

	if len(capture.got) != 1 {
		t.Fatalf("attempts = %d, want 1", len(capture.got))
	}
	a := capture.got[0]
	if a.Kind != whlog.KindChannel || a.TargetID != "chn_1" || a.StatusCode != http.StatusBadGateway || a.Error != "http_5xx" {
		t.Fatalf("attempt = %+v", a)
	}
	if strings.Contains(fmt.Sprintf("%+v", a), "s3cret") {
		t.Fatalf("attempt leaked the URL query: %+v", a)
	}
	if a.DurationMS < 0 || a.Event != "test" {
		t.Fatalf("attempt = %+v", a)
	}
}

// sendChatTextForTest drives the real request helper so the status error type matches production.
func sendChatTextForTest(ctx context.Context, target string) error {
	err := doChatRequest(ctx, http.DefaultClient, func(c context.Context) (*http.Request, error) {
		return http.NewRequestWithContext(c, http.MethodPost, target, nil)
	})
	if err == nil {
		return errors.New("expected a failing receiver")
	}
	return err
}
