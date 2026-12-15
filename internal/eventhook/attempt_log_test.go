package eventhook

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dataexport"
	"github.com/glincker/levelrail/internal/whlog"
)

func TestAttemptLogRecordsFailureSuccessAndTrims(t *testing.T) {
	t.Setenv(dataexport.AllowPrivateEnv, "true")
	var healthy atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !healthy.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	svc, db := newTestService(t, nil)
	svc.d.Config.MaxAttempts = 2
	svc.d.Attempts = &whlog.Sink{Recorder: db, Keep: func(context.Context) int { return 3 }}
	ctx := context.Background()
	hook, _, err := svc.Create(ctx, Input{Name: "ops", URL: srv.URL, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	svc.fanOut(ctx, Event{Type: "apps.create"})
	for i := 0; i < 3; i++ {
		time.Sleep(5 * time.Millisecond)
		svc.deliverDue(ctx)
	}
	rows, err := db.ListWebhookAttempts(ctx, hook.ID, 10)
	if err != nil || len(rows) != 2 || rows[0].StatusCode != 502 || rows[0].Attempt != 2 || rows[0].Error == "" || rows[0].PayloadSHA256 == "" || rows[0].PayloadBytes == 0 {
		t.Fatalf("failure rows: %+v %v", rows, err)
	}

	healthy.Store(true)
	if _, err := svc.Replay(ctx, rows[0].DeliveryID); err != nil {
		t.Fatal(err)
	}
	svc.deliverDue(ctx)
	rows, _ = db.ListWebhookAttempts(ctx, hook.ID, 10)
	if len(rows) != 3 || rows[0].StatusCode != 200 || rows[0].Error != "" || rows[0].Kind != whlog.KindEvent {
		t.Fatalf("success row: %+v", rows)
	}
	svc.fanOut(ctx, Event{Type: "apps.create"})
	svc.deliverDue(ctx)
	if rows, _ = db.ListWebhookAttempts(ctx, hook.ID, 10); len(rows) != 3 {
		t.Fatalf("retention not applied: %d rows", len(rows))
	}
}
