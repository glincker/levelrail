package api

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/netscan"
)

func TestScanNetworkDevicesRefusesPublicRange(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	prev := localNetworks
	localNetworks = func() ([]netscan.LocalNetwork, error) {
		return []netscan.LocalNetwork{{Interface: "eth0", Address: netip.MustParsePrefix("192.168.1.20/24")}}, nil
	}
	t.Cleanup(func() { localNetworks = prev })

	req := httptest.NewRequest(http.MethodPost, "/api/v1/network-devices/scan", strings.NewReader(`{"cidr":"8.8.8.0/24"}`))
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
}
