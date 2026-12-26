package api

import (
	"net"
	"os"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestNewAppNameOrder(t *testing.T) {
	prev := hostInterfaceAddrs
	t.Cleanup(func() { hostInterfaceAddrs = prev })
	cases := []struct {
		name string
		lan  string
		ip   string
		ing  store.IngressSettings
		want string
	}{
		{"base domain wins", "home.example.com", "192.168.1.20", store.IngressSettings{AppsBaseDomain: "apps.example.com"}, "fresh.apps.example.com"},
		{"lan domain without base", "home.example.com", "192.168.1.20", store.IngressSettings{}, "fresh.home.example.com"},
		{"neither", "", "192.168.1.20", store.IngressSettings{}, ""},
		{"public host with automatic names off", "home.example.com", "8.8.8.8", store.IngressSettings{FallbackDomainsDisabled: true}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("APP_INGRESS_LAN_DOMAIN", c.lan)
			hostInterfaceAddrs = func() map[string][]net.IP { return map[string][]net.IP{"eth0": {net.ParseIP(c.ip)}} }
			rt, db := newTestRouter(t)
			rt.runtimeSettings = runtimesettings.New(nil, os.LookupEnv)
			if err := db.UpdateIngressSettings(t.Context(), c.ing); err != nil {
				t.Fatal(err)
			}
			if got := rt.attachAppsBaseDomain(t.Context(), &appResource{Name: "fresh"}); got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}
