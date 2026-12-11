package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/modedetect"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func privateAccessFixture(t *testing.T, enabled bool, ifaces []modedetect.Interface) (*Router, *http.Cookie, *store.DB) {
	t.Helper()
	prev := privateAccessInterfaces
	privateAccessInterfaces = func() []modedetect.Interface { return ifaces }
	t.Cleanup(func() { privateAccessInterfaces = prev })
	rt, db := newTestRouter(t)
	env := map[string]string{}
	if enabled {
		env["APP_PRIVATE_ACCESS_ENABLED"] = "true"
	}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	port := 24100
	for _, svc := range []store.DesiredService{
		{Name: "direct", Image: "i:1", Port: 3000, HostPort: &port, BindAddress: "public"},
		{Name: "proxied", Image: "i:1", Port: 3000, Domains: []string{"p.example.com"}},
	} {
		if err := db.SaveDesiredService(context.Background(), svc); err != nil {
			t.Fatal(err)
		}
	}
	return rt, loginTestSession(t, rt, db), db
}

var tailnetIface = []modedetect.Interface{{Name: "tailscale0", Addrs: []netip.Addr{netip.MustParseAddr("100.101.2.3")}}}

func privateAccessCall(t *testing.T, rt *Router, c *http.Cookie, method, path, body string) (*httptest.ResponseRecorder, privateAccessResource) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, c, method, path, body))
	var res privateAccessResource
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	return rec, res
}

func TestPrivateAccessFailsClosedWithoutALink(t *testing.T) {
	rt, c, _ := privateAccessFixture(t, true, nil)
	rec, res := privateAccessCall(t, rt, c, http.MethodGet, "/api/v1/system/private-access", "")
	if rec.Code != 200 || res.Detected || len(res.Public) == 0 {
		t.Fatalf("status: %d %+v", rec.Code, res)
	}
	rec, _ = privateAccessCall(t, rt, c, http.MethodPost, "/api/v1/system/private-access/apply", `{"apps":["direct"]}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("apply without a link: %d", rec.Code)
	}
}

func TestPrivateAccessApplyNeedsTheSettingAndKeepsRoutes(t *testing.T) {
	rt, c, _ := privateAccessFixture(t, false, tailnetIface)
	rec, _ := privateAccessCall(t, rt, c, http.MethodPost, "/api/v1/system/private-access/apply", `{"apps":["direct"]}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "privateaccess.enabled") {
		t.Fatalf("disabled apply: %d %s", rec.Code, rec.Body.String())
	}
	rt2, c2, db2 := privateAccessFixture(t, true, tailnetIface)
	_, before := privateAccessCall(t, rt2, c2, http.MethodGet, "/api/v1/system/private-access", "")
	if before.Address != "100.101.2.3" || len(before.Public) != 2 {
		t.Fatalf("before: %+v", before)
	}
	rec, _ = privateAccessCall(t, rt2, c2, http.MethodPost, "/api/v1/system/private-access/apply", `{"apps":["direct","proxied"]}`)
	var out privateAccessApplyResult
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || len(out.Applied) != 1 || len(out.Skipped) != 1 || !out.Diff.Unchanged() || len(out.Diff.Removed) != 1 {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	svc, err := db2.GetDesiredService(context.Background(), "direct")
	if err != nil || svc.BindAddress != "100.101.2.3" {
		t.Fatalf("bind: %v %+v", err, svc)
	}
	_, after := privateAccessCall(t, rt2, c2, http.MethodGet, "/api/v1/system/private-access?baseline="+before.PublicFingerprint, "")
	if after.Unchanged == nil || *after.Unchanged || len(after.URLs) != 1 {
		t.Fatalf("after: %+v", after)
	}
}

func TestPrivateAccessRevertRestoresAndFlagsStale(t *testing.T) {
	rt, c, db := privateAccessFixture(t, true, tailnetIface)
	rec, _ := privateAccessCall(t, rt, c, http.MethodPost, "/api/v1/system/private-access/apply", `{"apps":["direct"]}`)
	if rec.Code != 200 {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body.String())
	}
	_, res := privateAccessCall(t, rt, c, http.MethodGet, "/api/v1/system/private-access", "")
	if len(res.Rebound) != 1 || res.Rebound[0].Stale {
		t.Fatalf("rebound while the link is up: %+v", res.Rebound)
	}
	privateAccessInterfaces = func() []modedetect.Interface { return nil }
	_, res = privateAccessCall(t, rt, c, http.MethodGet, "/api/v1/system/private-access", "")
	if len(res.Rebound) != 1 || !res.Rebound[0].Stale || res.Rebound[0].Hint != "revert" {
		t.Fatalf("stale after the link vanished: %+v", res.Rebound)
	}
	rec, _ = privateAccessCall(t, rt, c, http.MethodPost, "/api/v1/system/private-access/revert", `{"apps":["direct","proxied"]}`)
	var out privateAccessRevertResult
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if rec.Code != 200 || len(out.Reverted) != 1 || len(out.Skipped) != 1 {
		t.Fatalf("revert: %d %s", rec.Code, rec.Body.String())
	}
	svc, err := db.GetDesiredService(context.Background(), "direct")
	if err != nil || svc.BindAddress != "public" {
		t.Fatalf("bind after revert: %v %+v", err, svc)
	}
	_, res = privateAccessCall(t, rt, c, http.MethodGet, "/api/v1/system/private-access", "")
	if len(res.Rebound) != 0 {
		t.Fatalf("nothing is rebound after a revert: %+v", res.Rebound)
	}
	rec, _ = privateAccessCall(t, rt, c, http.MethodPost, "/api/v1/system/private-access/revert", `{"apps":["direct"]}`)
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Reverted) != 0 {
		t.Fatalf("second revert must do nothing: %s", rec.Body.String())
	}
}
