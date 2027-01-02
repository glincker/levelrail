package statuswebhook

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type flakyStore struct {
	*store.DB
	failGet bool
}

func (f *flakyStore) GetStatusWebhook(ctx context.Context, id string) (store.StatusWebhook, error) {
	if f.failGet {
		return store.StatusWebhook{}, errors.New("database is locked")
	}
	return f.DB.GetStatusWebhook(ctx, id)
}

type okTransport struct{}

func (okTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
}

func TestProcessDueKeepsDeliveryPendingWhenSubscriberReadFails(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, t.TempDir()+"/s.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	now := time.Now().UTC()
	if err := db.CreateStatusWebhook(ctx, store.StatusWebhook{ID: "h1", URL: "https://8.8.8.8/hook", SecretPlain: "whsec_x", CreatedAt: now, UpdatedAt: now}, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := db.AddStatusWebhookDelivery(ctx, store.StatusWebhookDelivery{ID: "d1", WebhookID: "h1", EventID: "e1", EventType: Ping, Payload: "{}", State: store.WebhookPending, NextAttemptAt: now, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	st := &flakyStore{DB: db, failGet: true}
	s := New(st, func() Sealer { return nil }, Config{MaxAttempts: 3, LogKeep: 10}, nil)
	s.client = &http.Client{Transport: okTransport{}}
	for _, step := range []struct {
		fail bool
		want string
	}{{true, store.WebhookPending}, {false, store.WebhookDelivered}} {
		st.failGet = step.fail
		if _, err := s.ProcessDue(ctx); err != nil {
			t.Fatal(err)
		}
		got, err := db.ListStatusWebhookDeliveries(ctx, "h1", 10)
		if err != nil || len(got) != 1 || got[0].State != step.want {
			t.Fatalf("deliveries = %+v, %v, want state %s", got, err, step.want)
		}
	}
}
