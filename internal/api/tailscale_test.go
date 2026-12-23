package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tailnet"
)

type fakeTailscaleSecrets struct{ value string }

func (f *fakeTailscaleSecrets) SetValue(_ context.Context, _, _, v string) error {
	f.value = v
	return nil
}
func (f *fakeTailscaleSecrets) Exists(context.Context, string, string) (bool, error) {
	return f.value != "", nil
}
func (f *fakeTailscaleSecrets) DeleteAll(context.Context, string) error {
	f.value = ""
	return nil
}

func TestTailscaleConnectServeDisconnect(t *testing.T) {
	const key = "tskey-auth-kTEST-hiddenpart"
	oldHost, oldIfaces := tailscaleHostStatus, privateAccessInterfaces
	tailscaleHostStatus = func(context.Context) (tailnet.Status, bool) {
		return tailnet.Status{State: tailnet.StateRunning, DNSName: "nas.t.ts.net", HTTPS: true}, true
	}
	t.Cleanup(func() { tailscaleHostStatus, privateAccessInterfaces = oldHost, oldIfaces })

	rt, db := newTestRouter(t)
	rt.tailscaleSecrets = &fakeTailscaleSecrets{}
	rt.dashboardListenAddr = ":8080"
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveApp(ctx, store.App{ID: "web", Name: "web"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", AppID: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	const base = "/api/v1/settings/tailscale"
	steps := []struct {
		name, method, path, body string
		code                     int
		want                     string
	}{
		{"host is found and guided", http.MethodGet, base, "", 200, `serve --bg --https=443 http://127.0.0.1:8080`},
		{"serve before connect", http.MethodPut, base + "/serve", `{"target":"dashboard"}`, 409, "auth key first"},
		{"first enable needs a key", http.MethodPut, base, `{"enabled":true}`, 400, "auth_key is required"},
		{"api token refused", http.MethodPut, base, `{"enabled":true,"auth_key":"tskey-api-kTEST-abcdefgh"}`, 400, "auth_key must be"},
		{"oauth needs a tag", http.MethodPut, base, `{"enabled":true,"auth_key":"tskey-client-kTEST-abcdefgh"}`, 400, "at least one tag"},
		{"connect", http.MethodPut, base, `{"enabled":true,"auth_key":"` + key + `","hostname":"Box"}`, 200, `"key_saved":true`},
		{"serve dashboard", http.MethodPut, base + "/serve", `{"target":"dashboard"}`, 200, `"target":"dashboard","port":443,"public":false`},
		{"serve app", http.MethodPut, base + "/serve", `{"target":"app","app":"web"}`, 200, `"app":"web","port":8443,"public":false`},
		{"port taken", http.MethodPut, base + "/serve", `{"target":"app","app":"web","port":443}`, 409, "already uses"},
		{"unknown app", http.MethodPut, base + "/serve", `{"target":"app","app":"nope"}`, 404, "not found"},
		{"public needs a confirm", http.MethodPut, base + "/serve", `{"target":"app","app":"web","public":true}`, 409, `"warnings":["anyone on the internet can open this address","sign-in rules, basic auth`},
		{"public port", http.MethodPut, base + "/serve", `{"target":"app","app":"web","port":9000,"public":true,"confirm_public":true}`, 400, "443, 8443 or 10000"},
		{"public app needs a second factor", http.MethodPut, base + "/serve", `{"target":"app","app":"web","public":true,"confirm_public":true}`, 403, "step_up_required"},
		{"public dashboard needs a second factor", http.MethodPut, base + "/serve", `{"target":"dashboard","public":true,"confirm_public":true}`, 403, "step_up_required"},
		{"unserve", http.MethodDelete, base + "/serve?app=web", "", 200, `"target":"dashboard"`},
		{"disconnect", http.MethodDelete, base, "", 200, `"key_saved":false`},
	}
	for _, s := range steps {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, s.method, s.path, s.body))
		if rec.Code != s.code || !strings.Contains(rec.Body.String(), s.want) {
			t.Fatalf("%s: status %d body %s", s.name, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "hiddenpart") {
			t.Fatalf("%s: the auth key was returned", s.name)
		}
	}
	got, err := db.GetTailscaleSettings(ctx)
	if err != nil || got.Enabled || !got.Cleanup {
		t.Errorf("after disconnect = %+v, %v", got, err)
	}
}
