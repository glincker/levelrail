package dataexport

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/store/storetest"
)

type statusReadFails struct{ Store }

func (statusReadFails) GetExportStatus(context.Context, string) (store.ExportStatus, error) {
	return store.ExportStatus{}, errors.New("read failed")
}

func TestStartWorkerStatusReadErrorSendsNothing(t *testing.T) {
	db := storetest.Open(t)
	rcv := &sink{}
	srv := httptest.NewServer(rcv)
	defer srv.Close()
	svc := newTestService(t, db, nil)
	ctx := context.Background()
	d, err := svc.Create(ctx, Input{
		Name: "audit", Kind: store.ExportKindAuditWebhook, Endpoint: srv.URL, Enabled: true,
		HMACKey: "0123456789abcdef", Options: store.ExportOptions{Backfill: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	dest, err := db.GetExportDestination(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	svc.d.Store = statusReadFails{db}
	w, err := svc.startWorker(ctx, dest)
	if err == nil || w != nil {
		t.Fatalf("startWorker() = %v, %v, want no worker and an error", w, err)
	}
	if n := len(rcv.lines()); n != 0 {
		t.Fatalf("lines sent = %d, want 0", n)
	}
}
