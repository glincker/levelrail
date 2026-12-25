package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestEdgeSourceSettingsApplyLive(t *testing.T) {
	t.Setenv(ingress.EnvTrustedProxies, "192.0.2.0/24")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	t.Cleanup(func() {
		trafficpolicy.PublishBotAgents(nil)
		ingress.UseGeoDatabase("", false)
	})
	put := func(key, body string) int {
		return serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/settings/runtime/"+key, body)).Code
	}
	for _, tc := range []struct {
		name, key, body string
		want            int
	}{
		{"not an address", runtimesettings.KeyIngressTrustedProxies, `{"value":["proxy"],"confirm_weakening":true}`, http.StatusBadRequest},
		{"trusts half of everyone", runtimesettings.KeyIngressTrustedProxies, `{"value":["128.0.0.0/1"],"confirm_weakening":true}`, http.StatusBadRequest},
		{"trusts everyone", runtimesettings.KeyIngressTrustedProxies, `{"value":["::/0"],"confirm_weakening":true}`, http.StatusBadRequest},
		{"added proxy unconfirmed", runtimesettings.KeyIngressTrustedProxies, `{"value":["192.0.2.0/24","2001:db8::1"]}`, http.StatusBadRequest},
		{"added proxy confirmed", runtimesettings.KeyIngressTrustedProxies, `{"value":["2001:db8::1"],"confirm_weakening":true}`, http.StatusOK},
		{"relative database", runtimesettings.KeyIngressGeoIPDatabase, `{"value":"../geo.mmdb"}`, http.StatusBadRequest},
		{"database", runtimesettings.KeyIngressGeoIPDatabase, `{"value":"/nonexistent/geo.mmdb"}`, http.StatusOK},
		{"first bot list drops the built-in one", runtimesettings.KeyIngressBotAgents, `{"value":["EvilBot"]}`, http.StatusBadRequest},
		{"bot list", runtimesettings.KeyIngressBotAgents, `{"value":["EvilBot"],"confirm_weakening":true}`, http.StatusOK},
	} {
		if got := put(tc.key, tc.body); got != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, got, tc.want)
		}
	}
	got, saved, err := SavedTrustedProxies(t.Context(), rt.runtimeSettings)
	if err != nil || !saved || !slices.Equal(got, []string{"2001:db8::1"}) {
		t.Errorf("saved proxies = %v %v %v, must win over the env seed", got, saved, err)
	}
	if st := ingress.DefaultGeoResolver().Status(); st.DBPath != "/nonexistent/geo.mmdb" || st.Error == "" {
		t.Errorf("geo status = %+v, want the saved path with its open error", st)
	}
	m, err := trafficpolicy.NewBotMatcher(trafficpolicy.DefaultLimits(), nil)
	if err != nil || !m.Match("evilbot/1.0") {
		t.Errorf("saved bot list is not matched: %v", err)
	}
	if put(runtimesettings.KeyIngressTrustedProxies, `{"value":[]}`) != http.StatusOK || rt.trustedProxiesActive(t.Context()) {
		t.Error("an empty saved list must trust nobody, whatever the env says")
	}
}

func TestFirstBotListKeepingEveryPatternNeedsNoConfirm(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	t.Cleanup(func() { trafficpolicy.PublishBotAgents(nil) })
	body, err := json.Marshal(map[string]any{"value": append(trafficpolicy.DefaultBotAgents(), "evilbot")})
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(rt, authedRequest(t, cookie, http.MethodPut, runtimeSettingsPath+runtimesettings.KeyIngressBotAgents, string(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("superset = %d %s, want 200", rec.Code, rec.Body)
	}
}
