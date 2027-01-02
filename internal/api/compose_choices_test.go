package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const composeWithPort = "services:\n  web:\n    image: nginx:1.27\n    ports:\n      - \"80\"\n"

func (h *composeEditHarness) postChoices(asToken bool, query string, choices ...compose.PortChoice) (int, string) {
	h.t.Helper()
	body, err := json.Marshal(map[string]any{"compose_yaml": composeWithPort, "choices": choices})
	if err != nil {
		h.t.Fatal(err)
	}
	req := authedRequest(h.t, h.cookie, http.MethodPost, "/api/v1/apps/shop/compose"+query, string(body))
	if asToken {
		req.Header.Del("Cookie")
		req.Header.Set("Authorization", "Bearer "+h.token)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := serve(h.rt, req)
	return rec.Code, rec.Body.String()
}

func TestComposeRedeployKeepsHandSetExposure(t *testing.T) {
	t.Parallel()
	h := newComposeEditHarness(t)
	if code, body := h.postChoices(false, ""); code != http.StatusOK {
		t.Fatalf("deploy = %d %s", code, body)
	}
	svc := h.web()
	hostPort := 38123
	svc.HostPort, svc.BindAddress, svc.Domains = &hostPort, "public", []string{"shop.example.com"}
	if err := h.db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	if code, body := h.postChoices(false, "?base_revision=1"); code != http.StatusOK {
		t.Fatalf("redeploy = %d %s", code, body)
	}
	got := h.web()
	if got.HostPort == nil || *got.HostPort != hostPort || got.BindAddress != "public" || !slices.Equal(got.Domains, svc.Domains) {
		t.Fatalf("service = %+v, want the hand-set port, bind and domain", got)
	}
}

func TestComposePortChoiceRefusals(t *testing.T) {
	t.Parallel()
	keep := func(bind string) compose.PortChoice {
		return compose.PortChoice{Service: "web", ContainerPort: 80, Mode: compose.PortModeKeep, HostPort: 38124, Bind: bind}
	}
	for name, tc := range map[string]struct {
		asToken bool
		choices []compose.PortChoice
		want    int
	}{
		"deploy-only token opens a port": {true, []compose.PortChoice{keep("public")}, http.StatusForbidden},
		"lan bind":                       {false, []compose.PortChoice{keep(compose.PortBindLAN)}, http.StatusBadRequest},
		"same port twice":                {false, []compose.PortChoice{keep("private"), keep("public")}, http.StatusBadRequest},
		"unknown port": {false, []compose.PortChoice{{Service: "web", ContainerPort: 9, Mode: compose.PortModeSkip}},
			http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newComposeEditHarness(t)
			if code, body := h.postChoices(tc.asToken, "", tc.choices...); code != tc.want {
				t.Fatalf("deploy = %d %s, want %d", code, body, tc.want)
			}
			if _, err := h.db.GetDesiredService(t.Context(), "shop-web"); err == nil {
				t.Fatal("a refused deploy saved a service")
			}
		})
	}
}

func TestComposePortChoiceSurvivesRedeploy(t *testing.T) {
	t.Parallel()
	h := newComposeEditHarness(t)
	choice := compose.PortChoice{Service: "web", ContainerPort: 80, Mode: compose.PortModeKeep, HostPort: 38125, Bind: "private"}
	if code, body := h.postChoices(false, "", choice); code != http.StatusOK {
		t.Fatalf("deploy = %d %s", code, body)
	}
	if code, body := h.postChoices(false, "?base_revision=1"); code != http.StatusOK {
		t.Fatalf("redeploy = %d %s", code, body)
	}
	if got := h.web(); got.HostPort == nil || *got.HostPort != choice.HostPort {
		t.Fatalf("service = %+v, want host port %d", got, choice.HostPort)
	}
}

func keepChoice(hostPort int, proto, bind string) compose.PortChoice {
	return compose.PortChoice{Service: "web", ContainerPort: 80, Protocol: proto, Mode: compose.PortModeKeep, HostPort: hostPort, Bind: bind}
}

// Breaks when a redeploy reopens what was changed outside the file, or drops what the file changed.
func TestMergeExposure(t *testing.T) {
	pub := func(port, host int, proto, bind string) spec.PublishedPort {
		return spec.PublishedPort{ContainerPort: port, HostPort: host, Protocol: proto, Bind: bind}
	}
	host := 8080
	web := store.FileExposure{Port: 80, Domain: "old.example.com"}
	dns := store.FileExposure{Port: 80, PublishedPorts: []spec.PublishedPort{pub(53, 53, "udp", "")}}
	open := store.DesiredService{Port: 80, HostPort: &host, BindAddress: "public"}
	cases := []struct {
		name string
		base *store.FileExposure
		file store.FileExposure
		row  *store.DesiredService
		sent []compose.PortChoice
		want portExposure
	}{
		{name: "closed by hand", base: &web, file: web, row: &store.DesiredService{Port: 80, BindAddress: "private"},
			want: portExposure{port: 80, bind: "private"}},
		{name: "skipped udp", base: &dns, file: dns, row: &store.DesiredService{Port: 80}, want: portExposure{port: 80}},
		{name: "moved port", base: &store.FileExposure{Port: 80}, file: store.FileExposure{Port: 81}, row: &open,
			want: portExposure{port: 81, hostPort: &host, bind: "private"}},
		{name: "file port added", base: &store.FileExposure{Port: 80}, file: dns, row: &open,
			want: portExposure{port: 80, hostPort: &host, bind: "public", published: []spec.PublishedPort{pub(53, 53, "udp", "private")}}},
		{name: "file port changed", base: &dns, file: store.FileExposure{Port: 80, PublishedPorts: []spec.PublishedPort{pub(53, 5353, "udp", "")}},
			row:  &store.DesiredService{Port: 80, PublishedPorts: []spec.PublishedPort{pub(53, 53, "udp", "")}},
			want: portExposure{port: 80, published: []spec.PublishedPort{pub(53, 5353, "udp", "")}}},
		{name: "file port removed", base: &dns, file: store.FileExposure{Port: 80},
			row: &store.DesiredService{Port: 80, PublishedPorts: []spec.PublishedPort{pub(53, 53, "udp", "")}}, want: portExposure{port: 80}},
		{name: "secondary port left the file",
			base: &store.FileExposure{Port: 80, Declared: []spec.PublishedPort{{ContainerPort: 80, Protocol: "tcp"}, {ContainerPort: 9000, Protocol: "tcp"}, {ContainerPort: 9001, Protocol: "tcp"}}},
			file: store.FileExposure{Port: 80, Declared: []spec.PublishedPort{{ContainerPort: 80, Protocol: "tcp"}}},
			row:  &store.DesiredService{Port: 9000, PublishedPorts: []spec.PublishedPort{pub(9001, 9001, "tcp", "public")}},
			want: portExposure{}},
		{name: "routed port gone", base: &store.FileExposure{Port: 80}, file: store.FileExposure{}, row: &open,
			want: portExposure{bind: "private"}},
		{name: "domain changed", base: &web, file: store.FileExposure{Port: 80, Domain: "new.example.com"},
			row:  &store.DesiredService{Port: 80, Domains: []string{"old.example.com", "hand.example.com"}},
			want: portExposure{port: 80, domains: []string{"new.example.com", "hand.example.com"}}},
		{name: "domain removed", base: &web, file: store.FileExposure{Port: 80},
			row:  &store.DesiredService{Port: 80, Domains: []string{"old.example.com", "hand.example.com"}},
			want: portExposure{port: 80, domains: []string{"hand.example.com"}}},
		{name: "sent port on a row closed meanwhile", base: &web, file: web, row: &store.DesiredService{Port: 80},
			sent: []compose.PortChoice{keepChoice(8080, "tcp", "public")}, want: portExposure{port: 80, hostPort: &host, bind: "public"}},
		{name: "no base keeps the row", file: dns,
			row:  &store.DesiredService{Port: 80, Domains: []string{"hand.example.com"}, PublishedPorts: []spec.PublishedPort{pub(53, 53, "udp", "public")}},
			want: portExposure{port: 80, domains: []string{"hand.example.com"}, published: []spec.PublishedPort{pub(53, 53, "udp", "public")}}},
		{name: "new member", file: web, want: portExposure{port: 80, domains: []string{"old.example.com"}}},
		// Claims and the auth gate match the stored string exactly, so its spelling stays.
		{name: "no base keeps the stored spelling", file: web,
			row:  &store.DesiredService{Port: 80, Domains: []string{"Old.Example.com"}},
			want: portExposure{port: 80, domains: []string{"Old.Example.com"}}},
		{name: "sent domain keeps the stored spelling", base: &web, file: web,
			row:  &store.DesiredService{Port: 80, Domains: []string{"Hand.Example.com"}},
			sent: []compose.PortChoice{{Service: "web", ContainerPort: 80, Mode: compose.PortModeDomain, Domain: "hand.example.com"}},
			want: portExposure{port: 80, domains: []string{"Hand.Example.com"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeExposure(tc.base, tc.file, tc.row, tc.sent)
			if got.portsDiffer(tc.want) || !slices.Equal(got.domains, tc.want.domains) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestAuthorizeNewExposureWithoutCaller(t *testing.T) {
	rt, _, cookie := newHoldRouter(t)
	public := []compose.PortChoice{keepChoice(8080, spec.PortProtocolTCP, spec.PortBindPublic)}
	udp := []compose.PortChoice{keepChoice(8080, spec.PortProtocolUDP, spec.PortBindPublic)}
	cases := []struct {
		name string
		sent []compose.PortChoice
		opts composeDeployOpts
		ok   bool
	}{
		{"nothing sent", nil, composeDeployOpts{noCaller: true}, true},
		{"sent with no caller", public, composeDeployOpts{noCaller: true}, false},
		// However the row looks now, it can close before the save, so there is no already-open pass.
		{"udp on an open tcp number", udp, composeDeployOpts{noCaller: true}, false},
		{"replayed hold", public, composeDeployOpts{choicesApproved: true, noCaller: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/shop/compose", "")
			ok := rt.authorizeNewExposure(rec, req, "shop", tc.sent, tc.opts)
			if ok != tc.ok || (!ok && rec.Code != http.StatusForbidden) {
				t.Fatalf("ok = %v, status = %d", ok, rec.Code)
			}
		})
	}
}

func TestPortChoiceSummaryNamesExposure(t *testing.T) {
	raw, err := json.Marshal([]compose.PortChoice{keepChoice(8080, spec.PortProtocolTCP, spec.PortBindPublic)})
	if err != nil {
		t.Fatal(err)
	}
	got := portChoiceSummary(raw)
	if len(got) != 1 || got[0] != "web 80/tcp keep host port 8080 public" {
		t.Fatalf("summary = %q", got)
	}
}

func TestRemoteChoiceHostPortOnlyWhenChanged(t *testing.T) {
	rt, _, _ := newHoldRouter(t)
	port := 8080
	services := []store.DesiredService{{Name: "shop-web", Port: 80, HostPort: &port, NodeID: "node-remote"}}
	if msg := rt.remoteChoiceHostPort("shop", services, services); msg != "" {
		t.Fatalf("refused a port the row already holds: %s", msg)
	}
	if msg := rt.remoteChoiceHostPort("shop", nil, services); msg == "" {
		t.Fatal("a new host port on another node was allowed")
	}
}

func TestSyncComposeChoiceRules(t *testing.T) {
	rt, db, _ := newHoldRouter(t)
	port := 8080
	saved := []store.DesiredService{{Name: "shop-web", Port: 80, HostPort: &port, BindAddress: spec.PortBindPublic}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := rt.syncComposeChoiceRules(ctx, "shop", nil, saved); len(got) != 0 {
		t.Fatalf("a cancelled request stopped the firewall sync: %v", got)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if got := rt.syncComposeChoiceRules(ctx, "shop", saved, saved); len(got) != 0 {
		t.Fatalf("unchanged ports were synced: %v", got)
	}
	got := rt.syncComposeChoiceRules(ctx, "shop", nil, saved)
	if len(got) != 1 || got[0].Level != "warning" {
		t.Fatalf("notices = %v, want one warning", got)
	}
}

func TestLockedChoiceMembers(t *testing.T) {
	port := 8080
	previous := []store.DesiredService{{Name: "shop-web", Port: 80}, {Name: "shop-db", Port: 5432}}
	services := []store.DesiredService{{Name: "shop-web", Port: 80, HostPort: &port}, previous[1]}
	untouched := map[string]bool{"shop-web": true, "shop-db": true}
	sent := []compose.PortChoice{keepChoice(port, spec.PortProtocolTCP, spec.PortBindPrivate), {Service: "db", ContainerPort: 5432}}
	got := lockedChoiceMembers("shop", untouched, sent, previous, services)
	if len(got) != 1 || got[0].name != "shop-web" {
		t.Fatalf("locked = %v", got)
	}
}

// Breaks when a redeploy or a push publishes again a port the exposure API closed.
func TestClosedPortStaysClosedOnRedeployAndPush(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	if err := os.WriteFile(filepath.Join(repo, "docker", "compose.yml"), []byte(composeWithPort), 0o600); err != nil {
		t.Fatal(err)
	}
	do := func(method, path string, body any) string {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := authedRequest(t, cookie, method, path, string(raw))
		req.Header.Set("Content-Type", "application/json")
		rec := serve(rt, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s = %d %s", method, path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	closed := func(step string) {
		t.Helper()
		got, err := db.GetDesiredService(t.Context(), "stack-web")
		if err != nil || got.HostPort != nil {
			t.Fatalf("after %s: %+v, %v, want no host port", step, got, err)
		}
	}
	choice := keepChoice(38126, spec.PortProtocolTCP, spec.PortBindPublic)
	do(http.MethodPost, "/api/v1/apps/stack/compose", map[string]any{"compose_yaml": composeWithPort, "choices": []compose.PortChoice{choice}})
	if got := do(http.MethodGet, "/api/v1/apps/stack/compose/choices", nil); !strings.Contains(got, `38126`) {
		t.Fatalf("choices = %s, want the open port read from the row", got)
	}
	do(http.MethodPut, "/api/v1/apps/stack-web/exposure", map[string]any{"mode": "proxied"})
	closed("close")
	do(http.MethodPost, "/api/v1/apps/stack/compose", map[string]any{"compose_yaml": composeWithPort})
	closed("redeploy")
	gs := connectStack(t, rt, db, cookie)
	if status, msg, a := pushCompose(t, rt, db, gs, string(pushPayload("bbb"))); a.Status != store.DeployAttemptStatusSucceeded {
		t.Fatalf("push = %d %q %+v", status, msg, a)
	}
	closed("push")
}

func TestSaveComposeServiceKeepsPortClosedMeanwhile(t *testing.T) {
	rt, db, _ := newHoldRouter(t)
	ctx := t.Context()
	port := 8080
	file := store.FileExposure{Port: 80}
	open := store.DesiredService{Name: "shop-web", Image: "nginx:1.27", Port: 80, HostPort: &port, BindAddress: spec.PortBindPublic, FileExposure: &file}
	if err := db.SaveDesiredService(ctx, open); err != nil {
		t.Fatal(err)
	}
	read, err := db.GetDesiredService(ctx, open.Name)
	if err != nil {
		t.Fatal(err)
	}
	closed := *read
	closed.HostPort, closed.BindAddress = nil, spec.PortBindPrivate
	if err := db.SaveDesiredService(ctx, closed); err != nil {
		t.Fatal(err)
	}
	c := composeExposure{file: file}
	_, err = rt.saveComposeService(ctx, db.SaveDesiredService, false, *read, []store.DesiredService{*read},
		func(context.Context, store.DesiredService) error { return nil },
		func(out *store.DesiredService, fresh store.DesiredService) { c.apply(out, &fresh) })
	if err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetDesiredService(ctx, open.Name); err != nil || got.HostPort != nil {
		t.Fatalf("row = %+v, %v, want the port still closed", got, err)
	}
}

func TestComposeExposuresCanonicalizesFileDomain(t *testing.T) {
	f := &compose.File{Services: map[string]compose.Service{"web": {}}, Domains: map[string]string{"web": "Shop.Example.COM"}}
	if got := composeExposures(f)["web"].file.Domain; got != "shop.example.com" {
		t.Fatalf("domain = %q", got)
	}
}

// Breaks when the gate is asked about the image as written rather than the one that will run.
func TestComposeExternalGateSeesInterpolatedImage(t *testing.T) {
	h := newComposeEditHarness(t)
	var image string
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p deploy.GatePayload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
		}
		image = p.Image
		_, _ = w.Write([]byte(`{"pass":false,"reason":"not this one"}`))
	}))
	t.Cleanup(gate.Close)
	prev := deployGateClient
	deployGateClient = gate.Client
	t.Cleanup(func() { deployGateClient = prev })
	secrets := newFakeGitConnSecrets()
	h.rt.gitConnSecrets = secrets
	if err := secrets.SetValue(t.Context(), deployGateScope("shop-web"), deployGateSecretKey, "s"); err != nil {
		t.Fatal(err)
	}
	if err := h.db.SaveDeployGate(t.Context(), store.DeployGate{AppName: "shop-web", URL: gate.URL, TimeoutSeconds: 5, OnTimeout: deploy.GatePolicyPass}); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		"compose_yaml": "services:\n  web:\n    image: \"nginx:${TAG}\"\n",
		"variables":    map[string]string{"TAG": "1.28"},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := authedRequest(t, h.cookie, http.MethodPost, "/api/v1/apps/shop/compose", string(body))
	req.Header.Set("Content-Type", "application/json")
	rec := serve(h.rt, req)
	if rec.Code != http.StatusConflict || image != "nginx:1.28" {
		t.Fatalf("deploy = %d %s, gate image = %q", rec.Code, rec.Body.String(), image)
	}
	if _, err := h.db.GetDesiredService(t.Context(), "shop-web"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Fatalf("refused deploy saved the service: %v", err)
	}
}
