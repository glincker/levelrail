package alerting

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type deviceOnlyCerts struct {
	CertSource
	devices []store.NetworkDevice
}

func (d deviceOnlyCerts) ListNetworkDevices(context.Context) ([]store.NetworkDevice, error) {
	return d.devices, nil
}

func TestDeviceCertInfosThroughSuppression(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	source := NewSuppressedCertSource(deviceOnlyCerts{devices: []store.NetworkDevice{
		{Name: "router", Address: "10.0.0.1", CertExpiresAt: "2026-01-03T00:00:00Z"},
		{Name: "switch", Address: "10.0.0.2"},
	}}, func(context.Context) func(string) bool { return func(string) bool { return false } })

	got := deviceCertInfos(context.Background(), source, 14*24*time.Hour, now, nil)
	if len(got) != 1 || got[0].Domain != "router (10.0.0.1)" || got[0].Status != certStatusExpiringSoon {
		t.Fatalf("infos = %+v", got)
	}
	fact, alert := CertExpiryPolicy{}.assess(got[0], now, time.Hour, false)
	if !alert || !fact.Device || fact.Action != CertActionReplace {
		t.Fatalf("fact = %+v, alert = %v", fact, alert)
	}
	if links := BuildCertLinks("https://app.example", fact, ""); links.Primary != "https://app.example/homelab" {
		t.Fatalf("link = %q", links.Primary)
	}
}
