package runtimesettings

import (
	"testing"
	"time"
)

func TestIngressIPHostingSettings(t *testing.T) {
	svc := New(newFakeStore(), envOf(nil))
	ctx := t.Context()
	if got := svc.IPHosting(ctx); got != IPHostingOff {
		t.Fatalf("ip hosting default = %q", got)
	}
	if got := svc.String(ctx, KeyIngressIPCertProfile); got != "shortlived" {
		t.Fatalf("profile default = %q", got)
	}
	if got := svc.List(ctx, KeyIngressIPLANAddresses); len(got) != 1 || got[0] != IPLANAuto {
		t.Fatalf("lan default = %v", got)
	}
	if got := svc.IPRenewAlert(ctx); got != 48*time.Hour {
		t.Fatalf("renew alert default = %v", got)
	}
	if !svc.WeakensTo(ctx, KeyIngressIPHosting, raw(`"public"`)) {
		t.Error("turning ip hosting on should ask for confirmation")
	}
	seeded := New(newFakeStore(), envOf(map[string]string{"APP_INGRESS_IP_HOSTING": "lan", "APP_INGRESS_IP_RENEW_ALERT_HOURS": "12"}))
	if seeded.IPHosting(ctx) != IPHostingLAN || seeded.IPRenewAlert(ctx) != 12*time.Hour {
		t.Errorf("env seed ignored: %q %v", seeded.IPHosting(ctx), seeded.IPRenewAlert(ctx))
	}
	for _, bad := range []string{"8.8.8.8", "fd00::1", "host"} {
		if lanAddressCheck(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
