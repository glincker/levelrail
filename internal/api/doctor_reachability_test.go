package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type reachFakeDialer struct{ open map[string]bool }

func (f reachFakeDialer) DialContext(_ context.Context, _, addr string) (net.Conn, error) {
	if f.open[addr] {
		c, s := net.Pipe()
		_ = s.Close()
		return c, nil
	}
	return nil, errors.New("refused")
}

func TestReachabilityReportDialbackOff(t *testing.T) {
	rt := &Router{dashboardListenAddr: ":8080", doctorHTTPPort: 80, doctorHTTPSPort: 443}
	rt.interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("10.0.0.5"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	deps := reachabilityDeps{dialer: reachFakeDialer{open: map[string]bool{"127.0.0.1:8080": true, "10.0.0.5:8080": true, "127.0.0.1:80": true, "10.0.0.5:80": true}}}
	rep := rt.buildReachability(t.Context(), deps)
	if len(rep.Ports) != 3 || rep.DialbackEnabled || !rep.Ports[0].Listening || rep.Ports[2].Listening {
		t.Fatalf("report = %+v", rep)
	}
	if rep.Status != doctorStatusWarn || !strings.Contains(rep.Message, "https 443") {
		t.Fatalf("status = %s %s", rep.Status, rep.Message)
	}
}

func TestHandleDoctorReachabilityVerdict(t *testing.T) {
	rt := &Router{dashboardListenAddr: ":8080", doctorHTTPPort: 1, doctorHTTPSPort: 2}
	rt.interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("127.0.0.2"), Mask: net.CIDRMask(8, 32)}}, nil
	}
	w := httptest.NewRecorder()
	rt.handleDoctorReachability(w, httptest.NewRequest(http.MethodGet, "/api/v1/doctor/reachability", nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if v, _ := body["verdict"].(string); v == "" {
		t.Fatalf("no verdict in %s", w.Body.String())
	}
	if next, _ := body["next_step"].(string); next == "" {
		t.Fatalf("no next_step in %s", w.Body.String())
	}
}
