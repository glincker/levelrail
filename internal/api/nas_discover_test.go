package api

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/nas/discover"
)

func TestNASDiscover(t *testing.T) {
	lan := &net.IPNet{IP: net.IPv4(192, 168, 1, 5), Mask: net.CIDRMask(24, 32)}
	public := &net.IPNet{IP: net.IPv4(203, 0, 113, 5), Mask: net.CIDRMask(24, 32)}
	prevNets, prevBox, prevScan := hostInterfaceNets, nasInContainer, nasScan
	t.Cleanup(func() { hostInterfaceNets, nasInContainer, nasScan = prevNets, prevBox, prevScan })

	inContainer := false
	nets := map[string][]*net.IPNet{"eth0": {lan, public}, "wg0": {lan}}
	hostInterfaceNets = func() map[string][]*net.IPNet { return nets }
	nasInContainer = func() bool { return inContainer }

	started, release := make(chan struct{}), make(chan struct{})
	nasScan = func(_ context.Context, o discover.Options) discover.Result {
		if len(o.Interfaces) != 1 || o.Workers != 64 || o.MaxHosts != 512 {
			t.Errorf("options = %+v", o)
		}
		close(started)
		<-release
		return discover.Result{Hosts: []discover.Host{{IP: "192.168.1.9", Services: []string{discover.ServiceSMB}}}}
	}
	rt, db := newDoctorTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	handler := rt.Handler()
	call := func(method string) (int, string) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, authedRequest(t, cookie, method, "/api/v1/network-shares/discover", ""))
		return rec.Code, rec.Body.String()
	}

	first := make(chan string)
	go func() {
		_, body := call(http.MethodPost)
		first <- body
	}()
	<-started
	if code, _ := call(http.MethodPost); code != http.StatusConflict {
		t.Errorf("second scan = %d, want 409", code)
	}
	close(release)
	if body := <-first; !strings.Contains(body, `"192.168.1.9"`) || !strings.Contains(body, `"192.168.1.0/24"`) {
		t.Errorf("scan body = %s", body)
	}

	inContainer = true
	if _, body := call(http.MethodPost); !strings.Contains(body, nasLimitedContainer) {
		t.Errorf("container body = %s", body)
	}
	inContainer, nets = false, map[string][]*net.IPNet{"eth0": {public}}
	if _, body := call(http.MethodGet); !strings.Contains(body, nasLimitedNoSubnet) {
		t.Errorf("public only body = %s", body)
	}
}
