package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/exposure"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func lanSettings(t *testing.T, rt *Router, db *store.DB) {
	t.Helper()
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
}

func lanSetUnrestricted(t *testing.T, rt *Router, value string) {
	t.Helper()
	if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyLANOpenAllowUnrestricted, json.RawMessage(value), "test"); err != nil {
		t.Fatal(err)
	}
}

// lanUnsupportedRouter stands in for a host without any DOCKER-USER chain, such as macOS.
func lanUnsupportedRouter(t *testing.T) (*Router, *store.DB, *http.Cookie, *fakeIptables, *exposureLister) {
	t.Helper()
	rt, db, cookie, ipt, ls := lanOpenRouter(t, lanWeb)
	rt.exposure = exposure.NewFakeManager("acme:", nil, ipt.run, func(string) (string, error) { return "", errors.New("missing") }, "darwin")
	lanSettings(t, rt, db)
	return rt, db, cookie, ipt, ls
}

func TestLANOpen_BehindNATKeepsRestriction(t *testing.T) {
	rt, _, cookie, ipt, _ := lanOpenRouter(t, lanWeb)
	rt.publicHost = "203.0.113.7"
	_, pre := lanOpenDo(t, rt, cookie, http.MethodGet, "web", "")
	if !pre.Available || pre.Unrestricted || !strings.Contains(strings.Join(pre.Warnings, ","), lanOpenWarningNAT) || pre.NATReason == "" {
		t.Fatalf("preview: %+v", pre)
	}
	code, res := lanOpenDo(t, rt, cookie, http.MethodPost, "web", "")
	if code != 200 || !res.Active || res.Unrestricted || !strings.Contains(strings.Join(res.Warnings, ","), lanOpenWarningNAT) {
		t.Fatalf("open: %d %+v", code, res)
	}
	if got := strings.Join(ipt.rules, "\n"); !strings.Contains(got, "-s 192.168.1.0/24") || !strings.Contains(got, "-j DROP") {
		t.Fatalf("not restricted: %s", got)
	}
}

func TestLANOpen_LinuxEnforcementFailureStaysClosed(t *testing.T) {
	rt, db, cookie, ipt, _ := lanOpenRouter(t, lanWeb)
	lanSettings(t, rt, db)
	lanSetUnrestricted(t, rt, `true`)
	rt.publicHost = "203.0.113.7"
	rt.exposure = exposure.NewFakeManager("acme:", nil, ipt.run, func(string) (string, error) { return "", errors.New("missing") }, "linux")
	code, _ := lanOpenDo(t, rt, cookie, http.MethodPost, "web", `{"allow_unrestricted":true}`)
	_, res := lanOpenDo(t, rt, cookie, http.MethodGet, "web", "")
	if code != 409 || res.Available || res.Blocked != lanOpenBlockedFirewall {
		t.Fatalf("linux failure opened: %d %+v", code, res)
	}
	rt.exposure = nil
	if code, _ := lanOpenDo(t, rt, cookie, http.MethodPost, "web", `{"allow_unrestricted":true}`); code != 409 {
		t.Fatalf("unconfigured opened: %d", code)
	}
}

func TestLANOpen_UnrestrictedRules(t *testing.T) {
	rt, db, cookie, ipt, ls := lanUnsupportedRouter(t)
	ctx := context.Background()
	code, _ := lanOpenDo(t, rt, cookie, http.MethodPost, "web", `{"allow_unrestricted":true}`)
	_, res := lanOpenDo(t, rt, cookie, http.MethodGet, "web", "")
	if code != 409 || res.Blocked != lanOpenBlockedUnrestrictedOff {
		t.Fatalf("setting off: %d %+v", code, res)
	}
	lanSetUnrestricted(t, rt, `true`)
	_, res = lanOpenDo(t, rt, cookie, http.MethodGet, "web", "")
	if !res.Available || !res.Unrestricted || res.MaxSeconds != 3600 || res.DefaultSeconds != 3600 || !strings.Contains(strings.Join(res.Warnings, ","), lanOpenWarningUnrestricted) {
		t.Fatalf("preview: %+v", res)
	}
	if code, _ := lanOpenDo(t, rt, cookie, http.MethodPost, "web", ""); code != 409 {
		t.Fatalf("opened without confirmation: %d", code)
	}
	if code, _ := lanOpenDo(t, rt, cookie, http.MethodPost, "web", `{"allow_unrestricted":true,"for":"2h"}`); code != 400 {
		t.Fatalf("over the unrestricted maximum: %d", code)
	}
	for _, nets := range []string{"203.0.113.7/24", "0.0.0.0/0"} {
		lanOpenFakes(t, nets)
		if code, _ := lanOpenDo(t, rt, cookie, http.MethodPost, "web", `{"allow_unrestricted":true}`); code != 409 {
			t.Fatalf("%s opened: %d", nets, code)
		}
	}
	lanOpenFakes(t, "192.168.1.20/24")
	t.Setenv("APP_DESKTOP_MODE", "true")
	if code, _ := lanOpenDo(t, rt, cookie, http.MethodPost, "web", `{"allow_unrestricted":true}`); code != 409 {
		t.Fatalf("managed VM opened: %d", code)
	}
	t.Setenv("APP_DESKTOP_MODE", "")
	code, res = lanOpenDo(t, rt, cookie, http.MethodPost, "web", `{"allow_unrestricted":true}`)
	if code != 200 || !res.Active || !res.Unrestricted || res.Address != "192.168.1.20" {
		t.Fatalf("open: %d %+v", code, res)
	}
	svc, _ := db.GetDesiredService(ctx, "web")
	rows, _ := db.ListExposureRestrictions(ctx)
	if svc.BindAddress != "192.168.1.20" || len(rows) != 0 || len(ipt.rules) != 0 {
		t.Fatalf("bind %q rows %v rules %v", svc.BindAddress, rows, ipt.rules)
	}
	if _, ok := rt.exposureRule(ctx, "web"); ok {
		t.Fatal("a subnet rule was recorded for an unlimited opening")
	}
	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		found = found || (e.Action == auditActionLANOpenUnrestricted && strings.Contains(e.Detail, `"unrestricted":true`))
	}
	if !found {
		t.Fatalf("no unrestricted audit row: %+v", entries)
	}
	if n, err := rt.SweepLANOpens(ctx, time.Now()); n != 0 || err != nil {
		t.Fatalf("early sweep: %d %v", n, err)
	}
	reopen := func() {
		t.Helper()
		if code, _ := lanOpenDo(t, rt, cookie, http.MethodPost, "web", `{"allow_unrestricted":true}`); code != 200 {
			t.Fatalf("reopen: %d", code)
		}
	}
	closes := func(why string) {
		t.Helper()
		if n, err := rt.SweepLANOpens(ctx, time.Now()); n != 1 || err != nil {
			t.Fatalf("%s kept open: %d %v", why, n, err)
		}
	}
	lanSetUnrestricted(t, rt, `false`)
	closes("setting turned off")
	lanSetUnrestricted(t, rt, `true`)
	reopen()
	lanOpenFakes(t, "192.168.1.20/16")
	closes("network changed")
	lanOpenFakes(t, "192.168.1.20/24")
	reopen()
	o, _ := db.GetAppLANOpen(ctx, "web")
	ls.states = []docker.ContainerState{{Name: "web", Running: true, Ports: []docker.PortBinding{{HostIP: "0.0.0.0", HostPort: o.HostPort, ContainerPort: 3000, Protocol: "tcp"}}}}
	closes("wildcard publish")
}

func TestLANOpen_UnrestrictedSettingIsAgentSafety(t *testing.T) {
	for _, key := range []string{runtimesettings.KeyLANOpenAllowUnrestricted, runtimesettings.KeyLANOpenUnrestrictedMaxDuration, KeyLANOpenMaxDuration} {
		for _, m := range []string{http.MethodPut, http.MethodDelete} {
			if !agentSafetySettingWrite(m, runtimeSettingsPath+key) {
				t.Errorf("agents may %s %s", m, key)
			}
		}
	}
	svc := runtimesettings.New(nil, func(string) (string, bool) { return "", false })
	if !svc.WeakensTo(context.Background(), runtimesettings.KeyLANOpenAllowUnrestricted, json.RawMessage(`true`)) {
		t.Error("turning it on must ask for confirmation")
	}
}
