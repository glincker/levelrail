package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// A forced renew right after issuance emits cert.renewed once and the
// periodic watcher then has nothing left to announce.
func TestAnnounceForcedRenewalEmitsOnce(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	if err := rt.runtimeSettings.SetDefault(runtimesettings.KeyTLSRenewalWatchInternal, "true"); err != nil {
		t.Fatal(err)
	}
	hooks := &captureWebhooks{}
	rt.eventWebhooks = hooks
	w, ok := rt.certRenewalWatcher()
	if !ok {
		t.Fatal("no certificate renewal watcher")
	}
	now := time.Now()
	seedCert(t, db, "app.example.com", now.Add(-time.Hour), now.Add(24*time.Hour))
	rt.scanCertRenewals(context.Background(), w)

	// The cert is gone and a scan runs before ACME lands: the state must survive it.
	if _, err := alerting.DeleteCertificateForDomain(context.Background(), db, db, "app.example.com"); err != nil {
		t.Fatal(err)
	}
	ingress.MarkForcedRenew("app.example.com", time.Minute)
	rt.scanCertRenewals(context.Background(), w)

	seedCert(t, db, "app.example.com", now.Add(-time.Minute), now.Add(48*time.Hour))
	rt.announceForcedRenewal(context.Background(), w, "app.example.com")
	rt.scanCertRenewals(context.Background(), w)

	n := 0
	for _, e := range hooks.events {
		if e.Type == "cert.renewed" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("cert.renewed events = %d, want 1", n)
	}
}
