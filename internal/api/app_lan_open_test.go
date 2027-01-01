package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/exposure"
	"github.com/glincker/levelrail/internal/store"
)

func lanOpenFakes(t *testing.T, cidrs ...string) {
	t.Helper()
	prevNets, prevRoute, prevPorts, prevDial := hostInterfaceNets, hostDefaultRouteIface, hostListeningPorts, lanOpenAnswers
	hostInterfaceNets = func() map[string][]*net.IPNet {
		out := map[string][]*net.IPNet{}
		for _, c := range cidrs {
			name, cidr := "eth0", c
			if n, rest, ok := strings.Cut(c, "="); ok {
				name, cidr = n, rest
			}
			ip, ipn, err := net.ParseCIDR(cidr)
			if err != nil {
				t.Fatal(err)
			}
			out[name] = append(out[name], &net.IPNet{IP: ip, Mask: ipn.Mask})
		}
		return out
	}
	hostDefaultRouteIface = func() string { return "" }
	hostListeningPorts = func() []int { return nil }
	lanOpenAnswers = func(context.Context, string) bool { return false }
	t.Cleanup(func() {
		hostInterfaceNets, hostDefaultRouteIface, hostListeningPorts, lanOpenAnswers = prevNets, prevRoute, prevPorts, prevDial
	})
}

func lanOpenRouter(t *testing.T, apps ...store.DesiredService) (*Router, *store.DB, *http.Cookie, *fakeIptables, *exposureLister) {
	t.Helper()
	lanOpenFakes(t, "192.168.1.20/24")
	rt, db := newTestRouter(t)
	ipt, ls := &fakeIptables{}, &exposureLister{}
	rt.exposure = exposure.NewFakeManager("acme:", []int{22, 80, 443}, ipt.run, func(string) (string, error) { return "/sbin/iptables", nil }, "linux")
	rt.exposureStore, rt.containers = db, ls
	for _, s := range apps {
		if err := db.SaveDesiredService(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	return rt, db, loginTestSession(t, rt, db), ipt, ls
}

var lanWeb = store.DesiredService{Name: "web", Image: "i:1", Port: 3000}

func lanOpenDo(t *testing.T, rt *Router, cookie *http.Cookie, method, app, body string) (int, lanOpenResource) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, "/api/v1/apps/"+app+"/open-network", body))
	var res lanOpenResource
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	return rec.Code, res
}

func TestLANOpen_ExpiryRestoresAfterRestart(t *testing.T) {
	rt, db, cookie, ipt, ls := lanOpenRouter(t, lanWeb)
	ctx := context.Background()
	code, res := lanOpenDo(t, rt, cookie, http.MethodPost, "web", `{"for":"10m"}`)
	if code != 200 || !res.Active || res.Ready || res.Address != "192.168.1.20" || res.Restore == nil || res.Restore.HostPort != nil {
		t.Fatalf("open: %d %+v", code, res)
	}
	rule, ok := rt.exposureRule(ctx, "web")
	if !ok || rule.SourceCIDR != "192.168.1.0/24" {
		t.Fatalf("rule not limited to the subnet: %+v", rule)
	}
	if got := strings.Join(ipt.rules, "\n"); !strings.Contains(got, "-s 192.168.1.0/24") || !strings.Contains(got, "-j DROP") {
		t.Fatalf("docker chain not restricted: %s", got)
	}
	if o, _ := db.GetAppLANOpen(ctx, "web"); o == nil || o.OpenedBy == "" {
		t.Fatalf("opened by not recorded: %+v", o)
	}
	if n, err := rt.SweepLANOpens(ctx, time.Now()); n != 0 || err != nil {
		t.Fatalf("early sweep: %d %v", n, err)
	}
	ls.states = []docker.ContainerState{{Name: "web", Running: true, Ports: []docker.PortBinding{{HostIP: res.Address, HostPort: res.HostPort, ContainerPort: 3000, Protocol: "tcp"}}}}
	// A second router over the same database stands in for a restarted control plane.
	rt2, _ := newTestRouter(t)
	rt2.apps, rt2.firewallRules, rt2.auditLog = rt.apps, rt.firewallRules, rt.auditLog
	rt2.exposure, rt2.exposureStore, rt2.containers = rt.exposure, rt.exposureStore, ls
	if n, err := rt2.SweepLANOpens(ctx, time.Now().Add(11*time.Minute)); n != 1 || err != nil {
		t.Fatalf("expiry sweep: %d %v", n, err)
	}
	svc, _ := db.GetDesiredService(ctx, "web")
	if svc.HostPort != nil || !isLoopbackBind(svc.BindAddress) {
		t.Fatalf("not restored: %+v %v", svc.BindAddress, svc.HostPort)
	}
	if _, ok := rt.exposureRule(ctx, "web"); ok {
		t.Fatal("firewall rule left behind")
	}
	if len(ipt.rules) == 0 {
		t.Fatal("restriction lifted while the container still publishes the port")
	}
	ls.states = nil
	if _, err := rt2.SweepLANOpens(ctx, time.Now()); err != nil || len(ipt.rules) != 0 {
		t.Fatalf("restriction not released: %v %v", err, ipt.rules)
	}
}

func TestLANOpen_ManualChangeSurvivesClose(t *testing.T) {
	rt, db, cookie, _, _ := lanOpenRouter(t, lanWeb)
	ctx := context.Background()
	_, opened := lanOpenDo(t, rt, cookie, http.MethodPost, "web", "")
	svc, _ := db.GetDesiredService(ctx, "web")
	svc.BindAddress = "public"
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	if code, res := lanOpenDo(t, rt, cookie, http.MethodDelete, "web", ""); code != 200 || res.Active {
		t.Fatalf("close: %d %+v", code, res)
	}
	got, _ := db.GetDesiredService(ctx, "web")
	if got.BindAddress != "public" || got.HostPort == nil || *got.HostPort != opened.HostPort {
		t.Fatalf("manual change clobbered: %q %v", got.BindAddress, got.HostPort)
	}
	if _, ok := rt.exposureRule(ctx, "web"); ok {
		t.Fatal("opening rule outlived a close that was not a takeover")
	}
}

func TestLANOpen_Refusals(t *testing.T) {
	rt, db, cookie, ipt, _ := lanOpenRouter(t, lanWeb,
		store.DesiredService{Name: "worker", Image: "i:1"},
		store.DesiredService{Name: "open", Image: "i:1", Port: 3000, BindAddress: "public"})
	ctx := context.Background()
	check := func(app, body string, want int, blocked string) {
		t.Helper()
		if code, _ := lanOpenDo(t, rt, cookie, http.MethodPost, app, body); code != want {
			t.Fatalf("%s %s: got %d want %d", app, body, code, want)
		}
		if _, res := lanOpenDo(t, rt, cookie, http.MethodGet, app, ""); blocked != "" && (res.Blocked != blocked || res.Reason == "") {
			t.Fatalf("%s: blocked %q reason %q, want %q", app, res.Blocked, res.Reason, blocked)
		}
	}
	check("worker", "", 409, lanOpenBlockedNotHTTP)
	check("open", "", 409, lanOpenBlockedReachable)
	check("web", `{"for":"48h"}`, 400, "")
	t.Setenv("APP_DESKTOP_MODE", "true")
	check("web", "", 409, lanOpenBlockedManagedVM)
	t.Setenv("APP_DESKTOP_MODE", "")
	for _, nets := range []string{"203.0.113.7/24", "10.0.0.5/32", "cni0=10.0.0.5/24", "virbr0=192.168.122.1/24"} {
		lanOpenFakes(t, nets)
		check("web", "", 409, lanOpenBlockedNoLAN)
	}
	lanOpenFakes(t, "ens3=10.1.0.5/24", "eth1=192.168.7.2/24")
	hostDefaultRouteIface = func() string { return "eth1" }
	if ip, subnet := privateLANNetwork(); ip != "192.168.7.2" || subnet != "192.168.7.0/24" {
		t.Fatalf("default route not preferred: %s %s", ip, subnet)
	}
	rt.exposure = exposure.NewFakeManager("acme:", nil, ipt.run, func(string) (string, error) { return "", errors.New("missing") }, "linux")
	check("web", "", 409, lanOpenBlockedFirewall)
	rt.exposure = nil
	check("web", "", 409, lanOpenBlockedFirewall)
	if rules, _ := db.ListFirewallRules(ctx); len(rules) != 0 {
		t.Fatalf("refusals wrote rules: %v", rules)
	}
	remote := &store.DesiredService{Name: "far", Image: "i:1", Port: 3000, NodeID: "node-2"}
	if _, block := rt.planLANOpen(ctx, remote); block == nil || block.code != lanOpenBlockedRemoteNode {
		t.Fatalf("remote node not refused: %+v", block)
	}
}

func TestLANOpen_UnenforcedOrDeletedIsClosed(t *testing.T) {
	rt, db, cookie, _, _ := lanOpenRouter(t, lanWeb)
	ctx := context.Background()
	_, opened := lanOpenDo(t, rt, cookie, http.MethodPost, "web", "")
	if err := db.DeleteExposureRestriction(ctx, opened.HostPort, "tcp"); err != nil {
		t.Fatal(err)
	}
	if n, err := rt.SweepLANOpens(ctx, time.Now()); n != 1 || err != nil {
		t.Fatalf("unenforced opening kept: %d %v", n, err)
	}
	lanOpenDo(t, rt, cookie, http.MethodPost, "web", "")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web", ""))
	if o, _ := db.GetAppLANOpen(ctx, "web"); rec.Code >= 300 || o != nil {
		t.Fatalf("delete left the opening: %d %s %+v", rec.Code, rec.Body.String(), o)
	}
	if _, ok := rt.exposureRule(ctx, "web"); ok {
		t.Fatal("delete left the rule")
	}
}

func TestLANOpen_EmptyIncarnationRestores(t *testing.T) {
	if !sameIncarnation("abc", "") || !sameIncarnation("", "abc") || sameIncarnation("abc", "def") {
		t.Fatal("incarnation match")
	}
}

func TestAppExposure_NeverWidensSpecificBind(t *testing.T) {
	hp := 21000
	rt, db, cookie, _, _ := lanOpenRouter(t, store.DesiredService{Name: "pinned", Image: "i:1", Port: 3000, BindAddress: "10.9.9.9", HostPort: &hp}, lanWeb)
	ctx := context.Background()
	if code, body := exposureCall(t, rt, cookie, http.MethodPut, "/api/v1/apps/pinned/exposure", `{"host_port":21001}`); code != 200 {
		t.Fatalf("put: %d %s", code, body)
	}
	if got, _ := db.GetDesiredService(ctx, "pinned"); got.BindAddress != "10.9.9.9" {
		t.Fatalf("widened: %q", got.BindAddress)
	}
	_, opened := lanOpenDo(t, rt, cookie, http.MethodPost, "web", "")
	if code, body := exposureCall(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/exposure", `{"container_port":3001}`); code != 200 {
		t.Fatalf("container port: %d %s", code, body)
	}
	if o, _ := db.GetAppLANOpen(ctx, "web"); o == nil {
		t.Fatal("a container port change made the opening permanent")
	}
	moved := fmt.Sprintf(`{"host_port":%d}`, opened.HostPort+1)
	if code, out := exposureCall(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/exposure", moved); code != 409 {
		t.Fatalf("port change during an opening: %d %s", code, out)
	}
	body := fmt.Sprintf(`{"mode":"direct","host_port":%d}`, opened.HostPort+1)
	if code, out := exposureCall(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/exposure/preview", body); code != 200 || !strings.Contains(out, `"kind":"bind_address","from":"192.168.1.20","to":"public"`) {
		t.Fatalf("bind change not listed: %d %s", code, out)
	}
	if code, out := exposureCall(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/exposure", body); code != 200 {
		t.Fatalf("takeover: %d %s", code, out)
	}
	got, _ := db.GetDesiredService(ctx, "web")
	rule, ok := rt.exposureRule(ctx, "web")
	if got.BindAddress != "public" || !ok || rule.SourceCIDR != "" {
		t.Fatalf("takeover: %q %+v", got.BindAddress, rule)
	}
	if rows, _ := db.ListExposureRestrictions(ctx); len(rows) != 0 {
		t.Fatalf("restriction survived explicit takeover: %v", rows)
	}
}

func TestLANOpen_AgentRefused(t *testing.T) {
	for _, pattern := range []string{"POST /api/v1/apps/{name}/open-network", "DELETE /api/v1/apps/{name}/open-network"} {
		allowed, _, err := evaluateAgentAccess(store.AIControlSettings{Mode: store.AIControlModeAdmin}, true,
			agentRequest{Ability: AbilityWriteSensitive, Method: http.MethodPost, Pattern: pattern}, nil)
		if allowed || err != nil {
			t.Fatalf("%s allowed for an agent: %v", pattern, err)
		}
	}
}

func TestLANOpen_PreviewProbesAreCached(t *testing.T) {
	rt, _ := newTestRouter(t)
	ctx := context.Background()
	runs := 0
	run := func() string { runs++; return "" }
	rt.lanProbe(ctx, true, "k", run)
	rt.lanProbe(ctx, true, "k", run)
	if runs != 1 {
		t.Fatalf("preview probed %d times", runs)
	}
	rt.lanProbe(ctx, false, "k", run)
	t.Setenv(envLANOpenProbeTTL, "0s")
	rt.lanProbe(ctx, true, "k", run)
	if runs != 3 {
		t.Fatalf("fresh probes = %d", runs)
	}
}

func TestClone_DropsSpecificBind(t *testing.T) {
	for in, want := range map[string]string{"192.168.1.20": "", "public": "public", "private": "private", "": ""} {
		src := store.DesiredService{Name: "web", Image: "i:1", Port: 3000, BindAddress: in}
		if got := cloneDesiredService(src, "copy", nil).BindAddress; got != want {
			t.Errorf("clone of %q: %q", in, got)
		}
		plan := &projectClonePlan{}
		_, got := cloneService(src, nil, map[string]string{"web": "copy"}, projectCloneInclude{Settings: true}, "x", plan)
		if got.BindAddress != want {
			t.Errorf("project clone of %q: %q", in, got.BindAddress)
		}
	}
}

// An opening waits for an app deploy that passed its port check but has not saved yet, then picks another port.
func TestLANOpen_PickWaitsForAppSave(t *testing.T) {
	rt, db, cookie, _, _ := lanOpenRouter(t, lanWeb)
	ctx := context.Background()
	lo, hi := exposurePortRange(osGetenv)
	pin, _ := pickHostPort("web", lo, hi, nil)
	rival := store.DesiredService{Name: "rival", Image: "i:1", Port: 80, HostPort: &pin}
	release, err := rt.AdmitPublishedPorts(ctx, rival)
	if err != nil {
		t.Fatal(err)
	}
	req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/open-network", "")
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		done <- rec
	}()
	select {
	case rec := <-done:
		release()
		t.Fatalf("open answered %d while an app deploy held the port", rec.Code)
	case <-time.After(200 * time.Millisecond):
	}
	err = db.SaveDesiredService(ctx, rival)
	release()
	if err != nil {
		t.Fatal(err)
	}
	rec := <-done
	var res lanOpenResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || res.HostPort == 0 || res.HostPort == pin {
		t.Fatalf("open = %d %s, want a port other than %d", rec.Code, rec.Body.String(), pin)
	}
}
